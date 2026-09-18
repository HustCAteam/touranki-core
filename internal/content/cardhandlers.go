package content

import "touranki-core/internal/model"

// 一次性卡的效果实现（规则 §二・卡面）。
//
// 数据来源：资源卡/ 目录下的实物卡面（红卡 = 博丽神社、绿卡 = 守矢神社、白卡 = 命莲寺）。
// 尚未实现效果的卡在 cards.go 里用 Pending 标出，并由 DeckCards 排除出发牌。

// 卡面数值常量（逐条对应卡面文本）。
const (
	sakeHeal            = 2  // 酒：回复【2】点伤害值
	lastJudgementDamage = 2  // 审判：其他玩家受到【2】点伤害
	undergroundRoseDmg  = 3  // 地底蔷薇：对应场所的所有玩家受到【3】点伤害
	shavedIceLimitMain  = 10 // 刨冰：自机 / BOSS 阵营在【HP:10】及以下
	shavedIceLimitYajiu = 9  // 刨冰：野次马阵营在【HP:9】及以下
)

// Handlers 返回一次性卡的效果注册表：handler id → 处理函数。
//
// 注意事项：只登记已实现卡面效果的卡；未登记的卡不会进入发牌（见 Card.Dealable）。
func Handlers() map[string]CardHandler {
	return map[string]CardHandler{
		HandlerHakureiSake:           handleSake,
		HandlerHakureiLastJudgement:  handleLastJudgement,
		HandlerHakureiPocketWatch:    handlePocketWatch,
		HandlerHakureiShavedIce:      handleShavedIce,
		HandlerHakureiSatoriEye:      handleSatoriThirdEye,
		HandlerMoriyaUndergroundRose: handleUndergroundRose,
		HandlerMoriyaIncidentOccurs:  handleIncidentOccurs,
		HandlerKleinjiDamageOne:      handleKleinjiDamageOne,
	}
}

// handleSake 实现博丽神社卡「酒」：回复 2 点伤害值。
//
// 注意事项：卡面未要求指定目标（对抽到者自己生效）。
func handleSake(effects Effects, _ model.Card, owner, _ string) error {
	return effects.Heal(owner, sakeHeal, model.CauseCard, owner)
}

// handleLastJudgement 实现博丽神社卡「审判「Last Judgement」」：除自己以外的玩家各受到 2 点伤害。
func handleLastJudgement(effects Effects, _ model.Card, owner, _ string) error {
	for _, player := range effects.Game().Players {
		if !player.Alive || player.ID == owner {
			continue
		}
		if err := effects.Damage(player.ID, lastJudgementDamage, model.CauseCard, owner); err != nil {
			return err
		}
	}
	return nil
}

// handlePocketWatch 实现博丽神社卡「咲夜的怀表」：本回合结束后立即追加一个回合。
func handlePocketWatch(effects Effects, _ model.Card, owner, _ string) error {
	effects.AddExtraTurns(1)
	return nil
}

// handleShavedIce 实现博丽神社卡「琪露诺的刨冰」：满足 HP 门槛时公开身份并把伤害值置为 0。
//
// 注意事项：卡面写的是「你可以立刻公开身份」，此处按抽到即使用处理；若将来需要“可选”，
// 由引擎以 yes_no 询问后再调用本 handler。
func handleShavedIce(effects Effects, _ model.Card, owner, _ string) error {
	player := effects.Player(owner)
	if player == nil {
		return nil
	}
	role, ok := Roles()[player.Role]
	if !ok {
		return nil
	}
	limit := shavedIceLimitMain
	if role.Camp == model.CampYajiuma {
		limit = shavedIceLimitYajiu
	}
	if role.HP-player.Damage > limit {
		return nil
	}
	if err := effects.Reveal(owner); err != nil {
		return err
	}
	return resetDamage(effects, owner)
}

// handleSatoriThirdEye 实现博丽神社卡「觉的第三只眼睛」：BOSS 阵营（封兽鵺除外）必须立即公开身份。
func handleSatoriThirdEye(effects Effects, _ model.Card, owner, _ string) error {
	player := effects.Player(owner)
	if player == nil || player.Role == model.RoleNue {
		return nil
	}
	if role, ok := Roles()[player.Role]; !ok || role.Camp != model.CampBoss {
		return nil
	}
	return effects.Reveal(owner)
}

// handleUndergroundRose 实现守矢神社卡「地底蔷薇」：投两颗骰子，令结果之和对应场所的全体玩家受到 3 点伤害。
//
// 注意事项：合计为 7 时没有对应场所（7 由玩家自由选择，不在骰目表内），此时本卡不造成伤害。
func handleUndergroundRose(effects Effects, _ model.Card, owner, _ string) error {
	d4, d6 := effects.RollDice()
	slot, ok := effects.Game().Board.DiceMap[d4+d6]
	if !ok {
		return nil
	}
	for _, player := range effects.Game().Players {
		if !player.Alive || player.Slot != slot {
			continue
		}
		if err := effects.Damage(player.ID, undergroundRoseDmg, model.CauseCard, owner); err != nil {
			return err
		}
	}
	return nil
}

// handleIncidentOccurs 实现守矢神社卡「异变发生」：BOSS 阵营可以立刻公开身份并将伤害值置为 0。
func handleIncidentOccurs(effects Effects, _ model.Card, owner, _ string) error {
	player := effects.Player(owner)
	if player == nil {
		return nil
	}
	if role, ok := Roles()[player.Role]; !ok || role.Camp != model.CampBoss {
		return nil
	}
	if err := effects.Reveal(owner); err != nil {
		return err
	}
	return resetDamage(effects, owner)
}

// resetDamage 把玩家的伤害值置为 0（通过回复其当前伤害值实现）。
func resetDamage(effects Effects, playerID string) error {
	player := effects.Player(playerID)
	if player == nil || player.Damage == 0 {
		return nil
	}
	return effects.Heal(playerID, player.Damage, model.CauseCard, playerID)
}

// handleKleinjiDamageOne 实现 Core README 5.4 的命莲寺文本示例卡：判定一致时受到 1 点伤害。
//
// 注意事项：本卡是文档示例与测试夹具，不参与发牌；真实命莲寺卡的判定见 KleinEffect。
func handleKleinjiDamageOne(effects Effects, card model.Card, owner, target string) error {
	if card.Klein == nil || card.Klein.Damage == 0 {
		return nil
	}
	if target == "" {
		target = owner
	}
	return effects.Damage(target, card.Klein.Damage, model.CauseCard, owner)
}
