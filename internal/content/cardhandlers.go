package content

import "touranki-core/internal/model"

// 一次性卡的效果实现（规则 §二・卡面）。
//
// 数据来源：../touranki-web/assets/sources/资源卡/ 目录下的实物卡面（红卡 = 博丽神社、绿卡 = 守矢神社、白卡 = 命莲寺）。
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
		HandlerHakureiSake:             handleSake,
		HandlerHakureiLastJudgement:    handleLastJudgement,
		HandlerHakureiPocketWatch:      handlePocketWatch,
		HandlerHakureiShavedIce:        handleShavedIce,
		HandlerHakureiSangetsu:         handleSangetsuHideout,
		HandlerHakureiIncidentResolved: handleIncidentResolved,
		HandlerHakureiSatoriEye:        handleSatoriThirdEye,
		HandlerMoriyaUndergroundRose:   handleUndergroundRose,
		HandlerMoriyaIncidentOccurs:    handleIncidentOccurs,
		HandlerKleinjiDamageOne:        handleKleinjiDamageOne,
		HandlerHakureiEienteiHeal:      handleEienteiHeal,
		HandlerHakureiEienteiBad:       handleEienteiMalpractice,
		HandlerMoriyaServantFlier:      handleServantFlier,
		HandlerMoriyaLittleDevil:       handleLittleDevil,
		HandlerMoriyaPatchouliMagic:    handlePatchouliMagic,
		HandlerMoriyaCursedDoll:        handleCursedDoll,
		HandlerMoriyaKaguyaTreasure:    handleKaguyaTreasure,
		HandlerKleinjiInstruction:      handleKleinInstruction,
		HandlerKleinjiEquipment:        handleKleinEquipment,
		HandlerKleinjiReveal:           handleKleinReveal,
		HandlerKleinjiNoEffect:         handleKleinNoEffect,
		HandlerKleinjiHourin:           handleHourinScripture,
	}
}

// handleSake 实现博丽神社卡「酒」：回复 2 点伤害值。
//
// 注意事项：卡面未要求指定目标（对抽到者自己生效）。
func handleSake(effects Effects, _ model.Card, owner string, _ map[string]string) error {
	return effects.Heal(owner, sakeHeal, model.CauseCard, owner)
}

// handleLastJudgement 实现博丽神社卡「审判「Last Judgement」」：除自己以外的玩家各受到 2 点伤害。
func handleLastJudgement(effects Effects, _ model.Card, owner string, _ map[string]string) error {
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
func handlePocketWatch(effects Effects, _ model.Card, owner string, _ map[string]string) error {
	if !effects.ImmuneToCurrentCard(owner) {
		effects.AddExtraTurns(1)
	}
	return nil
}

// handleSangetsuHideout 使使用者免疫攻击伤害，直到其下一次移动开始。
func handleSangetsuHideout(effects Effects, _ model.Card, owner string, _ map[string]string) error {
	effects.GrantAttackImmunity(owner)
	return nil
}

// handleShavedIce 实现「琪露诺的刨冰」的阵营 HP 门槛与可选公开归零。
func handleShavedIce(effects Effects, card model.Card, owner string, params map[string]string) error {
	player := effects.Player(owner)
	if player == nil {
		return nil
	}
	if effects.ImmuneToCurrentCard(owner) {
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
	return offerRevealAndReset(effects, card, player, params)
}

// handleSatoriThirdEye 实现博丽神社卡「觉的第三只眼睛」：BOSS 阵营（封兽鵺除外）必须立即公开身份。
func handleSatoriThirdEye(effects Effects, _ model.Card, owner string, _ map[string]string) error {
	player := effects.Player(owner)
	if player == nil || player.Role == model.RoleNue || player.Revealed {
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
func handleUndergroundRose(effects Effects, card model.Card, owner string, params map[string]string) error {
	if params["roll"] != "true" {
		return effects.AskCardRollDice(owner, card.ID, "地底蔷薇：请投掷两颗骰子")
	}
	d4, d6 := effects.RollDice()
	effects.Emit(model.EventDiceRolled, model.EventData{
		Player: owner, Cause: model.CauseCard, CardID: card.ID,
		D4: d4, D6: d6, Sum: d4 + d6,
	})
	slot, ok := effects.Game().Board.DiceMap[d4+d6]
	if !ok {
		return nil
	}
	for _, player := range effects.Game().Players {
		if !player.Alive || player.Slot != slot {
			continue
		}
		if err := effects.DamageWithDice(player.ID, undergroundRoseDmg, model.CauseCard, owner, d4, d6); err != nil {
			return err
		}
	}
	return nil
}

// handleIncidentResolved / handleIncidentOccurs 实现对应阵营可选公开并归零。
func handleIncidentResolved(effects Effects, card model.Card, owner string, params map[string]string) error {
	return revealCampAndReset(effects, card, owner, model.CampJiki, params)
}

func handleIncidentOccurs(effects Effects, card model.Card, owner string, params map[string]string) error {
	return revealCampAndReset(effects, card, owner, model.CampBoss, params)
}

func revealCampAndReset(effects Effects, card model.Card, owner string, camp model.Camp, params map[string]string) error {
	player := effects.Player(owner)
	if player == nil {
		return nil
	}
	if effects.ImmuneToCurrentCard(owner) {
		return nil
	}
	if role, ok := Roles()[player.Role]; !ok || role.Camp != camp {
		return nil
	}
	return offerRevealAndReset(effects, card, player, params)
}

// 「可以公开」不是无视公开限制。已经公开的角色仍可选择归零。
func offerRevealAndReset(effects Effects, card model.Card, player *model.Player, params map[string]string) error {
	if !player.Revealed && !effects.CanReveal(player.ID) {
		return nil
	}
	if params["confirm"] != "true" {
		return effects.AskCardYesNo(player.ID, card.ID, "是否公开身份并将伤害值置为 0？")
	}
	if !player.Revealed {
		if err := effects.Reveal(player.ID); err != nil {
			return err
		}
	}
	return resetDamage(effects, player.ID)
}

// resetDamage 把玩家的伤害值置为 0。
func resetDamage(effects Effects, playerID string) error {
	return effects.ResetDamage(playerID, model.CauseCard, playerID)
}

// handleKleinjiDamageOne 实现早期协议的命莲寺文本示例卡：判定一致时受到 1 点伤害（历史说明见 docs/PROGRESS.md）。
//
// 注意事项：本卡是文档示例与测试夹具，不参与发牌；真实命莲寺卡的判定见 KleinEffect。
func handleKleinjiDamageOne(effects Effects, card model.Card, owner string, params map[string]string) error {
	if card.Klein == nil || card.Klein.Damage == 0 {
		return nil
	}
	target := params["target"]
	if target == "" {
		target = owner
	}
	return effects.Damage(target, card.Klein.Damage, model.CauseCard, owner)
}

// ---- 需要目标选择的卡（引擎挂起 choose_player / choose_equipment，回应后以 target 再次调用）----

// handleEienteiHeal 实现博丽神社卡「永远亭的治疗」：给一名其他玩家回复 1d6 的伤害值。
func handleEienteiHeal(effects Effects, card model.Card, owner string, params map[string]string) error {
	target := params["target"]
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
func handleEienteiMalpractice(effects Effects, card model.Card, owner string, params map[string]string) error {
	target := params["target"]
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

// handleServantFlier 实现守矢神社卡「Servant flier」。
// 蕾米莉亚实际受到伤害后，可在当前回合立即选择公开身份。
func handleServantFlier(effects Effects, card model.Card, owner string, params map[string]string) error {
	target := params["target"]
	if params["resolved"] == "true" {
		if params["confirm"] == "true" {
			return effects.Reveal(target)
		}
		return nil
	}
	if target == "" {
		candidates := aliveIDs(effects)
		if len(candidates) == 1 {
			target = candidates[0]
			params["target"] = target
		} else {
			return effects.AskCardPlayer(owner, card.ID, "选择一名玩家，造成 2 点伤害并回复自己 1 点", candidates)
		}
	}
	targetPlayer := effects.Player(target)
	before := 0
	if targetPlayer != nil {
		before = targetPlayer.Damage
	}
	if err := effects.Damage(target, servantFlierDamage, model.CauseCard, owner); err != nil {
		return err
	}
	if err := effects.Heal(owner, servantFlierHeal, model.CauseCard, owner); err != nil {
		return err
	}
	if targetPlayer != nil && targetPlayer.Role == model.RoleRemilia && !targetPlayer.Revealed && targetPlayer.Damage > before {
		effects.GrantRevealPermission(target)
		params["resolved"] = "true"
		return effects.AskCardYesNo(target, card.ID, "是否立即公开蕾米莉亚的身份？")
	}
	return nil
}

// handleLittleDevil 由持卡者依次选择要交出的装备和接收者；没有装备时自伤 1。
func handleLittleDevil(effects Effects, card model.Card, owner string, params map[string]string) error {
	mine := equipmentOf(effects, owner)
	if len(mine) == 0 {
		return effects.Damage(owner, littleDevilDamage, model.CauseCard, owner)
	}
	cardID := params["card"]
	if cardID == "" {
		if len(mine) == 1 {
			cardID = mine[0]
		} else {
			return effects.AskCardEquipment(owner, card.ID, "选择要交出的一件装备", mine)
		}
	}
	target := params["target"]
	if target == "" {
		candidates := otherAliveIDs(effects, owner)
		if len(candidates) == 0 {
			return nil
		}
		if len(candidates) == 1 {
			target = candidates[0]
		} else {
			return effects.AskCardPlayer(owner, card.ID, "选择一名其他玩家接收装备", candidates)
		}
	}
	if err := effects.LoseEquipment(owner, cardID); err != nil {
		return err
	}
	return effects.GainEquipment(target, cardID, owner)
}

// handlePatchouliMagic 实现守矢神社卡「帕秋莉的大魔法」：自己与指定的一名其他玩家同时受到 2 点伤害。
func handlePatchouliMagic(effects Effects, card model.Card, owner string, params map[string]string) error {
	target := params["target"]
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
func handleCursedDoll(effects Effects, card model.Card, owner string, params map[string]string) error {
	target := params["target"]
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
	return effects.DamageWithDice(victim, cursedDollDamage, model.CauseCard, owner, 0, face)
}

// handleKaguyaTreasure 让使用者决定是否取得场上任意一件装备。
func handleKaguyaTreasure(effects Effects, card model.Card, owner string, params map[string]string) error {
	candidates := equipmentOfOthers(effects, owner)
	if len(candidates) == 0 {
		return nil
	}
	if params["confirm"] != "true" {
		return effects.AskCardYesNo(owner, card.ID, "是否获得场上的一件装备？")
	}
	cardID := params["card"]
	if cardID == "" {
		if len(candidates) == 1 {
			cardID = candidates[0]
		} else {
			return effects.AskCardEquipment(owner, card.ID, "选择场上的一件装备据为己有", candidates)
		}
	}
	holder := holderOfEquipment(effects, cardID)
	if holder == "" {
		return nil
	}
	if err := effects.LoseEquipment(holder, cardID); err != nil {
		return err
	}
	return effects.GainEquipment(owner, cardID, "")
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

// setDamageTo 把玩家的伤害值调整到指定值。
func setDamageTo(effects Effects, by, playerID string, value int) error {
	return effects.SetDamage(playerID, value, model.CauseCard, by)
}
