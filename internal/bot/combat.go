package bot

import (
	"slices"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// 每个骰差只结算一次；保留具体骰对，因为梦想封印只能改其中一颗。
func (d *decision) attack(targets []string, all bool) float64 {
	p := d.view.Pending
	bare := p != nil && p.Context != nil && p.Context.Ability == content.AbilityYoumuSatelliteSlash
	bonus, minD6, maxD6 := 0, 1, 6
	if !bare {
		attacker := d.me.pawn()
		bonus = d.set.EquipmentBonus(attacker)
		if d.set.EquipmentUsesD4(attacker) {
			minD6, maxD6 = 0, 0
		}
	}
	skills := d.me.Revealed && d.abilities() && d.mode == Competitive
	seal := skills && d.me.role.ID == model.RoleReimu && !d.used(content.AbilityReimuDreamSeal)
	miracle := skills && d.me.role.ID == model.RoleSanae
	var values [6]float64
	var evaluated [6]bool
	value := func(d4, d6 int) float64 {
		// 火鸟的 d6 为 0，骰差即为 d4。
		base := rules.Damage(d4, d6)
		if !evaluated[base] {
			amount := rules.ApplyBonus(base, bonus)
			v := d.attackDamage(targets, all, amount)
			if miracle {
				v = max(v, d.bestHeal(amount))
			}
			values[base], evaluated[base] = v, true
		}
		return values[base]
	}
	var total float64
	for d4 := 1; d4 <= 4; d4++ {
		for d6 := minD6; d6 <= maxD6; d6++ {
			v := value(d4, d6)
			if seal {
				for face := 1; face <= 4; face++ {
					v = max(v, value(face, d6)-dreamSealReserve)
				}
				for face := 1; face <= maxD6; face++ {
					v = max(v, value(d4, face)-dreamSealReserve)
				}
			}
			total += v
		}
	}
	return total / float64(4*(maxD6-minD6+1))
}

// attackRoll 只比较已知骰目的攻击本身；是否改骰或改为回复由询问的答复决定。
func (d *decision) attackRoll(targets []string, all bool, d4, d6 int) float64 {
	amount := rules.ApplyBonus(rules.Damage(d4, d6), d.set.EquipmentBonus(d.me.pawn()))
	return d.attackDamage(targets, all, amount)
}

// 一次攻击共享骰目。只有已知身份的死亡才可以用来推断确定的组合胜负；
// 暗牌的伤害与击杀期望仍由 harm 按各席的身份分布计算。
type volley struct {
	score       float64
	hits, kills int
	killed      uint // 按座位下标，场上最多 8 人
	counter     bool
}

func (d *decision) attackDamage(targets []string, all bool, amount int) float64 {
	var v volley
	// 与攻击帧一样，按座位而非请求中的排列决定首死。
	for i := range d.players {
		p := &d.players[i]
		if !slices.Contains(targets, p.ID) {
			continue
		}
		taken := rules.AttackTaken(amount, p.defense, p.AttackImmune)
		if taken == 0 {
			continue
		}
		v.hits++
		v.score += d.harm(p, taken, true)
		if p.Damage+taken < p.hp {
			if p.role.ID == model.RoleYoumu && p.Revealed && d.abilities() {
				v.counter = true
			}
			continue
		}
		if p.role.ID == "" || p.role.ID == model.RoleCirno && !p.Revealed && d.abilities() {
			continue
		}
		v.kills++
		v.killed |= 1 << i
	}
	self := 0
	if all {
		self = rules.AttackTaken(amount, d.me.defense, d.me.AttackImmune)
	}
	if !v.counter || d.me.AttackImmune {
		return d.afterAttack(&v, self)
	}
	// 存活的妖梦用独立的裸骰反击，不能把平均反击伤害与吸血相抵后再判死。
	var total float64
	for base, ways := range counterRolls {
		counter := rules.AttackTaken(base, d.me.defense, false)
		total += float64(ways) * d.afterAttack(&v, self+counter)
	}
	return total / 24
}

var counterRolls = func() (ways [6]int) {
	for d4 := 1; d4 <= 4; d4++ {
		for d6 := 1; d6 <= 6; d6++ {
			ways[rules.Damage(d4, d6)]++
		}
	}
	return ways
}()

func (d *decision) afterAttack(v *volley, self int) float64 {
	lethal := d.me.Damage+self >= d.me.hp
	if v.kills > 1 || v.kills == 1 && lethal {
		if result := d.volleyOutcome(v, lethal); result != 0 {
			return result
		}
	}
	if !lethal && d.me.role.ID == model.RoleRemilia && d.me.Revealed && d.abilities() {
		// 反击与全体自伤都在回复前，满血时也可抵消这一次受到的伤害。
		self = rules.Heal(d.me.Damage+self, 2*v.hits) - d.me.Damage
	}
	if self > 0 {
		return v.score + d.harm(d.me, self, false)
	}
	if self < 0 && v.score > 0 {
		// 不为单纯吸血而主动消耗队友的生命。
		return v.score + d.heal(d.me, -self)
	}
	return v.score
}

// 多人同时死亡时，单独击杀每个目标的分值不能相加代替最终胜负。
// 例如击杀最后两名自机即使同时自伤退场，BOSS 仍是胜者。
func (d *decision) volleyOutcome(v *volley, lethal bool) float64 {
	dead := lethal && !(d.me.role.ID == model.RoleCirno && !d.me.Revealed && d.abilities())
	goal := d.me
	if goal.role.ID == model.RoleEirin {
		goal = d.follow(d.used(content.AbilityEirinChuutenNoTenchi))
		if goal.role.ID == "" {
			return 0
		}
	}
	if dead && d.mode == Conservative {
		return -5000
	}
	allLoot := d.me.role.ID == model.RoleKaguya && (d.me.Revealed && d.abilities() || slices.Contains(d.me.Equipment, model.CardHakurouken))
	alive, bystanders, loot := 0, d.deadNeutral, 0
	goalAlive, highHP := goal.Alive, false
	var bossAlive, jikiAlive, parseeAlive, parseeFirst bool
	prior := d.view.Memory.Deaths
	for i := range d.players {
		p := &d.players[i]
		if !p.Alive {
			continue
		}
		killed := v.killed&(1<<i) != 0
		if killed || dead && p == d.me {
			if p == goal {
				goalAlive = false
			}
			if p.role.Camp == model.CampYajiuma {
				bystanders++
			}
			if killed {
				highHP = highHP || p.hp >= rules.KanakoKillMinHP
				parseeFirst = parseeFirst || prior == 0 && p.role.ID == model.RoleParsee
				prior++
				if allLoot {
					loot += len(p.Equipment)
				} else if d.me.role.ID == model.RoleKaguya {
					loot += min(1, len(p.Equipment))
				}
			}
			continue
		}
		alive++
		parseeAlive = parseeAlive || p.role.ID == model.RoleParsee
		// 尚可能属于某阵营的暗牌足以使“全灭”不确定。
		for j := range p.guesses {
			switch p.guesses[j].role.Camp {
			case model.CampBoss:
				bossAlive = true
			case model.CampJiki:
				jikiAlive = true
			}
		}
	}
	bossWins := !jikiAlive || bystanders >= rules.BossYajiumaDeathThreshold
	jikiWins := !bossAlive
	parseeWins := parseeFirst || parseeAlive && alive == 2
	ended := bossWins || jikiWins || parseeWins
	won := goal.role.Camp == model.CampBoss && bossWins || goal.role.Camp == model.CampJiki && jikiWins
	switch goal.role.ID {
	case model.RoleKomachi:
		if goal == d.me {
			if d.view.Ruleset.Ruleset().HimeKomeApplies(len(d.players)) {
				won = d.view.Memory.Kills[goal.ID]+v.kills >= rules.KomachiKillsAdjust
			} else {
				won = prior-1 >= len(d.players)/3
			}
		}
	case model.RoleKaguya:
		won = goalAlive && len(goal.Equipment)+loot >= d.threshold()
	case model.RoleKanako:
		won = goal == d.me && highHP || ended && d.place(goal.Slot) == string(model.PlaceMoriya)
	case model.RoleCirno:
		won = ended && goalAlive
	case model.RoleParsee:
		won = parseeWins
	}
	if won {
		return 5000
	}
	if ended || dead {
		return -5000
	}
	return 0
}
