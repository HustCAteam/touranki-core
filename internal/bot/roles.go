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

// 牌效、能力和攻击都先记录同一批的确定死亡，再统一比较胜负。
// 暗牌仍逐个身份计算期望，不把估计的平均 HP 当作确定的生死线。
type damageBatch struct {
	score   float64
	killed  uint
	first   int
	attack  bool
	counter *seat       // 反击使攻击者先于后续目标死亡
	assumed *model.Role // 单个暗牌的一个身份分支
}

func (b *damageBatch) kill(p *seat) {
	if b.killed == 0 {
		b.first = p.Seat
	}
	b.killed |= 1 << p.Seat
}

func (b *damageBatch) role(p *seat) *model.Role {
	if b.assumed != nil && p.Seat == b.first {
		return b.assumed
	}
	return &p.role
}

func (d *decision) harm(p *seat, amount int) float64 {
	var b damageBatch
	d.hit(&b, p, amount)
	return d.settle(&b)
}

func (d *decision) hit(b *damageBatch, p *seat, amount int) {
	if !p.Alive || amount <= 0 {
		return
	}
	for i := range p.guesses {
		g := &p.guesses[i]
		left := max(1, g.role.HP-p.Damage)
		hostility := d.hostility(p, g.role)
		worth := 10 * float64(min(left, amount)) * hostility
		if amount >= left {
			if g.role.ID == model.RoleCirno && d.abilities() && !p.Revealed {
				worth = 12 * hostility
			} else {
				worth += 50 * hostility
				if b.attack && p != d.me && len(p.Equipment) > 0 {
					worth += 15
				}
				if d.players[p.Seat].role.ID != "" {
					b.kill(p)
				} else {
					one := damageBatch{score: worth, attack: b.attack, assumed: &g.role}
					one.kill(p)
					worth = d.settle(&one)
				}
			}
		}
		b.score += g.prob * worth
	}
}

func (d *decision) heal(p *seat, amount int) float64 {
	if p == nil || !p.Alive || amount <= 0 {
		return 0
	}
	if p.Damage > 0 && p.ID == d.me.ID && d.me.role.ID == model.RoleParsee && d.view.Memory.Deaths == 0 && d.alive > 3 {
		return -10
	}
	return -10 * float64(min(p.Damage, amount)) * p.enemy
}

func (d *decision) settle(b *damageBatch) float64 {
	if b.killed == 0 {
		return b.score
	}
	dead := b.killed&(1<<d.me.Seat) != 0
	if dead && d.mode == Conservative {
		return -5000
	}

	alive, bystanders := d.alive, d.deadNeutral
	var jikiKilled, bossKilled, jikiAlive, bossAlive bool
	var parsee, personal uint
	var kills, lastKill, loot, spare int
	var highHP bool
	allLoot := d.me.role.ID == model.RoleKaguya && d.me.Revealed && d.abilities() || slices.Contains(d.me.Equipment, model.CardHakurouken)
	for i := range d.players {
		p := &d.players[i]
		if !p.Alive {
			continue
		}
		if b.killed&(1<<i) == 0 {
			if p.role.ID == model.RoleParsee {
				parsee = 1 << i
			}
			for _, g := range p.guesses {
				if b.assumed == nil || g.role.ID != b.assumed.ID {
					jikiAlive = jikiAlive || g.role.Camp == model.CampJiki
					bossAlive = bossAlive || g.role.Camp == model.CampBoss
				}
			}
			continue
		}

		alive--
		role := b.role(p)
		switch role.Camp {
		case model.CampBoss:
			bossKilled = true
		case model.CampJiki:
			jikiKilled = true
		case model.CampYajiuma:
			bystanders++
		}
		if i == b.first && d.view.Memory.Deaths == 0 && role.ID == model.RoleParsee {
			personal |= 1 << i
		}
		gear := len(p.Equipment)
		if b.attack && p != d.me {
			kills++
			lastKill = i
			highHP = highHP || role.HP >= rules.KanakoKillMinHP
			if b.counter == nil || i < b.counter.Seat {
				taken := min(1, gear)
				if allLoot {
					taken = gear
				}
				loot += taken
				gear -= taken
			}
		}
		if p == d.me && b.counter != nil {
			if slices.Contains(b.counter.Equipment, model.CardHakurouken) {
				gear = 0
			} else {
				gear--
			}
		}
		if gear > 0 {
			spare++ // 已公开的辉夜可从每名死者的剩余装备中取一件。
		}
	}
	if alive == 2 {
		personal |= parsee
	}
	if kills > 0 {
		switch d.me.role.ID {
		case model.RoleKomachi:
			prior := d.view.Memory.Deaths + kills - 1
			if b.counter != nil && lastKill > b.counter.Seat {
				prior++
			}
			qualified := prior >= len(d.players)/3
			if d.view.Ruleset.Ruleset().HimeKomeApplies(len(d.players)) {
				qualified = d.view.Memory.Kills[d.me.ID]+kills >= rules.KomachiKillsAdjust
			}
			if qualified {
				personal |= 1 << d.me.Seat
			}
		case model.RoleKanako:
			if highHP {
				personal |= 1 << d.me.Seat
			}
		}
	}
	for i := range d.players {
		p := &d.players[i]
		if p.role.ID != model.RoleKaguya || !p.Alive || b.killed&(1<<i) != 0 {
			continue
		}
		gain := 0
		if p == d.me && b.attack {
			gain = loot
		} else if p.Revealed && d.abilities() {
			gain = spare
		}
		if len(p.Equipment)+gain >= d.threshold() {
			personal |= 1 << i
		}
	}
	camp, _ := rules.CampVictory(jikiKilled && !jikiAlive, bossKilled && !bossAlive, bystanders)
	if camp == "" && personal == 0 {
		if dead {
			return -5000
		}
		return b.score
	}
	return d.terminal(camp, personal, b)
}

// 先补齐终局个人条件，再判断永琳跟随的固定座位；不能提前把候选阵营当成胜者。
func (d *decision) terminal(camp model.Camp, personal uint, b *damageBatch) float64 {
	goal := d.me
	if d.me.role.ID == model.RoleEirin {
		goal = d.follow(d.used(content.AbilityEirinChuutenNoTenchi))
	}
	var eirin *seat
	for i := range d.players {
		p := &d.players[i]
		switch b.role(p).ID {
		case model.RoleCirno:
			if p.Alive && b.killed&(1<<i) == 0 {
				personal |= 1 << i
			}
		case model.RoleKanako:
			// 死亡失去御柱，但棋子所在的神社本身仍可满足条件。
			// 未达成高 HP 击杀的暗置神奈子，本次攻击击杀会触发强制公开。
			forced := p == d.me && !p.Revealed && d.view.Ruleset.RevealCondition && b.attack && b.killed&^(1<<i) != 0
			if d.place(p.Slot) == string(model.PlaceMoriya) || !forced && b.killed&(1<<i) == 0 && d.kanakoAtShrine(p) {
				personal |= 1 << i
			}
		case model.RoleEirin:
			eirin = p
		}
	}
	if personal != 0 {
		if personal&(1<<goal.Seat) != 0 {
			return 5000
		}
		return -5000
	}
	if b.role(goal).Camp == "" {
		return 0
	}
	if b.role(goal).Camp != camp {
		return -5000
	}
	if eirin != nil && eirin != d.me {
		// 他席没有永琳的私有使用记录。只在方向确定或两侧同阵营时判定被截胜。
		n := len(d.players)
		right := &d.players[(eirin.Seat+n-1)%n]
		left := &d.players[(eirin.Seat+1)%n]
		if b.role(right).Camp == camp && (!d.abilities() || !eirin.Revealed || b.role(left).Camp == camp) {
			return -5000
		}
	}
	return 5000
}
