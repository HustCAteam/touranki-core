package content

import (
	"slices"

	"touranki-core/internal/model"
)

// 命莲寺卡的效果实现（卡面数据见 cards.go）。
//
// 规则（规则 §二・命莲寺卡）：抽到卡的人把卡交给一名其他玩家；收卡者按卡面自行判断条件是否
// 成立，然后宣言「遵从指示」或「什么都不会发生」。**引擎不校验宣言与真值是否一致**——否则会
// 泄露收卡者的阵营（封兽鵺也就无法撒谎，规则 §四）。因此这些 handler 只在「遵从」时被调用，
// 内部按卡面写明的分支（阵营 / HP 分段）结算。
//
// 参数约定：owner 是递卡者（卡面里的「我」），target 是收到卡的人。

// handleKleinInstruction 实现「判定后受到伤害 / 回复」的命莲寺卡（A / B / C / D 系列）。
func handleKleinInstruction(effects Effects, card model.Card, owner, target string) error {
	effect := card.Klein
	if effect == nil {
		return nil
	}
	receiver := effects.Player(target)
	if receiver == nil {
		return nil
	}

	damage, heal := effect.Damage, effect.Heal
	if len(effect.Branches) > 0 {
		// 按当前 HP 选分支：顺序命中，MaxHP 为 0 的是兜底分支。
		current := currentHP(effects, target)
		damage, heal = 0, 0
		for _, branch := range effect.Branches {
			if branch.MaxHP == 0 || current <= branch.MaxHP {
				damage, heal = branch.Damage, branch.Heal
				break
			}
		}
	}

	// D 系列例外：当前伤害值为 0 时不进行回复，改为受到固定伤害。
	if heal > 0 && effect.ZeroDamageDamage > 0 && receiver.Damage == 0 {
		return effects.Damage(target, effect.ZeroDamageDamage, model.CauseCard, owner)
	}
	if heal > 0 {
		if err := effects.Heal(target, heal, model.CauseCard, owner); err != nil {
			return err
		}
	}
	if damage > 0 {
		return effects.Damage(target, damage, model.CauseCard, owner)
	}
	return nil
}

// handleKleinEquipment 实现 E 系列：命中判定时交给递卡者一件装备（自己没有装备则受固定伤害）；
// 未命中判定时从递卡者处取走一件装备。
//
// 注意事项（简化）：卡面没有写由谁挑选装备，这里按持有 / 装备区顺序取第一件（已在 cards.go
// 的 Partial 标注）。
func handleKleinEquipment(effects Effects, card model.Card, owner, target string) error {
	effect := card.Klein
	if effect == nil || owner == "" || target == "" || owner == target {
		return nil
	}
	receiver := effects.Player(target)
	if receiver == nil {
		return nil
	}

	if kleinConditionMatches(effects, card, target) {
		mine := append([]string(nil), receiver.Equipment...)
		if len(mine) == 0 {
			if effect.GiveEquipment > 0 {
				return effects.Damage(target, effect.GiveEquipment, model.CauseCard, owner)
			}
			return nil
		}
		return transferEquipment(effects, target, owner, mine[0])
	}

	giverEquipment := equipmentOf(effects, owner)
	if len(giverEquipment) == 0 {
		return nil
	}
	return transferEquipment(effects, owner, target, giverEquipment[0])
}

// handleKleinReveal 实现南无三：把角色卡交给递卡者（只对递卡者显示真实身份）。
func handleKleinReveal(effects Effects, card model.Card, owner, target string) error {
	if card.Klein == nil || !card.Klein.RevealToGiver || owner == "" || owner == target {
		return nil
	}
	return effects.ShowRoleTo(target, owner)
}

// handleKleinNoEffect 实现「发给其他玩家时没有效果」的命莲寺卡（法力经典）。
//
// 注意事项：这张卡的用途是留在自己的装备区（见 EquipEffect.TurnStart），交给别人时无事发生。
func handleKleinNoEffect(Effects, model.Card, string, string) error { return nil }

// handleHourinScripture 实现法力经典在自己回合开始时的效果：抽一张命莲寺卡并立即使用。
//
// 流程：先由持卡者选择一名其他玩家（引擎挂起 choose_player），回应后引擎以该玩家为 target
// 再次调用本 handler，此时才真正抽卡交付。
func handleHourinScripture(effects Effects, card model.Card, owner, target string) error {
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

// currentHP 返回玩家的当前 HP（角色 HP 减去伤害值）。
func currentHP(effects Effects, playerID string) int {
	player := effects.Player(playerID)
	if player == nil {
		return 0
	}
	role, ok := Roles()[player.Role]
	if !ok {
		return 0
	}
	return role.HP - player.Damage
}

// kleinConditionMatches 判定卡面写的条件是否成立：阵营命中任一项，且当前 HP 落在区间内。
//
// 注意事项：只在卡面把两条分支都写出来时使用（E 系列的「是 / 不是」都对应一条指示）；
// 「收卡者是否如实宣言」仍由人不校验。
func kleinConditionMatches(effects Effects, card model.Card, playerID string) bool {
	effect := card.Klein
	if effect == nil {
		return false
	}
	player := effects.Player(playerID)
	if player == nil {
		return false
	}
	if len(effect.Camps) > 0 {
		role, ok := Roles()[player.Role]
		if !ok || !slices.Contains(effect.Camps, role.Camp) {
			return false
		}
	}
	current := currentHP(effects, playerID)
	if effect.MinHP > 0 && current < effect.MinHP {
		return false
	}
	if effect.MaxHP > 0 && current > effect.MaxHP {
		return false
	}
	return true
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
	if err := effects.GainEquipment(to, cardID); err != nil {
		return err
	}
	effects.Emit(model.EventEquipmentGained, model.EventData{Player: to, CardID: cardID, By: from})
	return nil
}
