package content

import (
	"fmt"
	"strconv"

	"touranki-core/internal/model"
)

// 自机 5 人的特殊能力实现（规则 §四）。
//
// 注意事项：只能通过 Effects 端口改变世界（G-3 / D-5）；需要选择对象的能力先得到空参数，
// 由 handler 挂起询问，回应后引擎以 params 再次调用同一个 handler。

// handleReimuDreamSeal 实现灵梦「灵符『夢想封印』」（1 次）。
//
// 效果：攻击时，把四面骰或六面骰其中 1 个改为任意点数。
// 询问在掷骰之后，由引擎的攻击帧挂点触发。
func handleReimuDreamSeal(effects Effects, owner string, params map[string]string) error {
	die, faceText := params["die"], params["face"]
	if die == "" || faceText == "" {
		return fmt.Errorf("%w: dream seal: missing die/face", ErrIllegalAbility)
	}
	face, err := strconv.Atoi(faceText)
	if err != nil {
		return fmt.Errorf("%w: dream seal: bad face %q", ErrIllegalAbility, faceText)
	}

	effects.AddUse(AbilityReimuDreamSeal)
	return effects.ModifyAttackDice(die, face)
}

// handleMarisaMasterSpark 实现魔理沙「恋符『Master Spark』」（每回合开始至累计伤害超过 6）。
func handleMarisaMasterSpark(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		return effects.AskPlayer(owner, AbilityMarisaMasterSpark,
			"指定 1 名其他玩家，造成六面骰骰目等量的伤害", otherAliveIDs(effects, owner))
	}
	if p := effects.Player(target); p == nil || !p.Alive || target == owner {
		return fmt.Errorf("%w: master spark: target %q", ErrIllegalAbility, target)
	}

	face := effects.RollFace(6)
	effects.AddUse(AbilityMarisaMasterSpark)
	effects.AddProgress(AbilityMarisaMasterSpark, face)
	return effects.DamageWithDice(target, face, model.CauseAbility, owner, 0, face)
}

func marisaMasterSparkAvailable(game *model.Game, owner string) bool {
	player := findPlayer(game, owner)
	return player != nil && player.Progress(AbilityMarisaMasterSpark) <= 6
}

// handleSakuyaEternalMeek 实现咲夜「奇术『エターナルミーク』」（1 次，回合开始）。
//
// 效果：选择对一名其他玩家造成 1d4 伤害，或获得场上的一件装备。
func handleSakuyaEternalMeek(effects Effects, owner string, params map[string]string) error {
	mode := params["option"]
	if mode == "" {
		options := []AbilityOption{{Value: "damage", Label: "对一名其他玩家造成 1d4 伤害"}}
		if len(equipmentOnField(effects, owner)) > 0 {
			options = append(options, AbilityOption{Value: "equipment", Label: "获得场上的一件装备"})
		}
		return effects.AskOption(owner, AbilitySakuyaEternalMeek, "", "选择能力效果", options)
	}

	switch mode {
	case "damage":
		target := params["target"]
		if target == "" {
			return effects.AskPlayer(owner, AbilitySakuyaEternalMeek,
				"选择受到 1d4 伤害的其他玩家", otherAliveIDs(effects, owner))
		}
		if player := effects.Player(target); player == nil || !player.Alive || target == owner {
			return fmt.Errorf("%w: eternal meek: target %q", ErrIllegalAbility, target)
		}
		face := effects.RollFace(4)
		effects.AddUse(AbilitySakuyaEternalMeek)
		return effects.DamageWithDice(target, face, model.CauseAbility, owner, face, 0)
	case "equipment":
		holderID := params["target"]
		if holderID == "" {
			holders := make([]string, 0)
			for _, player := range effects.Game().Players {
				if player != nil && player.Alive && player.ID != owner && len(player.Equipment) > 0 {
					holders = append(holders, player.ID)
				}
			}
			return effects.AskPlayer(owner, AbilitySakuyaEternalMeek,
				"选择要取得装备的玩家", holders)
		}
		holder := effects.Player(holderID)
		if holder == nil || !holder.Alive || holderID == owner || len(holder.Equipment) == 0 {
			return fmt.Errorf("%w: eternal meek: holder %q", ErrIllegalAbility, holderID)
		}
		cardID := params["card"]
		if cardID == "" {
			return effects.AskEquipment(owner, AbilitySakuyaEternalMeek,
				"选择获得场上的一件装备", append([]string(nil), holder.Equipment...))
		}
		if !holder.HasEquipment(cardID) {
			return fmt.Errorf("%w: eternal meek: equipment %q", ErrIllegalAbility, cardID)
		}
		effects.AddUse(AbilitySakuyaEternalMeek)
		if err := effects.LoseEquipment(holderID, cardID); err != nil {
			return err
		}
		return effects.GainEquipment(owner, cardID, holderID)
	default:
		return fmt.Errorf("%w: eternal meek: mode %q", ErrIllegalAbility, mode)
	}
}

func equipmentOnField(effects Effects, owner string) []string {
	cards := make([]string, 0)
	for _, player := range effects.Game().Players {
		if player != nil && player.Alive && player.ID != owner {
			cards = append(cards, player.Equipment...)
		}
	}
	return cards
}

// handleYoumuSatelliteSlash 实现妖梦「待宵反射卫星斩」。
//
// 效果：受到攻击伤害时，立刻对攻击自己的角色进行攻击（可越射程；致死时先于死亡处理）。
// 引擎在伤害帧里询问，回应后以 params["target"]（攻击者）再次调用本函数。
func handleYoumuSatelliteSlash(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		return fmt.Errorf("%w: satellite slash: missing attacker", ErrIllegalAbility)
	}
	effects.AddUse(AbilityYoumuSatelliteSlash)
	return effects.CounterAttackBare(owner, target)
}

// handleSanaeMiracleFruit 实现早苗「奇迹『ミラクルフルーツ』」。
//
// 效果：攻击时可以放弃普通攻击，选择一名玩家回复等于本次攻击伤害的伤害值。
func handleSanaeMiracleFruit(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		return effects.AskPlayer(owner, AbilitySanaeMiracleFruit,
			"选择一名玩家，回复等于本次攻击伤害的伤害值", alivePlayerIDs(effects.Game()))
	}
	if player := effects.Player(target); player == nil || !player.Alive {
		return fmt.Errorf("%w: miracle fruit: target %q", ErrIllegalAbility, target)
	}
	effects.AddUse(AbilitySanaeMiracleFruit)
	return effects.HealAttackDamage(target)
}
