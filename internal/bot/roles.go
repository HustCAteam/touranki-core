package bot

import (
	"math"
	"slices"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

type guess struct {
	role model.Role
	prob float64
}

// 先扣除本人、公开及本人私下看到的角色，再以剩余阵营配额估计暗牌。
// 困难模式保留审判牌的不确定性；极难只保证一名 BOSS 和一名自机。
func (d *decision) observe() {
	v := &d.view
	n := len(v.State.Players)
	d.players = make([]seat, n)
	known := make(map[string]bool, n)
	boss, hero, neutral, _ := content.DealCounts(n)
	mode := model.Mode(v.State.Mode)
	if mode == "" {
		mode = model.Mode(v.Ruleset.Mode)
	}
	if mode == model.ModeHard {
		neutral++
	}
	if mode == model.ModeLunatic {
		boss, hero, neutral = 1, 1, 0
	}
	quota := map[model.Camp]int{model.CampBoss: boss, model.CampJiki: hero, model.CampYajiuma: neutral}
	unknown := 0
	for i, state := range v.State.Players {
		p := &d.players[i]
		p.PlayerState = state
		if state.Alive {
			d.alive++
		}
		id := v.Memory.Roles[state.ID]
		if state.Role != nil {
			id = state.Role.ID
		}
		if state.ID == v.PlayerID {
			d.me = p
			if card := v.Private.RoleCard; card != nil {
				id = card.ID
				p.Revealed = p.Revealed || card.Revealed
			}
		}
		p.role = d.set.Roles[id]
		p.defense = d.set.EquipmentDamageTaken(p.pawn())
		if p.role.ID == "" {
			unknown++
			continue
		}
		p.hp = p.role.HP
		if state.HP != nil {
			p.hp = *state.HP
		}
		if p == d.me && v.Private.RoleCard != nil && v.Private.RoleCard.HP > 0 {
			p.hp = v.Private.RoleCard.HP
		}
		p.role.HP = p.hp
		p.guesses = []guess{{p.role, 1}}
		known[id] = true
		quota[p.role.Camp]--
		if !state.Alive && p.role.Camp == model.CampYajiuma {
			d.deadNeutral++
		}
	}
	if d.me == nil {
		return
	}
	d.view.Memory.Deaths = max(v.Memory.Deaths, n-d.alive)
	pool := make([]model.Role, 0, len(d.roles))
	counts := map[model.Camp]int{}
	for _, r := range d.roles {
		if known[r.ID] {
			continue
		}
		if mode == model.ModeLunatic {
			if n == 3 && r.ID == model.RoleKomachi {
				continue
			}
		} else if n <= 4 && (r.ID == model.RoleKomachi || r.ID == model.RoleEirin) {
			continue
		}
		pool = append(pool, r)
		counts[r.Camp]++
	}
	free := unknown - max(0, quota[model.CampBoss]) - max(0, quota[model.CampJiki])
	for i := range d.players {
		p := &d.players[i]
		if p.role.ID != "" {
			continue
		}
		total, expected := 0.0, 0.0
		for _, r := range pool {
			if p.Alive && r.HP <= p.Damage {
				continue
			}
			weight := float64(max(0, quota[r.Camp])) / float64(counts[r.Camp])
			if mode == model.ModeLunatic && free > 0 {
				weight += float64(free) / float64(len(pool))
			}
			if weight == 0 {
				continue
			}
			p.guesses = append(p.guesses, guess{r, weight})
			total += weight
			expected += weight * float64(r.HP)
		}
		if total == 0 {
			p.hp = max(12, p.Damage+1)
			continue
		}
		for j := range p.guesses {
			p.guesses[j].prob /= total
		}
		p.hp = int(math.Round(expected / total))
	}
	for i := range d.players {
		p := &d.players[i]
		for _, g := range p.guesses {
			p.enemy += g.prob * d.hostility(p, g.role)
		}
	}
}

func (d *decision) hostility(p *seat, role model.Role) float64 {
	if p.ID == d.me.ID {
		return -1.4
	}
	goal := d.me.role
	if goal.ID == model.RoleEirin {
		followed := d.follow(d.used(content.AbilityEirinChuutenNoTenchi))
		if p.ID == followed.ID {
			return -1.5
		}
		goal = followed.role
	}
	switch goal.Camp {
	case model.CampBoss, model.CampJiki:
		if role.Camp == goal.Camp {
			return -1
		}
		if role.Camp != model.CampYajiuma {
			return 1
		}
		if role.ID == model.RoleParsee && d.view.Memory.Deaths == 0 {
			return -.15
		}
		if goal.Camp == model.CampBoss {
			return .25 + .35*float64(d.deadNeutral)
		}
		if d.deadNeutral >= 2 {
			return -.8
		}
		return .06
	}
	switch goal.ID {
	case model.RoleKomachi:
		return .55
	case model.RoleKanako:
		if role.HP >= rules.KanakoKillMinHP {
			return 1
		}
		return .12
	case model.RoleKaguya:
		if len(p.Equipment) > 0 {
			return .7
		}
		return .08
	case model.RoleCirno:
		if d.adjacent(p.Slot, d.me.Slot) {
			return .45
		}
		return .2
	case model.RoleParsee:
		if d.view.Memory.Deaths == 0 && d.alive > 3 {
			return .08
		}
		return .7
	}
	return .3
}

// harm 的输入是已扣减免的实际点数。按剩余可行身份分别评估击杀，而非用平均 HP 作生死线。
func (d *decision) harm(p *seat, amount int, attack bool) float64 {
	if p == nil || !p.Alive || amount <= 0 {
		return 0
	}
	value := 0.0
	for _, g := range p.guesses {
		left := max(1, g.role.HP-p.Damage)
		hostility := d.hostility(p, g.role)
		worth := 10 * float64(min(left, amount)) * hostility
		if amount >= left {
			if g.role.ID == model.RoleCirno && d.abilities() && !p.Revealed {
				worth = 12 * hostility
			} else {
				worth += d.killValue(p, g.role, attack, hostility)
			}
		}
		value += g.prob * worth
	}
	return value
}
func (d *decision) heal(p *seat, amount int) float64 {
	if p == nil || !p.Alive || amount <= 0 {
		return 0
	}
	if p.ID == d.me.ID && d.me.role.ID == model.RoleParsee && d.view.Memory.Deaths == 0 && d.alive > 3 {
		return -10
	}
	return -10 * float64(min(p.Damage, amount)) * p.enemy
}

// 阵营达标不等于获胜。只用本席已经知道的身份判断终局个人条件，不猜暗牌。
func (d *decision) winsWithCamp(goal *seat, camp model.Camp, killed uint, alive int, parseeWins bool) bool {
	if camp == "" || goal.role.Camp != camp {
		return false
	}
	if goal != d.me {
		return true // 永琳跟随达标的邻座，本人按野次马个人条件获胜。
	}
	if parseeWins {
		return false
	}
	for i := range d.players {
		p := &d.players[i]
		switch p.role.ID {
		case model.RoleCirno:
			if p.Alive && killed&(1<<i) == 0 {
				return false
			}
		case model.RoleParsee:
			if alive == 2 && p.Alive && killed&(1<<i) == 0 {
				return false
			}
		case model.RoleKanako:
			if d.kanakoAtShrine(p) {
				return false
			}
		}
	}
	return true
}

func (d *decision) killValue(p *seat, role model.Role, attack bool, hostility float64) float64 {
	me := d.me
	deaths := d.view.Memory.Deaths
	if p.ID == me.ID {
		if d.mode == Competitive && me.role.ID == model.RoleParsee && deaths == 0 {
			return 5000
		}
		return -5000
	}
	if attack {
		switch me.role.ID {
		case model.RoleKomachi:
			adjusted := d.view.Ruleset.Ruleset().HimeKomeApplies(len(d.players))
			if (adjusted && d.view.Memory.Kills[me.ID]+1 >= rules.KomachiKillsAdjust) || (!adjusted && deaths >= len(d.players)/3) {
				return 5000
			}
		case model.RoleKanako:
			if role.HP >= rules.KanakoKillMinHP {
				return 5000
			}
		case model.RoleKaguya:
			loot := min(1, len(p.Equipment))
			if d.abilities() && me.Revealed || slices.Contains(me.Equipment, model.CardHakurouken) {
				loot = len(p.Equipment)
			}
			if len(me.Equipment)+loot >= d.threshold() {
				return 5000
			}
		}
	}
	if me.role.ID == model.RoleParsee && d.alive == 3 {
		return 5000
	}
	var winning model.Camp
	if role.Camp == model.CampYajiuma {
		if d.deadNeutral+1 >= rules.BossYajiumaDeathThreshold {
			winning = model.CampBoss
		}
	} else {
		last := true
		for i := range d.players {
			other := &d.players[i]
			if !other.Alive || other.ID == p.ID {
				continue
			}
			for _, g := range other.guesses {
				if g.role.Camp == role.Camp && g.role.ID != role.ID {
					last = false
					break
				}
			}
		}
		if last {
			winning = model.CampBoss
			if role.Camp == model.CampBoss {
				winning = model.CampJiki
			}
		}
	}
	parseeFirst := role.ID == model.RoleParsee && deaths == 0
	if winning != "" || parseeFirst {
		goal := me
		if me.role.ID == model.RoleEirin {
			goal = d.follow(d.used(content.AbilityEirinChuutenNoTenchi))
			if goal.role.ID == "" {
				return 50 * hostility
			}
		}
		if d.winsWithCamp(goal, winning, 1<<p.Seat, d.alive-1, parseeFirst) ||
			goal.role.ID == model.RoleCirno && goal.Alive && goal.ID != p.ID ||
			goal.role.ID == model.RoleKanako && d.kanakoAtShrine(goal) {
			return 5000
		}
		return -5000
	}
	value := 50 * hostility
	if attack && len(p.Equipment) > 0 {
		value += 15
	}
	return value
}
