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
// 效果：攻击处于公开身份状态的 BOSS 阵营角色时，把四面骰或六面骰其中 1 个改为任意点数。
// 询问在掷骰之后（歧义 5），由引擎的攻击帧挂点触发。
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

// handleMarisaMasterSpark 实现魔理沙「恋符『マスタースパーク』」（1 次，回合开始）。
//
// 效果：指定 1 名对象，对其造成「掷 1 个六面骰，骰目等量」的伤害。
func handleMarisaMasterSpark(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		return effects.AskPlayer(owner, AbilityMarisaMasterSpark,
			"指定 1 名对象，造成六面骰骰目等量的伤害", alivePlayerIDs(effects.Game()))
	}
	if p := effects.Player(target); p == nil || !p.Alive {
		return fmt.Errorf("%w: master spark: target %q", ErrIllegalAbility, target)
	}

	face := effects.RollFace(6)
	effects.AddUse(AbilityMarisaMasterSpark)
	return effects.DamageWithDice(target, face, model.CauseAbility, owner, 0, face)
}

// handleSakuyaEternalMeek 实现咲夜「奇术『エターナルミーク』」（1 次，回合开始）。
//
// 效果：指定 1 名对象，造成「掷 1 个四面骰，骰目等量」的伤害；或夺取该对象 1 件装备。
// 模式由 params["mode"] 指定（缺省为造成伤害）。
func handleSakuyaEternalMeek(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		return effects.AskPlayer(owner, AbilitySakuyaEternalMeek,
			"指定 1 名对象：造成四面骰伤害，或夺取其 1 件装备", alivePlayerIDs(effects.Game()))
	}
	player := effects.Player(target)
	if player == nil || !player.Alive {
		return fmt.Errorf("%w: eternal meek: target %q", ErrIllegalAbility, target)
	}

	effects.AddUse(AbilitySakuyaEternalMeek)
	if params["option"] == "" && params["mode"] == "" {
		return effects.AskOption(owner, AbilitySakuyaEternalMeek, target, "选择效果：造成四面骰伤害，或夺取对方 1 件装备",
			[]AbilityOption{
				{Value: "damage", Label: "造成伤害"},
				{Value: "equipment", Label: "夺取 1 件装备"},
			})
	}
	if params["option"] != "equipment" && params["mode"] != "equipment" {
		face := effects.RollFace(4)
		return effects.DamageWithDice(target, face, model.CauseAbility, owner, face, 0)
	}

	cardID := params["card"]
	if cardID == "" {
		if len(player.Equipment) == 0 {
			return fmt.Errorf("%w: eternal meek: %q has no equipment", ErrIllegalAbility, target)
		}
		cardID = player.Equipment[0]
	}
	if err := effects.LoseEquipment(target, cardID); err != nil {
		return err
	}
	return effects.GainEquipment(owner, cardID, "")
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
	return effects.CounterAttack(owner, target)
}

// handleSanaeMiracleFruit 实现早苗「奇迹『ミラクルフルーツ』」。
//
// 效果：攻击结果为失败或造成 0 伤害时重掷四面骰与六面骰，并按「两骰之差再减 1」回复自己的伤害。
// 引擎在攻击帧里询问（歧义 4：可选）。
func handleSanaeMiracleFruit(effects Effects, owner string, _ map[string]string) error {
	d4, d6 := effects.RollDice()
	effects.AddUse(AbilitySanaeMiracleFruit)

	if err := effects.RerollAttack(d4, d6); err != nil {
		return err
	}
	heal := rerollHeal(d4, d6)
	if heal <= 0 {
		return nil
	}
	return effects.Heal(owner, heal, model.CauseAbility, owner)
}

// rerollHeal 计算重掷后的回复量：|d6 − d4| − 1，最小 0。
func rerollHeal(d4, d6 int) int {
	diff := d4 - d6
	if diff < 0 {
		diff = -diff
	}
	if diff > 0 {
		return diff - 1
	}
	return 0
}
