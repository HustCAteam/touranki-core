package content

import "touranki-core/internal/model"

// Cards 返回基础版卡牌表：三副卡组的实物卡面数据（资源卡/ 目录抽取）。
//
// 成员说明：
//   - Text：卡面原文（前端复刻卡面用）。
//   - Copies：该卡在卡组中的张数（卡面文件名标注；卡组张数不写死，DLC 追加时自然扩展）。
//   - Pending：卡面效果尚未实现的原因；非空的卡不参与发牌，避免「抽到但无效果」。
//
// 注意事项：命莲寺卡（kleinji）当前仍使用占位卡 kleinji_placeholder，真实卡面数据的
// 判定模型（多阵营 / HP 分段 / 装备转移）落地后替换。
func Cards() map[string]model.Card {
	cards := map[string]model.Card{
		// 博丽神社：外界的****
		"hakurei_pad": {
			ID: "hakurei_pad", Name: "外界的****", Deck: model.DeckHakurei, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 你造成的攻击伤害【-1】。你受到的攻击伤害【-1】。",
			Pending: "「受到的攻击伤害-1」需要减伤机制",
		},
		// 博丽神社：三月精的隐蔽处
		"hakurei_sangetsu_hideout": {
			ID: "hakurei_sangetsu_hideout", Name: "三月精的隐蔽处", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text:    "【使用后舍弃】 直到你的下次移动开始，你不受攻击造成的伤害。",
			Pending: "免疫「直到下次移动开始」：需要新的免疫机制",
		},
		// 博丽神社：琪露诺的刨冰
		"hakurei_shaved_ice": {
			Handler: HandlerHakureiShavedIce,
			ID:      "hakurei_shaved_ice", Name: "琪露诺的刨冰", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 若你是：自机阵营或BOSS阵营：【HP:10】及以下。野次马阵营：【HP:9】及以下。则你可以立刻公开身份并将你的伤害值置为【0】。",
		},
		// 博丽神社：博丽神社的赛钱箱
		"hakurei_offering_box": {
			ID: "hakurei_offering_box", Name: "博丽神社的赛钱箱", Deck: model.DeckHakurei, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 守矢神社卡造成的伤害对你无效",
			Pending: "「守矢神社卡伤害无效」需要按来源卡组免疫的机制",
		},
		// 博丽神社：咲夜的怀表
		"hakurei_pocket_watch": {
			Handler: HandlerHakureiPocketWatch,
			ID:      "hakurei_pocket_watch", Name: "咲夜的怀表", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 本回合结束后，你立即进行一个额外的回合。",
		},
		// 博丽神社：审判「Last Judgement」
		"hakurei_last_judgement": {
			Handler: HandlerHakureiLastJudgement,
			ID:      "hakurei_last_judgement", Name: "审判「Last Judgement」", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 除你以外，其他玩家受到【2】点伤害。",
		},
		// 博丽神社：异变解决
		"hakurei_incident_resolved": {
			ID: "hakurei_incident_resolved", Name: "异变解决", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text:    "【使用后舍弃】 【永远亭】的伤害效果对你无效。",
			Pending: "「永远亭伤害无效」需要按卡名免疫的机制",
		},
		// 博丽神社：永远亭的医疗事故
		"hakurei_eientei_malpractice": {
			Handler: HandlerHakureiEienteiBad,
			ID:      "hakurei_eientei_malpractice", Name: "永远亭的医疗事故", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 将一名玩家的伤害值调至【7】。",
		},
		// 博丽神社：永远亭的治疗
		"hakurei_eientei_heal": {
			Handler: HandlerHakureiEienteiHeal,
			ID:      "hakurei_eientei_heal", Name: "永远亭的治疗", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 给一名其他玩家回复1d6的伤害值。",
		},
		// 博丽神社：灵摆
		"hakurei_pendulum": {
			ID: "hakurei_pendulum", Name: "灵摆", Deck: model.DeckHakurei, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 移动时，你可以多投掷一次骰子，并在投掷的结果中选择一处进行移动。",
			Pending: "「移动时多投一次骰子并择一」需要移动步的额外投掷机制",
		},
		// 博丽神社：白楼剑
		"hakurei_hakurouken": {
			ID: "hakurei_hakurouken", Name: "白楼剑", Deck: model.DeckHakurei, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 当你击杀一名玩家后，你可以获得该玩家的全部装备。",
			Pending: "「击杀后获得其全部装备」需要击杀结算钩子",
		},
		// 博丽神社：神枪「冈格尼尔」
		"hakurei_gungnir": {
			ID: "hakurei_gungnir", Name: "神枪「冈格尼尔」", Deck: model.DeckHakurei, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 若你是自机阵营或【蕾米莉亚·斯卡雷特】：你可以不受【通常能力·限制】的影响而公开身份。公开身份后，你的攻击伤害【+2】。",
			Pending: "「公开后攻击伤害+2 且不受公开限制」需要条件加成与公开豁免",
		},
		// 博丽神社：蛙与蛇的发饰
		"hakurei_frog_snake_ornament": {
			ID: "hakurei_frog_snake_ornament", Name: "蛙与蛇的发饰", Deck: model.DeckHakurei, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 【永远亭】的伤害效果对你无效。",
			Pending: "「永远亭伤害无效」需要按卡名免疫的机制",
		},
		// 博丽神社：觉的第三只眼睛
		"hakurei_satori_third_eye": {
			Handler: HandlerHakureiSatoriEye,
			ID:      "hakurei_satori_third_eye", Name: "觉的第三只眼睛", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 若你是BOSS阵营（【封兽鵺】除外），则你必须立即公开你的身份。",
		},
		// 博丽神社：酒
		"hakurei_sake": {
			Handler: HandlerHakureiSake,
			ID:      "hakurei_sake", Name: "酒", Deck: model.DeckHakurei, Kind: model.CardOnce, Set: model.SetBase, Copies: 2,
			Text: "【使用后舍弃】 回复【2】点伤害值。",
		},
		// 守矢神社：Servant flier
		"moriya_servant_flier": {
			Handler: HandlerMoriyaServantFlier,
			ID:      "moriya_servant_flier", Name: "Servant flier", Deck: model.DeckMoriya, Kind: model.CardOnce, Set: model.SetBase, Copies: 3,
			Text: "【使用后舍弃】 你对一名玩家造成2点伤害，随后你回复1点体力。",
		},
		// 守矢神社：不死「火鸟　-凤翼天翔-」
		"moriya_phoenix": {
			Equip: &model.EquipEffect{ForceAttack: true},
			ID:    "moriya_phoenix", Name: "不死「火鸟　-凤翼天翔-」", Deck: model.DeckMoriya, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 你的攻击伤害改为1d4。若你有攻击目标，则你必须攻击。",
			Partial: "已实现「有目标必须攻击」；「攻击伤害改为1d4」待实现",
		},
		// 守矢神社：地底蔷薇
		"moriya_underground_rose": {
			Handler: HandlerMoriyaUndergroundRose,
			ID:      "moriya_underground_rose", Name: "地底蔷薇", Deck: model.DeckMoriya, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 你投掷一次两颗骰子，并令二者结果之和对应的场所中的所有玩家受到【3】点伤害。",
		},
		// 守矢神社：出现失误的小恶魔
		"moriya_little_devil": {
			Handler: HandlerMoriyaLittleDevil,
			ID:      "moriya_little_devil", Name: "出现失误的小恶魔", Deck: model.DeckMoriya, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text:    "【使用后舍弃】 你须将你的一件装备交给一名其他玩家。若你没有装备，则你受到【1】点伤害。",
			Partial: "卡面未规定由谁挑选交出的装备：当前按持有顺序交出第一件",
		},
		// 守矢神社：帕秋莉的大魔法
		"moriya_patchouli_magic": {
			Handler: HandlerMoriyaPatchouliMagic,
			ID:      "moriya_patchouli_magic", Name: "帕秋莉的大魔法", Deck: model.DeckMoriya, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 你令自己和一名你指定的其他玩家同时受到【2】点伤害。",
		},
		// 守矢神社：异变发生
		"moriya_incident_occurs": {
			Handler: HandlerMoriyaIncidentOccurs,
			ID:      "moriya_incident_occurs", Name: "异变发生", Deck: model.DeckMoriya, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 若你是BOSS阵营，你可以立刻公开身份并将伤害值调至【0】。",
		},
		// 守矢神社：扩展御柱
		"expanded_onbashira": {
			Equip: &model.EquipEffect{DamageBonus: 1},
			ID:    "expanded_onbashira", Name: "扩展御柱", Deck: model.DeckMoriya, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text: "【装备】 你的攻击伤害【+1】。",
		},
		// 守矢神社：歌仙和动物
		"moriya_poet_and_animal": {
			Equip: &model.EquipEffect{AttackAll: true},
			ID:    "moriya_poet_and_animal", Name: "歌仙和动物", Deck: model.DeckMoriya, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 你将你的攻击范围修改为：可以攻击到领域外的目标，不能攻击到领域内的目标。",
			Partial: "卡面是「范围反转（可打领域外、不能打领域内）」，当前近似为「攻击射程内全体」，待新射程规则实现后替换",
		},
		// 守矢神社：死神镰刀
		"moriya_reaper_scythe": {
			Equip: &model.EquipEffect{DamageBonus: 1},
			ID:    "moriya_reaper_scythe", Name: "死神镰刀", Deck: model.DeckMoriya, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text: "【装备】 你的攻击伤害【+1】。",
		},
		// 守矢神社：绯想之剑
		"moriya_hisou_sword": {
			Equip: &model.EquipEffect{DamageBonus: 1},
			ID:    "moriya_hisou_sword", Name: "绯想之剑", Deck: model.DeckMoriya, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text: "【装备】 你的攻击伤害【+1】。",
		},
		// 守矢神社：诅咒的毒人偶
		"moriya_cursed_doll": {
			Handler: HandlerMoriyaCursedDoll,
			ID:      "moriya_cursed_doll", Name: "诅咒的毒人偶", Deck: model.DeckMoriya, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "【使用后舍弃】 你须指定一名其他玩家并投掷一次六面骰，按结果发动以下效果：1~4：对方受到【3】点伤害。5~6：自己受到【3】点伤害。",
		},
		// 守矢神社：辉夜的宝物收集
		"moriya_kaguya_treasure": {
			Handler: HandlerMoriyaKaguyaTreasure,
			ID:      "moriya_kaguya_treasure", Name: "辉夜的宝物收集", Deck: model.DeckMoriya, Kind: model.CardOnce, Set: model.SetBase, Copies: 2,
			Text: "【使用后舍弃】 你可以获得场上的一件装备。",
		},
		// 守矢神社：恋符「Master Spark」
		"moriya_master_spark": {
			ID: "moriya_master_spark", Name: "恋符「Master Spark」", Deck: model.DeckMoriya, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 你可以攻击到你攻击领域内的全部目标，自己也会受到伤害。",
			Pending: "「攻击范围内全体且自身也受伤」需要新的攻击结算",
		},
		// 命莲寺：你是自机阵营或BOSS阵营吗？
		"kleinji_a1": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampJiki, model.CampBoss}, Damage: 1},
			ID:      "kleinji_a1", Name: "你是自机阵营或BOSS阵营吗？", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 2,
			Text: "若是的话，受到【1】点伤害哦",
		},
		// 命莲寺：你是自机阵营或野次马阵营吗？
		"kleinji_a2": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampJiki, model.CampYajiuma}, Damage: 1},
			ID:      "kleinji_a2", Name: "你是自机阵营或野次马阵营吗？", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 2,
			Text: "若是的话，受到【1】点伤害哦",
		},
		// 命莲寺：你是BOSS阵营或野次马阵营吗？
		"kleinji_a3": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampBoss, model.CampYajiuma}, Damage: 1},
			ID:      "kleinji_a3", Name: "你是BOSS阵营或野次马阵营吗？", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 2,
			Text: "若是的话，受到【1】点伤害哦",
		},
		// 命莲寺：你的现有HP在13及以上吗?
		"kleinji_b1": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Branches: []model.KleinBranch{{MaxHP: 12, Damage: 0}, {Damage: 1}}},
			ID:      "kleinji_b1", Name: "你的现有HP在13及以上吗?", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "若是的话，受到【1】点伤害哦",
		},
		// 命莲寺：你的现有HP在10及以下吗?
		"kleinji_b2": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Branches: []model.KleinBranch{{MaxHP: 10, Heal: 1}, {Damage: 1}}},
			ID:      "kleinji_b2", Name: "你的现有HP在10及以下吗?", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "如果是的话，回复【1】点体力哦~ ·····不是吗？ 那就受到【1】 点伤害喵~",
		},
		// 命莲寺：你是自机阵营吗?
		"kleinji_c1": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampJiki}, Branches: []model.KleinBranch{{MaxHP: 11, Damage: 1}, {Damage: 2}}},
			ID:      "kleinji_c1", Name: "你是自机阵营吗?", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "若是的话，给我受到【1】点伤害！ 如果你的当前HP在12以上 那就再受到【1】点伤害！",
		},
		// 命莲寺：你是BOSS阵营吗?
		"kleinji_c2": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampBoss}, Branches: []model.KleinBranch{{MaxHP: 11, Damage: 1}, {Damage: 2}}},
			ID:      "kleinji_c2", Name: "你是BOSS阵营吗?", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "若是的话，给我受到【1】点伤害！ 如果你的当前HP在12以上 那就再受到【1】点伤害！",
		},
		// 命莲寺：你是野次马阵营吗?
		"kleinji_c3": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampYajiuma}, Branches: []model.KleinBranch{{MaxHP: 11, Damage: 1}, {Damage: 2}}},
			ID:      "kleinji_c3", Name: "你是野次马阵营吗?", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "若是的话，给我受到【1】点伤害！ 如果你的当前HP在12以上 那就再受到【1】点伤害！",
		},
		// 命莲寺：你是野次马阵营的话请遵循以下指示：
		"kleinji_d1": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampYajiuma}, Branches: []model.KleinBranch{{MaxHP: 10, Heal: 2}, {Heal: 1}}, ZeroDamageDamage: 1},
			ID:      "kleinji_d1", Name: "你是野次马阵营的话请遵循以下指示：", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "当前HP在10以下：回复 8 点伤害值 当前HP在11以上：回复 点伤害值。 若你当前的伤害值为0，则不进行回复改为受到【1】点 伤害。",
		},
		// 命莲寺：你是自机阵营或野次马阵营的话请遵循以下指示：
		"kleinji_d2": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampJiki, model.CampYajiuma}, Branches: []model.KleinBranch{{MaxHP: 11, Heal: 2}, {Heal: 1}}, ZeroDamageDamage: 1},
			ID:      "kleinji_d2", Name: "你是自机阵营或野次马阵营的话请遵循以下指示：", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "当前HP在11以下：回复 8 点伤害值。 当前HP在12以上：回复 点伤害值。 若你当前的伤害值为0，则不进行回复改为受到【1】点 伤害。",
		},
		// 命莲寺：你是BOSS阵营或野次马阵营的话请遵循以下指示：
		"kleinji_d3": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampBoss, model.CampYajiuma}, Branches: []model.KleinBranch{{MaxHP: 11, Heal: 2}, {Heal: 1}}, ZeroDamageDamage: 1},
			ID:      "kleinji_d3", Name: "你是BOSS阵营或野次马阵营的话请遵循以下指示：", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "当前HP在11以下：回复 8 点伤害值。 当前HP在12以上：回复 点伤害值。 若你当前的伤害值为0，则不进行回复改为受到【1】点 伤害。",
		},
		// 命莲寺：你是BOSS阵营或自机阵营的话请遵循以下指示
		"kleinji_d4": {
			Handler: HandlerKleinjiInstruction,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampBoss, model.CampJiki}, Branches: []model.KleinBranch{{MaxHP: 11, Heal: 2}, {Heal: 1}}, ZeroDamageDamage: 1},
			ID:      "kleinji_d4", Name: "你是BOSS阵营或自机阵营的话请遵循以下指示", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "当前HP在11以下：回复 8 点伤害值。 当前HP在12以上：回复 点伤害值。 若你当前的伤害值为0，则不进行回复改为受到【1】点 伤害。",
		},
		// 命莲寺：你是自机阵营吗?
		"kleinji_e1": {
			Handler: HandlerKleinjiEquipment,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampJiki}, GiveEquipment: 1, TakeEquipment: 1},
			ID:      "kleinji_e1", Name: "你是自机阵营吗?", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "若是的话，你要交给我一件装备， （若没有装备则受到【1】点伤害） …·什么？不是吗？ 那就拿走我的一件装备吧。",
		},
		// 命莲寺：你是BOSS阵营吗?
		"kleinji_e2": {
			Handler: HandlerKleinjiEquipment,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampBoss}, GiveEquipment: 1, TakeEquipment: 1},
			ID:      "kleinji_e2", Name: "你是BOSS阵营吗?", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "若是的话，你要交给我一件装备， （若没有装备则受到【1】点伤害） …·什么？不是吗？ 那就拿走我的一件装备吧。",
		},
		// 命莲寺：你是野次马阵营吗?
		"kleinji_e3": {
			Handler: HandlerKleinjiEquipment,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampYajiuma}, GiveEquipment: 1, TakeEquipment: 1},
			ID:      "kleinji_e3", Name: "你是野次马阵营吗?", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "若是的话，你要交给我一件装备， （若没有装备则受到【1】点伤害） …·什么？不是吗？ 那就拿走我的一件装备吧。",
		},
		// 命莲寺：这张卡适用于所有角色
		"kleinji_namusam": {
			Handler: HandlerKleinjiReveal,
			Klein:   &model.KleinEffect{RevealToGiver: true},
			ID:      "kleinji_namusam", Name: "这张卡适用于所有角色", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text: "包括封兽在内的一切正体不明之物！ 向我展示你的真身吧！南无三 （你必须将你的角色卡交给递给你此卡的人物）",
		},
		// 命莲寺：法力经典
		"kleinji_hourin_scripture": {
			Handler: HandlerKleinjiNoEffect,
			Equip:   &model.EquipEffect{TurnStart: HandlerKleinjiHourin},
			Klein:   &model.KleinEffect{},
			ID:      "kleinji_hourin_scripture", Name: "法力经典", Deck: model.DeckKleinji, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text: "1 【装备 这张牌发给其他玩家时没有效果，当你获得这张牌的时 候，你可以将其置于你的装备区内。 若这张牌在你的装备区内，在你的回合开始时，你从牌 山中获得一张命莲寺卡，且必须立即使用。",
		},
		// 迁移期夹具卡：Core README 5.4 的协议示例卡（命莲寺文本示例）。
		//
		// 注意事项：真实命莲寺卡面见 kleinji_a1 … kleinji_e3（模型扩展后接入）；本卡只服务
		// 文档示例与既有测试夹具，不参与发牌。
		"kleinji-07": {
			ID: "kleinji-07", Name: "命莲寺卡（文档示例）", Deck: model.DeckKleinji, Kind: model.CardOnce, Set: model.SetBase, Copies: 1,
			Text:    "你其实是『ボス』吧。受到 1 点伤害。",
			Handler: HandlerKleinjiDamageOne,
			Klein:   &model.KleinEffect{Camps: []model.Camp{model.CampBoss}, Damage: 1},
			Pending: "迁移期夹具卡（协议示例用）",
		},

		// 迁移期夹具卡：仅测试夹具直接挂到玩家装备区使用，不参与发牌。
		//
		// 注意事项：咲夜的怀表在卡面上是【使用后舍弃】的一次性卡（见 hakurei_pocket_watch），
		// 此处保留规则书 Q5 的「可选装备」形态供既有测试夹具使用，待夹具迁移完成后删除。
		"moriya_pocket_watch": {
			ID: "moriya_pocket_watch", Name: "怀表（夹具）", Deck: model.DeckMoriya, Kind: model.CardEquipment, Set: model.SetBase, Copies: 1,
			Text:    "【装备】 移动时可由持有人自行决定是否发动（Q5）。",
			Equip:   &model.EquipEffect{Optional: true},
			Pending: "迁移期夹具卡（真实卡面效果见 hakurei_pocket_watch）",
		},
	}
	for id, card := range PlaceholderCards() {
		cards[id] = card
	}
	return cards
}
