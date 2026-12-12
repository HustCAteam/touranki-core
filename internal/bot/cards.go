package bot

import (
	"math"
	"slices"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

func (d *decision) deck(deck string) float64 {
	return d.drawValue(model.DeckID(deck), nil)
}

// 法力经典先定收件人再抽牌，与抽到自己的手里、看过卡面再选人不同。
func (d *decision) hourin(target *seat) float64 {
	return d.drawValue(model.DeckKleinji, target)
}

// 只扣除明装及自己手里的副本；弃牌只知道数量，不能据此猜确定的下一张。
func (d *decision) drawValue(deck model.DeckID, target *seat) float64 {
	if info, ok := d.view.State.Decks[string(deck)]; ok && info.Remaining == 0 && (info.Discard == 0 || d.view.Ruleset.NoDeckRefill) {
		return 0
	}
	var sum, count int
	for _, card := range d.set.Cards {
		if card.Deck != deck || !card.Dealable() {
			continue
		}
		copies := card.Copies
		if card.Kind == model.CardEquipment {
			for i := range d.players {
				if slices.Contains(d.players[i].Equipment, card.ID) {
					copies--
				}
			}
		}
		if deck == model.DeckKleinji {
			for _, held := range d.view.Private.Hand {
				if held.ID == card.ID {
					copies--
				}
			}
		}
		if copies <= 0 {
			continue
		}
		var score float64
		switch {
		case card.Kind == model.CardEquipment:
			score = d.equipment(card.ID)
		case target != nil:
			score = d.give(card.ID, target)
		case deck == model.DeckKleinji:
			score = max(0, d.play(card.ID))
		default:
			score = d.shrineDraw(card.Handler)
		}
		// 先定点再累加，避免 map 迭代次序经浮点舍入打破同分。
		sum += copies * int(math.Round(score*100))
		count += copies
	}
	if count == 0 {
		return 0
	}
	return float64(sum) / float64(100*count)
}

func (d *decision) moriyaHit(p *seat, amount int) float64 {
	if slices.Contains(p.Equipment, model.CardOfferingBox) {
		return 0
	}
	return d.harm(p, amount, false)
}

func (d *decision) shrineDraw(handler string) float64 {
	me := d.me
	switch handler {
	case content.HandlerHakureiShavedIce, content.HandlerHakureiIncidentResolved, content.HandlerMoriyaIncidentOccurs:
		if !me.Revealed && !slices.ContainsFunc(d.view.Legal, func(a proto.ActionDTO) bool { return a.Type == proto.ActionReveal }) {
			return 0
		}
	}
	switch handler {
	case content.HandlerMoriyaKaguyaTreasure:
		return d.bestSteal()
	case content.HandlerMoriyaLittleDevil:
		if len(me.Equipment) == 0 {
			return d.moriyaHit(me, 1)
		}
		loss := math.Inf(1)
		for _, id := range me.Equipment {
			loss = min(loss, d.equipment(id))
		}
		return -loss
	case content.HandlerMoriyaUndergroundRose, content.HandlerHakureiLastJudgement:
		var score float64
		for i := range d.players {
			p := &d.players[i]
			if !p.Alive {
				continue
			}
			if handler == content.HandlerHakureiLastJudgement {
				if p != me && !d.risingGame(p) {
					score += d.harm(p, 2, false)
				}
				continue
			}
			for _, place := range d.view.State.Board.Places {
				if place.Slot == p.Slot {
					score += rollWeight(place.Numbers) * d.moriyaHit(p, 3) / 24
					break
				}
			}
		}
		return score
	case content.HandlerMoriyaServantFlier, content.HandlerMoriyaPatchouliMagic, content.HandlerMoriyaCursedDoll,
		content.HandlerHakureiEienteiHeal, content.HandlerHakureiEienteiBad:
		allowSelf := handler == content.HandlerMoriyaServantFlier || handler == content.HandlerHakureiEienteiBad
		best := math.Inf(-1)
		for i := range d.players {
			p := &d.players[i]
			if p.Alive && (p != me || allowSelf) {
				best = max(best, d.shrineTarget(handler, p))
			}
		}
		switch handler {
		case content.HandlerMoriyaServantFlier:
			return best + d.heal(me, 1)
		case content.HandlerMoriyaPatchouliMagic:
			return best + d.moriyaHit(me, 2)
		case content.HandlerMoriyaCursedDoll:
			return best + d.moriyaHit(me, 3)/3
		}
		return best
	case content.HandlerHakureiSatoriEye:
		if me.role.Camp == model.CampBoss && !me.Revealed && me.role.ID != model.RoleNue {
			return -exposureCost
		}
	case content.HandlerMoriyaIncidentOccurs:
		if me.role.Camp == model.CampBoss {
			return d.heal(me, me.Damage)
		}
	}
	if d.risingGame(me) {
		return 0
	}
	switch handler {
	case content.HandlerHakureiSake:
		return d.heal(me, 2)
	case content.HandlerHakureiPocketWatch:
		return 40
	case content.HandlerHakureiSangetsu:
		return 20
	case content.HandlerHakureiIncidentResolved:
		if me.role.Camp == model.CampJiki {
			return d.heal(me, me.Damage)
		}
	case content.HandlerHakureiShavedIce:
		limit := 10
		if me.role.Camp == model.CampYajiuma {
			limit = 9
		}
		if me.hp-me.Damage <= limit {
			return d.heal(me, me.Damage)
		}
	}
	return 0
}

// 只评价因选择目标而改变的部分，自伤或抽卡者的回复由 shrineDraw 计入。
func (d *decision) shrineTarget(handler string, p *seat) float64 {
	switch handler {
	case content.HandlerMoriyaServantFlier, content.HandlerMoriyaPatchouliMagic:
		return d.moriyaHit(p, 2)
	case content.HandlerMoriyaCursedDoll:
		return d.moriyaHit(p, 3) * 2 / 3
	}
	if d.risingGame(p) {
		return 0
	}
	if handler == content.HandlerHakureiEienteiBad {
		return d.setDamage(p, 7)
	}
	var score float64
	for roll := 1; roll <= 6; roll++ {
		score += d.heal(p, roll)
	}
	return score / 6
}

func (d *decision) play(cardID string) float64 {
	card, _ := d.set.Card(cardID)
	if card.Kind == model.CardEquipment {
		return d.equipment(cardID)
	}
	best := math.Inf(-1)
	for i := range d.players {
		p := &d.players[i]
		if p != d.me && p.Alive {
			best = max(best, d.give(cardID, p))
		}
	}
	// 不生效的卡留到以后，尤其避免现在给敌人回复。
	return best - 0.5
}

func (d *decision) give(cardID string, target *seat) float64 {
	card, _ := d.set.Card(cardID)
	effect := card.Klein
	if effect == nil {
		return 0
	}
	if effect.RevealToGiver {
		if target.role.ID != "" {
			return 0
		}
		return 12 + float64(target.Damage)
	}
	if target.role.ID != "" {
		return d.klein(effect, d.me, target)
	}
	// 同一项假设同时决定阵营、当前 HP、条件分支和击杀价值，不能把
	// 「可能是队友」的平均敌意乘上「仅对 BOSS 生效」的伤害。
	var score float64
	p := *target
	p.guesses = []guess{{prob: 1}}
	for _, g := range target.guesses {
		p.role, p.hp = g.role, g.role.HP
		p.guesses[0].role = g.role
		p.enemy = d.hostility(&p, g.role)
		score += g.prob * d.klein(effect, d.me, &p)
	}
	return score
}

func (d *decision) obey(cardID string) float64 {
	card, _ := d.set.Card(cardID)
	if card.Klein == nil || card.Klein.RevealToGiver {
		return 0
	}
	var giver *seat
	if ctx := d.view.Pending.Context; ctx != nil {
		giver = d.player(ctx.Player)
	}
	return d.klein(card.Klein, giver, d.me)
}

func (d *decision) klein(effect *model.KleinEffect, giver, receiver *seat) float64 {
	hp := receiver.role.HP - receiver.Damage
	matches := (len(effect.Camps) == 0 || slices.Contains(effect.Camps, receiver.role.Camp)) &&
		hp >= effect.MinHP && (effect.MaxHP == 0 || hp <= effect.MaxHP)
	// 鵺即使暗置也能拒绝负面指示。估算别人收卡时考虑豁免，本人则交给答复策略比较。
	canIgnore := receiver != d.me && receiver.role.ID == model.RoleNue && d.abilities()
	if !matches {
		if effect.TakeEquipment > 0 && giver != nil {
			return d.kleinTransfer(giver, receiver, receiver)
		}
		return 0
	}
	if effect.GiveEquipment > 0 {
		if canIgnore {
			return 0
		}
		if len(receiver.Equipment) == 0 {
			return d.harm(receiver, effect.GiveEquipment, false)
		}
		if giver != nil {
			return d.kleinTransfer(receiver, giver, receiver)
		}
		return 0
	}
	damage, heal := effect.Damage, effect.Heal
	for _, branch := range effect.Branches {
		if branch.MaxHP == 0 || hp <= branch.MaxHP {
			damage, heal = branch.Damage, branch.Heal
			break
		}
	}
	if heal > 0 && receiver.Damage == 0 && effect.ZeroDamageDamage > 0 {
		damage, heal = effect.ZeroDamageDamage, 0
	}
	if damage > 0 && !canIgnore {
		return d.harm(receiver, damage, false)
	}
	return d.heal(receiver, heal)
}

// E 系列总是由收卡者挑装备：被索取时交出价值最低的，反拿时取最好的。
func (d *decision) kleinTransfer(from, to, chooser *seat) float64 {
	best := math.Inf(-1)
	var score float64
	for _, id := range from.Equipment {
		loss, gain := d.gearValue(from, id), d.gearValue(to, id)
		preference := gain
		if from == chooser {
			preference = -loss
		}
		if preference > best {
			best = preference
			if from == d.me {
				score = -loss - to.enemy*gain
			} else {
				score = gain + from.enemy*loss
			}
		}
	}
	return score
}
