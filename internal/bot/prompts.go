package bot

import (
	"encoding/json"
	"slices"
	"strconv"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

// 只读答复者收到的结构化上下文，不用题面、选项顺序或内部 handler 参数。
func (d *decision) respond(a proto.ActionDTO) float64 {
	pending := d.view.Pending
	ctx := pending.Context
	if ctx == nil {
		ctx = &proto.PendingContext{}
	}
	var card model.Card
	if info := pending.PrivateInfo; info != nil && info.Card != nil {
		card = d.set.Cards[info.Card.ID]
	}
	switch pending.Kind {
	case proto.PromptChoosePlace, proto.PromptChoosePlaceCard:
		slot, _ := strconv.Atoi(string(a.Value))
		if pending.Kind == proto.PromptChoosePlaceCard {
			return d.flare(slot, 1)
		}
		return d.destination(slot)
	case proto.PromptChooseDice:
		return d.changeDie(ctx, a.Value)
	case proto.PromptRollDice:
		return 1 // 地底蔷薇必须投骰，不能按尚未揭晓的骰目作决定。
	case proto.PromptYesNo:
		if string(a.Value) == "true" {
			return d.accept(ctx, card)
		}
		return 0
	}
	var value string
	if err := json.Unmarshal(a.Value, &value); err != nil {
		return -1
	}
	switch pending.Kind {
	case proto.PromptChooseMode:
		return d.chooseMode(ctx, value)
	case proto.PromptChoosePlayer:
		return d.choosePlayer(ctx, card, d.player(value))
	case proto.PromptChooseEquipment:
		return d.chooseEquipment(ctx, card, value)
	case proto.PromptChooseDeck:
		return d.deck(value)
	case proto.PromptKleinResolve:
		if value == "nothing" {
			return 0
		}
		gain := d.obey(card.ID)
		if d.me.role.ID == model.RoleNue && d.abilities() {
			return gain // 只有鵺的宣言能实际阻止指示，且不能阻止南无三。
		}
		if gain != 0 || card.Klein != nil && card.Klein.RevealToGiver {
			return 1
		}
		return -1
	}
	return 0
}

func (d *decision) changeDie(ctx *proto.PendingContext, value json.RawMessage) float64 {
	var change struct {
		Die  string
		Face int
	}
	if err := json.Unmarshal(value, &change); err != nil {
		return -1
	}
	d4, d6 := ctx.D4, ctx.D6
	if change.Die == model.DieD4 {
		d4 = change.Face
	} else {
		d6 = change.Face
	}
	before := d.attackRoll(ctx.Targets, ctx.AttackAll, ctx.D4, ctx.D6)
	after := d.attackRoll(ctx.Targets, ctx.AttackAll, d4, d6)
	return after - before - dreamSealReserve
}

func (d *decision) chooseMode(ctx *proto.PendingContext, value string) float64 {
	switch ctx.Ability {
	case content.AbilityUtsuhoNuclearRampage:
		if value == "apply" {
			for _, place := range d.view.State.Board.Places {
				if slices.Contains(place.Numbers, ctx.D4+ctx.D6) {
					return d.flare(place.Slot, 3)
				}
			}
		}
		if value == "prevent" {
			return 0.01
		}
	case content.AbilityNueRyuujiBow:
		return d.skillTarget(ctx.Ability, value, d.player(ctx.Player))
	case content.AbilitySakuyaEternalMeek:
		return d.bestTarget(ctx.Ability, value)
	}
	return 0
}

func (d *decision) choosePlayer(ctx *proto.PendingContext, card model.Card, p *seat) float64 {
	if p == nil {
		return 0
	}
	if ctx.Reason == "klein_target" {
		return d.give(card.ID, p)
	}
	switch card.Handler {
	case content.HandlerKleinjiNoEffect: // 法力经典回合开始时，尚未抽出要交付的卡。
		return d.hourin(p)
	case content.HandlerMoriyaLittleDevil:
		if p.role.ID == model.RoleKaguya && len(p.Equipment)+1 >= d.threshold() {
			return -5000
		}
		return -15 * p.enemy
	case content.HandlerHakureiEienteiHeal, content.HandlerHakureiEienteiBad, content.HandlerMoriyaServantFlier, content.HandlerMoriyaPatchouliMagic, content.HandlerMoriyaCursedDoll:
		return d.shrineTarget(card.Handler, p)
	}
	switch ctx.Ability {
	case content.AbilitySanaeMiracleFruit:
		return d.heal(p, ctx.Amount)
	case content.AbilityNueRyuujiBow:
		value := d.skillTarget(ctx.Ability, "damage", p)
		for _, a := range d.view.Private.Abilities {
			if a.ID == ctx.Ability && a.Progress > 0 {
				return value
			}
		}
		return max(value, d.heal(p, 1))
	}
	return d.skillTarget(ctx.Ability, ctx.Effect, p)
}

func (d *decision) chooseEquipment(ctx *proto.PendingContext, card model.Card, item string) float64 {
	switch {
	case card.Handler == content.HandlerMoriyaLittleDevil:
		return -d.equipment(item)
	case card.Handler == content.HandlerKleinjiEquipment:
		// E 系列匹配时交出自己的装备，不匹配时从递卡者处取得。
		if slices.Contains(card.Klein.Camps, d.me.role.Camp) {
			return -d.equipment(item)
		}
		return d.equipment(item)
	case ctx.Ability == content.AbilitySakuyaEternalMeek || card.Handler == content.HandlerMoriyaKaguyaTreasure:
		return d.steal(item)
	default:
		return d.equipment(item)
	}
}

func (d *decision) accept(ctx *proto.PendingContext, card model.Card) float64 {
	if ctx.Ability == content.AbilityCirnoFreezeAtmosphere {
		return 11000 // 自救优先于托管的安全跳过。
	}
	switch ctx.Reason {
	case "take_all_loot", "kaguya_loot":
		return d.loot(ctx)
	case "klein_keep":
		return d.equipment(card.ID)
	case "eirin_mirror":
		return d.mirror(ctx)
	case "card_effect":
		if card.Handler == content.HandlerMoriyaKaguyaTreasure {
			return d.bestSteal()
		}
	}
	if d.mode == Conservative {
		return -1
	}
	switch ctx.Reason {
	case "kanako_reveal":
		return d.kanakoReveal() - exposureCost
	case "card_effect":
		switch card.Handler {
		case content.HandlerMoriyaServantFlier:
			if d.abilities() && !d.me.Revealed && d.me.Damage < d.me.hp {
				return d.heal(d.me, 2) - exposureCost
			}
		case content.HandlerHakureiShavedIce, content.HandlerHakureiIncidentResolved, content.HandlerMoriyaIncidentOccurs:
			if d.me.role.ID == model.RoleCirno {
				return -1 // 保留濒死自救
			}
			return d.heal(d.me, d.me.Damage) - exposureCost
		}
	}
	switch ctx.Ability {
	case content.AbilitySanaeMiracleFruit:
		return d.bestHeal(ctx.Amount) - d.attackRoll(ctx.Targets, ctx.AttackAll, ctx.D4, ctx.D6)
	case content.AbilityYoumuSatelliteSlash:
		return d.attack([]string{ctx.Player}, false)
	case content.AbilityKomachiHiganRetour:
		if d.me.hp-d.me.Damage <= 2 || !d.komachiWindow() {
			return -1
		}
		// 再攻时自己已扣血，反击致死风险必须按余血计算。
		cost := d.harm(d.me, 2, false)
		d.me.Damage += 2
		value := d.attack([]string{ctx.Player}, false)
		d.me.Damage -= 2
		return value + cost
	case content.AbilityMarisaMasterSpark:
		return d.bestTarget(ctx.Ability, "")
	case content.AbilitySakuyaEternalMeek:
		return d.meek()
	case content.AbilityParseeJealousy:
		return d.heal(d.me, 1)
	case content.AbilityEirinChuutenNoTenchi:
		return d.switchNeighbor()
	}
	return -1
}

func (d *decision) bestHeal(amount int) float64 {
	best := 0.0
	for i := range d.players {
		if p := &d.players[i]; p.Alive {
			best = max(best, d.heal(p, amount))
		}
	}
	return best
}

func (d *decision) mirror(ctx *proto.PendingContext) float64 {
	switch ctx.Effect {
	case "damage":
		return d.harm(d.me, ctx.Amount, false)
	case "heal":
		return d.heal(d.me, ctx.Amount)
	case "set_damage":
		return d.setDamage(d.me, ctx.Amount)
	case "reset_damage":
		return d.heal(d.me, d.me.Damage)
	case "attack_immunity":
		if !d.me.AttackImmune {
			return 15
		}
	case "extra_turn":
		return 40 * float64(ctx.Amount)
	}
	return 0
}

func (d *decision) loot(ctx *proto.PendingContext) float64 {
	victim := d.player(ctx.Player)
	if victim == nil {
		return 0
	}
	total, best := 0.0, 0.0
	for _, item := range victim.Equipment {
		value := d.equipment(item)
		total += value
		best = max(best, value)
	}
	if ctx.Reason == "kaguya_loot" {
		return best
	}
	// 拒绝全取仍然可以挑选一件；比较多拿其余装备的边际收益。
	if d.me.role.ID == model.RoleKaguya && len(d.me.Equipment)+len(victim.Equipment) >= d.threshold() {
		return 5000
	}
	return total - best
}
