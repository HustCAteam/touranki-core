package bot

import (
	"math"
	"slices"

	"touranki-core/internal/model"
	"touranki-core/internal/proto"
	"touranki-core/internal/rules"
)

func (d *decision) move(a proto.ActionDTO) float64 {
	if a.Mode != proto.MoveAdjacent || a.Slot == nil {
		return 1
	}
	// 灵梦的相邻移动整局只有一次。用确定收益与正常移动的期望比较，
	// 不为仅略好于掷骰的落点用掉它。
	var values, weights [rules.SlotCount + 1]float64
	var total float64
	best := math.Inf(-1)
	for _, place := range d.view.State.Board.Places {
		if place.Slot == d.me.Slot {
			continue // 原地重掷：其余概率重新归一化。
		}
		values[place.Slot] = d.destination(place.Slot)
		weights[place.Slot] = rollWeight(place.Numbers)
		best = max(best, values[place.Slot])
		total += weights[place.Slot]
	}
	// 合计 7 的四种骰对都可任选。灵摆取两次独立结果中价值较高的一个。
	values[rules.SlotCount], weights[rules.SlotCount] = best, 4
	total += 4
	var expected float64
	pendulum := slices.Contains(d.me.Equipment, model.CardPendulum)
	for i, w := range weights {
		if !pendulum {
			expected += w * values[i] / total
			continue
		}
		for j, other := range weights {
			expected += w * other * max(values[i], values[j]) / (total * total)
		}
	}
	return values[*a.Slot] - expected - 10
}

// d4 + d6 落在这张场所牌上的骰对数。
func rollWeight(numbers []int) float64 {
	var weight int
	for _, sum := range numbers {
		weight += min(4, sum-1, 11-sum)
	}
	return float64(weight)
}

func (d *decision) destination(slot int) float64 {
	// 只在本次决策的本地席位投影上预测移动，不改传入的公开状态。
	oldSlot, immune := d.me.Slot, d.me.AttackImmune
	d.me.Slot, d.me.AttackImmune = slot, false
	defer func() { d.me.Slot, d.me.AttackImmune = oldSlot, immune }()

	place := d.place(slot)
	score := d.position()
	if d.me.role.ID == model.RoleKanako && d.kanakoAtShrine(d.me) {
		score += 60
	}
	if d.mode == Conservative {
		return score
	}
	// 场所行动可放弃。即使牌堆仍有牌，也不把负收益算成必付代价。
	var opportunity float64
	switch model.PlaceID(place) {
	case model.PlaceMagicForest:
		opportunity = d.bestSteal()
	case model.PlaceEientei:
		for i := range d.players {
			p := &d.players[i]
			if p.Alive {
				opportunity = max(opportunity, d.eientei(p, proto.AreaDamage), d.eientei(p, proto.AreaHeal))
			}
		}
	case model.PlaceHumanVillage:
		opportunity = max(d.deck(string(model.DeckHakurei)), d.deck(string(model.DeckMoriya)), d.deck(string(model.DeckKleinji)))
	default:
		opportunity = d.deck(place)
	}
	return score + max(0, opportunity)
}

func (d *decision) kanakoAtShrine(p *seat) bool {
	if d.place(p.Slot) == string(model.PlaceMoriya) {
		return true
	}
	// 公开状态没有 ForcedReveal 字段。已公开且有击杀记录时，保守地不押注领域扩展。
	if !d.abilities() || !slices.Contains(p.Equipment, model.CardExpandedOnbashira) ||
		(d.view.Ruleset.RevealCondition && p.Revealed && d.view.Memory.Kills[p.ID] > 0) {
		return false
	}
	for _, place := range d.view.State.Board.Places {
		if place.Place == string(model.PlaceMoriya) {
			return d.adjacent(p.Slot, place.Slot)
		}
	}
	return false
}

func (d *decision) reaches(p *seat, slot int) bool {
	if p.Revealed && p.role.ID == model.RoleYukari && d.abilities() {
		return true
	}
	return d.adjacent(p.Slot, slot) != d.set.EquipmentInvertsRange(p.pawn())
}

func (d *decision) position() float64 {
	me := d.me
	forced := d.set.EquipmentForcesAttack(me.pawn()) || (me.role.ID == model.RoleCirno && me.Revealed && d.abilities())
	var targets [8]string
	n := 0
	best := math.Inf(-1)
	var risk float64
	for i := range d.players {
		p := &d.players[i]
		if !p.Alive || p.ID == me.ID {
			continue
		}
		// 对手下回合还会移动；当前射程只是威胁折扣，不能当成必中的反击。
		if p.enemy > 0 && d.reaches(p, me.Slot) {
			damage := rules.AttackTaken(rules.ApplyBonus(2, d.set.EquipmentBonus(p.pawn())), me.defense, false)
			risk += p.enemy * float64(2*damage)
			if damage >= me.hp-me.Damage {
				risk += 30 * p.enemy
			}
		}
		if (forced || d.mode != Conservative) && d.reaches(me, p.Slot) {
			targets[n] = p.ID
			best = max(best, d.attack(targets[n:n+1], false))
			n++
		}
	}
	if n == 0 {
		return -risk
	}
	if d.set.EquipmentAttacksAllInRange(me.pawn()) {
		best = max(best, d.attack(targets[:n], true))
	}
	if !forced {
		best = max(best, 0)
	}
	return best - risk
}

func (d *decision) area(a proto.ActionDTO) float64 {
	var score float64
	switch model.PlaceID(a.Place) {
	case model.PlaceMagicForest:
		score = d.steal(a.Card)
	case model.PlaceEientei:
		score = d.eientei(d.player(a.Target), a.Mode)
	case model.PlaceHumanVillage:
		score = d.deck(a.Deck)
	default:
		score = d.deck(a.Place)
	}
	if score == 0 {
		return -0.01 // 没有装备、牌堆耗尽或效果被免疫时让给 pass。
	}
	return score
}

func (d *decision) risingGame(p *seat) bool {
	return p.role.ID == model.RoleEirin && p.Revealed && d.abilities()
}

func (d *decision) eientei(p *seat, mode string) float64 {
	if d.risingGame(p) {
		return 0
	}
	if mode == proto.AreaHeal {
		score := d.heal(p, 1)
		if d.risingGame(d.me) {
			score += max(0, d.heal(d.me, 1))
		}
		return score
	}
	if slices.Contains(p.Equipment, model.CardFrogSnakeOrnament) {
		return 0
	}
	return d.harm(p, 2, false)
}

func (d *decision) equipment(cardID string) float64 {
	return d.gearValue(d.me, cardID)
}

// gearValue 也用于估计原持有者的损失。已经持有的卡不能再算一次辉夜的获胜收益。
func (d *decision) gearValue(p *seat, id string) float64 {
	card, ok := d.set.Card(id)
	if !ok || card.Equip == nil {
		return 0
	}
	value := 3.0
	if p.role.ID == model.RoleKaguya {
		if len(p.Equipment)+1 >= d.threshold() && !slices.Contains(p.Equipment, id) {
			value += 5000
		} else {
			value += 18 + 6*float64(len(p.Equipment))
		}
	}
	switch id {
	case model.CardGungnir:
		for _, g := range p.guesses {
			if g.role.Camp == model.CampJiki || g.role.ID == model.RoleRemilia {
				value += 34 * g.prob
			}
		}
	case model.CardHakureiPad:
		// 攻防同时减一，残血时更重视防守。
		value += 6
		if p.hp-p.Damage <= 4 || p.role.ID == model.RoleCirno {
			value += 18
		}
	case model.CardOfferingBox, model.CardPendulum:
		value += 14
	case model.CardHakurouken, model.CardFrogSnakeOrnament:
		value += 8
	case model.CardMasterSpark:
		value += 6
		if p.role.ID == model.RoleRemilia && d.abilities() {
			value += 17
		}
	case model.CardPoetAndAnimal:
		if p.role.ID != model.RoleYukari || !d.abilities() {
			value += 9
		}
	case model.CardPhoenix:
		value += 11
		if p.role.ID == model.RoleCirno || p.hp-p.Damage <= 2 {
			value -= 12
		}
	default:
		value += 20 * float64(card.Equip.DamageBonus)
		if id == model.CardExpandedOnbashira && p.role.ID == model.RoleKanako && d.abilities() {
			value += 28
		}
		if card.Equip.TurnStart != "" {
			value += 14
		}
	}
	return value
}

func (d *decision) steal(cardID string) float64 {
	for i := range d.players {
		p := &d.players[i]
		if p.ID != d.me.ID && p.Alive && slices.Contains(p.Equipment, cardID) {
			return d.takeFrom(p, cardID)
		}
	}
	return 0
}

func (d *decision) bestSteal() float64 {
	var best float64
	for i := range d.players {
		p := &d.players[i]
		if p.ID == d.me.ID || !p.Alive {
			continue
		}
		for _, id := range p.Equipment {
			best = max(best, d.takeFrom(p, id))
		}
	}
	return best
}

func (d *decision) takeFrom(p *seat, id string) float64 {
	return d.equipment(id) + p.enemy*d.gearValue(p, id)
}
