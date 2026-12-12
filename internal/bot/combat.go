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

func (d *decision) attackDamage(targets []string, all bool, amount int) float64 {
	b := damageBatch{attack: true}
	hits := 0
	var counter *seat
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
		hits++
		d.hit(&b, p, taken)
		if p.role.ID == model.RoleYoumu && p.Damage+taken < p.hp && p.Revealed && d.abilities() {
			counter = p
		}
	}
	self := 0
	if all {
		self = rules.AttackTaken(amount, d.me.defense, d.me.AttackImmune)
	}
	if counter == nil || d.me.AttackImmune {
		return d.afterAttack(b, hits, self)
	}
	// 存活的妖梦用独立的裸骰反击，不能把平均反击伤害与吸血相抵后再判死。
	var total float64
	for base, ways := range counterRolls {
		taken := rules.AttackTaken(base, d.me.defense, false)
		b.counter = nil
		if d.me.Damage+taken >= d.me.hp && !(d.me.role.ID == model.RoleCirno && !d.me.Revealed && d.abilities()) {
			b.counter = counter
		}
		total += float64(ways) * d.afterAttack(b, hits, self+taken)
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

func (d *decision) afterAttack(b damageBatch, hits, self int) float64 {
	if d.me.Damage+self < d.me.hp && d.me.role.ID == model.RoleRemilia && d.me.Revealed && d.abilities() {
		// 反击与全体自伤都在回复前，满血时也可抵消这一次受到的伤害。
		self = rules.Heal(d.me.Damage+self, 2*hits) - d.me.Damage
	}
	if self > 0 {
		d.hit(&b, d.me, self)
		if b.counter != nil && b.first > b.counter.Seat {
			b.first = d.me.Seat
		}
	} else if self < 0 && b.score > 0 {
		// 不为单纯吸血而主动消耗队友的生命。
		b.score += d.heal(d.me, -self)
	}
	return d.settle(&b)
}
