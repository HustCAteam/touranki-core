package content

import (
	"slices"

	"touranki-core/internal/model"
)

// KleinInstruction 是收卡者此时应执行的指示；零值表示没有指示。
// 判定的是卡面指示，不是最终数值变化，例如满血时被要求回复仍须遵从。
type KleinInstruction struct {
	Damage, Heal                 int
	GiveEquipment, TakeEquipment bool
	RevealToGiver                bool
}

// ResolveKlein 为宣言、实际结算和 Bot 估值选择同一条卡面分支。鵺是否无视指示另行决定。
func ResolveKlein(effect *model.KleinEffect, role model.Role, damage int, equipment, giverEquipment []string) KleinInstruction {
	if effect.RevealToGiver {
		return KleinInstruction{RevealToGiver: true}
	}
	hp := role.HP - damage
	if len(effect.Camps) > 0 && !slices.Contains(effect.Camps, role.Camp) ||
		hp < effect.MinHP || effect.MaxHP > 0 && hp > effect.MaxHP {
		// E 系列未命中时反向取装备；递卡者没有装备才无事发生。
		return KleinInstruction{TakeEquipment: effect.TakeEquipment > 0 && len(giverEquipment) > 0}
	}
	if effect.GiveEquipment > 0 {
		if len(equipment) == 0 {
			return KleinInstruction{Damage: effect.GiveEquipment}
		}
		return KleinInstruction{GiveEquipment: true}
	}
	result := KleinInstruction{Damage: effect.Damage, Heal: effect.Heal}
	for _, branch := range effect.Branches {
		if branch.MaxHP == 0 || hp <= branch.MaxHP {
			result.Damage, result.Heal = branch.Damage, branch.Heal
			break
		}
	}
	if result.Heal > 0 && damage == 0 && effect.ZeroDamageDamage > 0 {
		return KleinInstruction{Damage: effect.ZeroDamageDamage}
	}
	return result
}

// handleKleinInstruction 执行卡面分支。E 系列的两个转移方向都由收卡者选装备。
func handleKleinInstruction(effects Effects, card model.Card, owner string, params map[string]string) error {
	target := params["target"]
	instruction := effects.KleinInstruction(card.Klein, owner, target)
	switch {
	case instruction.Damage > 0:
		return effects.Damage(target, instruction.Damage, model.CauseCard, owner)
	case instruction.Heal > 0:
		return effects.Heal(target, instruction.Heal, model.CauseCard, owner)
	case instruction.GiveEquipment, instruction.TakeEquipment:
		from, to := owner, target
		if instruction.GiveEquipment {
			from, to = target, owner
		}
		cardID := params["card"]
		if cardID == "" {
			candidates := effects.Player(from).Equipment
			if len(candidates) > 1 {
				return effects.AskCardEquipment(target, card.ID, "选择要转移的一件装备", candidates)
			}
			cardID = candidates[0]
		}
		return transferEquipment(effects, from, to, cardID)
	}
	return nil
}

// handleKleinReveal 实现南无三：把角色卡交给递卡者（只对递卡者显示真实身份）。
func handleKleinReveal(effects Effects, card model.Card, owner string, params map[string]string) error {
	target := params["target"]
	if card.Klein == nil || !card.Klein.RevealToGiver || owner == "" || owner == target {
		return nil
	}
	return effects.ShowRoleTo(target, owner)
}

// handleKleinNoEffect 实现「发给其他玩家时没有效果」的命莲寺卡（法力经典）。
func handleKleinNoEffect(Effects, model.Card, string, map[string]string) error { return nil }

// handleHourinScripture 实现法力经典在自己回合开始时的效果：抽一张命莲寺卡并立即使用。
//
// 流程：先由持卡者选择一名其他玩家（引擎挂起 choose_player），回应后引擎以该玩家为 target
// 再次调用本 handler，此时才真正抽卡交付。
func handleHourinScripture(effects Effects, card model.Card, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		candidates := otherAliveIDs(effects, owner)
		if len(candidates) == 0 {
			return nil
		}
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardPlayer(owner, card.ID, "法力经典：选择一名玩家交付命莲寺卡", candidates)
		}
	}
	return effects.GiveKleinjiCard(owner, target)
}

// transferEquipment 把一件装备从 from 转到 to，并记一条公开事件。
func transferEquipment(effects Effects, from, to, cardID string) error {
	if from == "" || to == "" || cardID == "" || from == to {
		return nil
	}
	holder := effects.Player(from)
	if holder == nil || !holder.HasEquipment(cardID) {
		return nil
	}
	if err := effects.LoseEquipment(from, cardID); err != nil {
		return err
	}
	return effects.GainEquipment(to, cardID, from)
}
