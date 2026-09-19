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

	eienteiHealDice      = 6 // 永远亭的治疗：回复 1d6 的伤害值
	malpracticeDamage    = 7 // 永远亭的医疗事故：把伤害值调到 7
	servantFlierDamage   = 2 // サーヴァントフライ：造成 2 点伤害
	servantFlierHeal     = 1 // サーヴァントフライ：随后自己回复 1 点
	littleDevilDamage    = 1 // 出现失误的小恶魔：没有装备时受到 1 点伤害
	patchouliMagicDamage = 2 // 帕秋莉的大魔法：自己与目标各受到 2 点伤害
	cursedDollDamage     = 3 // 诅咒的毒人偶：命中者受到 3 点伤害
	cursedDollThreshold  = 4 // 诅咒的毒人偶：六面骰 1~4 命中对方，5~6 命中自己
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
		HandlerHakureiEienteiHeal:    handleEienteiHeal,
		HandlerHakureiEienteiBad:     handleEienteiMalpractice,
		HandlerMoriyaServantFlier:    handleServantFlier,
		HandlerMoriyaLittleDevil:     handleLittleDevil,
		HandlerMoriyaPatchouliMagic:  handlePatchouliMagic,
		HandlerMoriyaCursedDoll:      handleCursedDoll,
		HandlerMoriyaKaguyaTreasure:  handleKaguyaTreasure,
		HandlerKleinjiInstruction:    handleKleinInstruction,
		HandlerKleinjiEquipment:      handleKleinEquipment,
		HandlerKleinjiReveal:         handleKleinReveal,
		HandlerKleinjiNoEffect:       handleKleinNoEffect,
		HandlerKleinjiHourin:         handleHourinScripture,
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

// ---- 需要目标选择的卡（引擎挂起 choose_player / choose_equipment，回应后以 target 再次调用）----

// handleEienteiHeal 实现博丽神社卡「永远亭的治疗」：给一名其他玩家回复 1d6 的伤害值。
func handleEienteiHeal(effects Effects, card model.Card, owner, target string) error {
	if target == "" {
		candidates := otherAliveIDs(effects, owner)
		if len(candidates) == 0 {
			return nil
		}
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardPlayer(owner, card.ID, "选择一名其他玩家，回复其 1d6 的伤害值", candidates)
		}
	}
	return effects.Heal(target, effects.RollFace(eienteiHealDice), model.CauseCard, owner)
}

// handleEienteiMalpractice 实现博丽神社卡「永远亭的医疗事故」：将一名玩家的伤害值调至 7。
func handleEienteiMalpractice(effects Effects, card model.Card, owner, target string) error {
	if target == "" {
		candidates := aliveIDs(effects)
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardPlayer(owner, card.ID, "选择一名玩家，将其伤害值调至 7", candidates)
		}
	}
	return setDamageTo(effects, owner, target, malpracticeDamage)
}

// handleServantFlier 实现守矢神社卡「Servant flier」：对一名玩家造成 2 点伤害，随后自己回复 1 点。
//
// 注意事项：规则 §四・蕾米莉亚的公开限制写明「受到此卡伤害的蕾米莉亚可以向该玩家公开身份」，
// 因此这里仍然授予公开许可（这是规则条目，不是卡面文字）。
func handleServantFlier(effects Effects, card model.Card, owner, target string) error {
	if target == "" {
		candidates := otherAliveIDs(effects, owner)
		if len(candidates) == 0 {
			return nil
		}
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardPlayer(owner, card.ID, "选择一名玩家，造成 2 点伤害并回复自己 1 点", candidates)
		}
	}
	effects.GrantRevealPermission(target)
	if err := effects.Damage(target, servantFlierDamage, model.CauseCard, owner); err != nil {
		return err
	}
	return effects.Heal(owner, servantFlierHeal, model.CauseCard, owner)
}

// handleLittleDevil 实现守矢神社卡「出现失误的小恶魔」：把一件装备交给一名其他玩家；
// 若自己没有装备则受到 1 点伤害。
//
// 注意事项（简化，已在 cards.go 的 Partial 标注）：卡面未规定由谁挑选交出的装备，这里按
// 持有顺序交出第一件；选择权在「交给谁」。
func handleLittleDevil(effects Effects, card model.Card, owner, target string) error {
	mine := equipmentOf(effects, owner)
	if len(mine) == 0 {
		return effects.Damage(owner, littleDevilDamage, model.CauseCard, owner)
	}
	if target == "" {
		candidates := otherAliveIDs(effects, owner)
		if len(candidates) == 0 {
			return nil
		}
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardPlayer(owner, card.ID, "选择一名其他玩家，把一件装备交给他", candidates)
		}
	}
	handed := mine[0]
	if err := effects.LoseEquipment(owner, handed); err != nil {
		return err
	}
	if err := effects.GainEquipment(target, handed); err != nil {
		return err
	}
	effects.Emit(model.EventEquipmentGained, model.EventData{Player: target, CardID: handed, By: owner})
	return nil
}

// handlePatchouliMagic 实现守矢神社卡「帕秋莉的大魔法」：自己与指定的一名其他玩家同时受到 2 点伤害。
func handlePatchouliMagic(effects Effects, card model.Card, owner, target string) error {
	if target == "" {
		candidates := otherAliveIDs(effects, owner)
		if len(candidates) == 0 {
			return nil
		}
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardPlayer(owner, card.ID, "指定一名其他玩家，与你同时受到 2 点伤害", candidates)
		}
	}
	if err := effects.Damage(owner, patchouliMagicDamage, model.CauseCard, owner); err != nil {
		return err
	}
	return effects.Damage(target, patchouliMagicDamage, model.CauseCard, owner)
}

// handleCursedDoll 实现守矢神社卡「诅咒的毒人偶」：指定一名其他玩家并掷六面骰；
// 1~4 对方受到 3 点伤害，5~6 自己受到 3 点伤害。
func handleCursedDoll(effects Effects, card model.Card, owner, target string) error {
	if target == "" {
		candidates := otherAliveIDs(effects, owner)
		if len(candidates) == 0 {
			return nil
		}
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardPlayer(owner, card.ID, "指定一名其他玩家，随后掷六面骰决定伤害归属", candidates)
		}
	}
	face := effects.RollFace(6)
	victim := target
	if face > cursedDollThreshold {
		victim = owner
	}
	return effects.Damage(victim, cursedDollDamage, model.CauseCard, owner)
}

// handleKaguyaTreasure 实现守矢神社卡「辉夜的宝物收集」：获得场上（其他玩家装备区）的一件装备。
func handleKaguyaTreasure(effects Effects, card model.Card, owner, target string) error {
	candidates := equipmentOfOthers(effects, owner)
	if len(candidates) == 0 {
		return nil
	}
	if target == "" {
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardEquipment(owner, card.ID, "选择场上的一件装备据为己有", candidates)
		}
	}
	holder := holderOfEquipment(effects, target)
	if holder == "" {
		return nil
	}
	if err := effects.LoseEquipment(holder, target); err != nil {
		return err
	}
	return effects.GainEquipment(owner, target)
}

// ---- 卡牌效果用到的查询与工具 ----

// aliveIDs 返回存活玩家 id（按座位顺序）。
func aliveIDs(effects Effects) []string {
	ids := make([]string, 0, len(effects.Game().Players))
	for _, player := range effects.Game().Players {
		if player.Alive {
			ids = append(ids, player.ID)
		}
	}
	return ids
}

// otherAliveIDs 返回除 owner 以外的存活玩家 id。
func otherAliveIDs(effects Effects, owner string) []string {
	ids := make([]string, 0, len(effects.Game().Players))
	for _, id := range aliveIDs(effects) {
		if id != owner {
			ids = append(ids, id)
		}
	}
	return ids
}

// equipmentOf 返回玩家装备区里的装备 id（按持有顺序）。
func equipmentOf(effects Effects, playerID string) []string {
	player := effects.Player(playerID)
	if player == nil {
		return nil
	}
	return append([]string(nil), player.Equipment...)
}

// equipmentOfOthers 返回其他玩家装备区里的装备 id（按座位与持有顺序）。
func equipmentOfOthers(effects Effects, owner string) []string {
	ids := make([]string, 0, 4)
	for _, player := range effects.Game().Players {
		if player.ID == owner {
			continue
		}
		ids = append(ids, player.Equipment...)
	}
	return ids
}

// holderOfEquipment 返回持有某件装备的玩家 id；没有人持有时返回空串。
func holderOfEquipment(effects Effects, cardID string) string {
	for _, player := range effects.Game().Players {
		if player.HasEquipment(cardID) {
			return player.ID
		}
	}
	return ""
}

// setDamageTo 把玩家的伤害值调整到指定值（大于时回复、小于时造成伤害）。
func setDamageTo(effects Effects, by, playerID string, value int) error {
	player := effects.Player(playerID)
	if player == nil {
		return nil
	}
	switch {
	case player.Damage > value:
		return effects.Heal(playerID, player.Damage-value, model.CauseCard, by)
	case player.Damage < value:
		return effects.Damage(playerID, value-player.Damage, model.CauseCard, by)
	default:
		return nil
	}
}
