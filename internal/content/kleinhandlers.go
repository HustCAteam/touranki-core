package content

import (
	"slices"

	"touranki-core/internal/model"
)

// 命莲寺卡的效果实现（卡面数据见 cards.go）。
//
// 规则（规则 §二・命莲寺卡）：抽到卡的人把卡交给一名其他玩家；收卡者公开宣言「遵从指示」
// 或「什么都不会发生」。引擎始终按卡面真值（阵营 / 当前 HP）结算；只有封兽鵺拥有
// 「正体不明之种」且宣言后者时可以忽略本应生效的指示。
//
// 参数约定：owner 是递卡者（卡面里的「我」），target 是收到卡的人。

// handleKleinInstruction 实现「判定后受到伤害 / 回复」的命莲寺卡（A / B / C / D 系列）。
func handleKleinInstruction(effects Effects, card model.Card, owner string, params map[string]string) error {
	effect := card.Klein
	if effect == nil {
		return nil
	}
	target := params["target"]
	receiver := effects.Player(target)
	if receiver == nil {
		return nil
	}
	if len(effect.Camps) > 0 && !kleinConditionMatches(effects, card, target) {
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

// handleKleinEquipment 实现 E 系列，并让收卡者选择实际转移的装备。
func handleKleinEquipment(effects Effects, card model.Card, owner string, params map[string]string) error {
	effect := card.Klein
	target := params["target"]
	if effect == nil || owner == "" || target == "" || owner == target {
		return nil
	}
	receiver := effects.Player(target)
	if receiver == nil {
		return nil
	}

	from, to := owner, target
	candidates := equipmentOf(effects, owner)
	if kleinConditionMatches(effects, card, target) {
		from, to = target, owner
		candidates = append([]string(nil), receiver.Equipment...)
		if len(candidates) == 0 {
			if effect.GiveEquipment > 0 {
				return effects.Damage(target, effect.GiveEquipment, model.CauseCard, owner)
			}
			return nil
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	cardID := params["card"]
	if cardID == "" {
		if len(candidates) == 1 {
			cardID = candidates[0]
		} else {
			return effects.AskCardEquipment(target, card.ID, "选择要转移的一件装备", candidates)
		}
	}
	return transferEquipment(effects, from, to, cardID)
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

// kleinConditionMatches 判定卡面写的真实条件是否成立：阵营命中任一项，且当前 HP 落在区间内。
// E 系列的成立与不成立分支都由这个结果选择，不依赖玩家的公开宣言。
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
	return effects.GainEquipment(to, cardID, from)
}
