// Package content 提供对局所需的内容数据（角色、卡牌、场所）与效果注册机制。
//
// 本包只放数据与注册骨架；能力与卡牌效果的行为实现在 abilities.go（Phase 7），
// 且任何 handler 都不得直接修改 model.Game，只能调用引擎效果 API（G-2 / G-3 / D-5）。
package content

import (
	"sort"

	"touranki-core/internal/model"
)

// 16 名角色的能力 id，格式为 <角色>_<能力>（规则 §四）。
const (
	// 野次马。
	AbilityCirnoDiamondBlizzard  = "cirno_diamond_blizzard"          // 灵符「ダイアモンドブリザード」：公开后只要有可能就必须攻击
	AbilityCirnoFreezeAtmosphere = "cirno_freeze_atmosphere"         // 冻符：伤害 9 以上时可公开并归零
	AbilityKaguyaKinkakuji       = "kaguya_kinkakuji"                // 新难题：有人死亡时可取一件装备，自己击杀可全取
	AbilityKomachiHiganRetour    = "komachi_higan_retour"            // 死神「彼岸归航」：攻击后自伤 2 再攻同一目标
	AbilityEirinLifeGame         = "eirin_life_game"                 // 苏活「生命游戏」：把一名角色的伤害变为 7
	AbilityEirinRisingGame       = "eirin_rising_game"               // 苏生「Rising Game」：免疫并可复制博丽卡 / 永远亭效果
	AbilityEirinChuutenNoTenchi  = model.AbilityEirinChuutenNoTenchi // 天丸「壶中天地」：胜利条件改为左手边玩家获胜
	AbilityKanakoKamiNoKayu      = model.AbilityKanakoKamiNoKayu     // 筒粥「神之粥」：扩展守矢神社终局范围
	AbilityParseeJealousy        = "parsee_jealousy"                 // 花开爷爷：回合开始回复 1 点

	// 自机。
	AbilityReimuDreamSeal      = "reimu_dream_seal"       // 灵符「梦想封印」：攻击时调整一颗骰子
	AbilityReimuDreamSealFlash = "reimu_dream_seal_flash" // 神灵「梦想封印 瞬」：移动时改为移动到相邻场所
	AbilityMarisaMasterSpark   = "marisa_master_spark"    // 恋符「Master Spark」：累计骰目伤害直到超过 6
	AbilitySakuyaEternalMeek   = "sakuya_eternal_meek"    // 奇术「Eternal Meek」：1d4 伤害或获得场上一件装备
	AbilityYoumuSatelliteSlash = "youmu_satellite_slash"  // 待宵反射卫星斩：受击后无装备反击
	AbilitySanaeMiracleFruit   = "sanae_miracle_fruit"    // 奇迹「Miracle Fruit」：以等量回复替代攻击

	// BOSS。
	AbilityRemiliaVampireFantasy = "remilia_vampire_fantasy" // 神术「吸血鬼幻想」：每伤及一名其他角色回复 2
	AbilityYuyukoBloom           = "yuyuko_bloom"            // 樱符「完全墨染的樱花」：按死亡人数追加回合
	AbilityYukariShinobi         = "yukari_shinobi"          // 罔两「八云紫的神隐」：攻击无视领域
	AbilityUtsuhoMegaFlare       = "utsuho_mega_flare"       // 爆符「千兆耀斑」：指定场所全员受 1
	AbilityUtsuhoNuclearRampage  = "utsuho_nuclear_rampage"  // 核热「核反应失控」：骰目场所全员受 3
	AbilityNueUnknownSeed        = "nue_unknown_seed"        // 通常能力：可不遵循命莲寺卡
	AbilityNueRyuujiBow          = "nue_ryuuji_bow"          // 恨弓：其他玩家受 1，首次可改为回复
)

// 一次性卡牌与复杂装备的效果 handler id。
const (
	HandlerHakureiSake             = "hakurei_sake"              // 酒：回复 2 点伤害值
	HandlerHakureiLastJudgement    = "hakurei_last_judgement"    // 审判：除自己以外的玩家受到 2 点伤害
	HandlerHakureiPocketWatch      = "hakurei_pocket_watch"      // 咲夜的怀表：本回合结束后立即追加一个回合
	HandlerHakureiShavedIce        = "hakurei_shaved_ice"        // 琪露诺的刨冰：公开身份并把伤害值置 0
	HandlerHakureiSangetsu         = "hakurei_sangetsu_hideout"  // 三月精的隐蔽处：免疫攻击伤害至下次移动
	HandlerHakureiIncidentResolved = "hakurei_incident_resolved" // 异变解决：自机公开身份并把伤害值置 0
	HandlerHakureiSatoriEye        = "hakurei_satori_third_eye"  // 觉的第三只眼睛：BOSS（封兽鵺除外）必须立即公开
	HandlerMoriyaUndergroundRose   = "moriya_underground_rose"   // 地底蔷薇：骰目对应场所的全体玩家受到 3 点伤害
	HandlerMoriyaIncidentOccurs    = "moriya_incident_occurs"    // 异变发生：BOSS 公开身份并把伤害值置 0
	HandlerKleinjiDamageOne        = "kleinji_damage_one"        // 迁移期夹具卡：命莲寺文本示例（历史说明见 docs/PROGRESS.md）
	HandlerKleinjiInstruction      = "kleinji_instruction"       // 命莲寺卡：按卡面判定给出伤害 / 回复（A/B/C/D 系列）
	HandlerKleinjiEquipment        = "kleinji_equipment"         // 命莲寺卡：装备转移（E 系列）
	HandlerKleinjiReveal           = "kleinji_reveal"            // 命莲寺卡：把角色卡交给递卡者（南无三）
	HandlerKleinjiNoEffect         = "kleinji_no_effect"         // 命莲寺卡：交给他人时无效果（法力经典）
	HandlerKleinjiHourin           = "kleinji_hourin"            // 法力经典：回合开始抽一张命莲寺卡并使用
	HandlerHakureiEienteiHeal      = "hakurei_eientei_heal"      // 永远亭的治疗：给一名其他玩家回复 1d6
	HandlerHakureiEienteiBad       = "hakurei_eientei_bad"       // 永远亭的医疗事故：把一名玩家的伤害值调至 7
	HandlerMoriyaServantFlier      = "moriya_servant_flier"      // Servant flier：对一名玩家 2 点伤害并回复自己 1 点
	HandlerMoriyaLittleDevil       = "moriya_little_devil"       // 出现失误的小恶魔：交出一件装备或自己受 1 点
	HandlerMoriyaPatchouliMagic    = "moriya_patchouli_magic"    // 帕秋莉的大魔法：自己与目标各受 2 点
	HandlerMoriyaCursedDoll        = "moriya_cursed_doll"        // 诅咒的毒人偶：六面骰决定谁受 3 点
	HandlerMoriyaKaguyaTreasure    = "moriya_kaguya_treasure"    // 辉夜的宝物收集：获得场上的一件装备
)

// Roles 返回 16 名角色的数据表，按规则 §四 逐项抄录。
//
// 注意事项：本函数只返回数据；胜利条件与公开限制的求值实现在 rules/win.go，
// 行为实现在 abilities.go（G-2）。
func Roles() map[string]model.Role {
	return map[string]model.Role{
		// 野次马阵营。
		model.RoleCirno: {
			ID: model.RoleCirno, Name: "琪露诺", Camp: model.CampYajiuma, HP: 9,
			WinCond: model.WinCirnoSurvive,
			Abilities: []string{
				AbilityCirnoDiamondBlizzard,
				AbilityCirnoFreezeAtmosphere,
			},
		},
		model.RoleKaguya: {
			ID: model.RoleKaguya, Name: "蓬莱山辉夜", Camp: model.CampYajiuma, HP: 10,
			WinCond:   model.WinKaguyaEquipment,
			Abilities: []string{AbilityKaguyaKinkakuji},
		},
		model.RoleKomachi: {
			ID: model.RoleKomachi, Name: "小野冢小町", Camp: model.CampYajiuma, HP: 11,
			WinCond:   model.WinKomachiKills,
			Abilities: []string{AbilityKomachiHiganRetour},
		},
		model.RoleEirin: {
			ID: model.RoleEirin, Name: "八意永琳", Camp: model.CampYajiuma, HP: 8,
			WinCond: model.WinEirinFollow,
			Abilities: []string{
				AbilityEirinLifeGame,
				AbilityEirinRisingGame,
				AbilityEirinChuutenNoTenchi,
			},
		},
		model.RoleKanako: {
			ID: model.RoleKanako, Name: "八坂神奈子", Camp: model.CampYajiuma, HP: 12,
			WinCond:   model.WinKanakoHpKill,
			Reveal:    model.RevealKanakoLimit,
			Abilities: []string{AbilityKanakoKamiNoKayu},
		},
		model.RoleParsee: {
			ID: model.RoleParsee, Name: "水桥帕露西", Camp: model.CampYajiuma, HP: 11,
			WinCond:   model.WinParseeFirstOrTwo,
			Abilities: []string{AbilityParseeJealousy},
		},

		// 自机阵营。
		model.RoleReimu: {
			ID: model.RoleReimu, Name: "博丽灵梦", Camp: model.CampJiki, HP: 11,
			WinCond: model.WinJikiCamp,
			Abilities: []string{
				AbilityReimuDreamSeal,
				AbilityReimuDreamSealFlash,
			},
		},
		model.RoleMarisa: {
			ID: model.RoleMarisa, Name: "雾雨魔理沙", Camp: model.CampJiki, HP: 12,
			WinCond:   model.WinJikiCamp,
			Abilities: []string{AbilityMarisaMasterSpark},
		},
		model.RoleSakuya: {
			ID: model.RoleSakuya, Name: "十六夜咲夜", Camp: model.CampJiki, HP: 14,
			WinCond:   model.WinJikiCamp,
			Abilities: []string{AbilitySakuyaEternalMeek},
		},
		model.RoleYoumu: {
			ID: model.RoleYoumu, Name: "魂魄妖梦", Camp: model.CampJiki, HP: 13,
			WinCond:   model.WinJikiCamp,
			Reveal:    model.RevealYoumuDamage,
			Abilities: []string{AbilityYoumuSatelliteSlash},
		},
		model.RoleSanae: {
			ID: model.RoleSanae, Name: "东风谷早苗", Camp: model.CampJiki, HP: 11,
			WinCond:   model.WinJikiCamp,
			Abilities: []string{AbilitySanaeMiracleFruit},
		},

		// BOSS 阵营。
		model.RoleRemilia: {
			ID: model.RoleRemilia, Name: "蕾米莉亚", Camp: model.CampBoss, HP: 13,
			WinCond:   model.WinBossCamp,
			Reveal:    model.RevealRemiliaDamage,
			Abilities: []string{AbilityRemiliaVampireFantasy},
		},
		model.RoleYuyuko: {
			ID: model.RoleYuyuko, Name: "西行寺幽幽子", Camp: model.CampBoss, HP: 14,
			WinCond:   model.WinBossCamp,
			Abilities: []string{AbilityYuyukoBloom},
		},
		model.RoleYukari: {
			ID: model.RoleYukari, Name: "八云紫", Camp: model.CampBoss, HP: 12,
			WinCond:   model.WinBossCamp,
			Reveal:    model.RevealYukariDamage,
			Abilities: []string{AbilityYukariShinobi},
		},
		model.RoleUtsuho: {
			ID: model.RoleUtsuho, Name: "灵乌路空", Camp: model.CampBoss, HP: 11,
			WinCond: model.WinBossCamp,
			Abilities: []string{
				AbilityUtsuhoMegaFlare,
				AbilityUtsuhoNuclearRampage,
			},
		},
		model.RoleNue: {
			ID: model.RoleNue, Name: "封兽鵺", Camp: model.CampBoss, HP: 11,
			WinCond: model.WinBossCamp,
			Abilities: []string{
				AbilityNueUnknownSeed,
				AbilityNueRyuujiBow,
			},
		},
	}
}

// RolesByCamp 返回各阵营的角色 id 列表，按 id 字典序排列（顺序确定，R-5）。
func RolesByCamp(roles map[string]model.Role) map[model.Camp][]string {
	grouped := map[model.Camp][]string{}
	for id, role := range roles {
		grouped[role.Camp] = append(grouped[role.Camp], id)
	}
	for camp, ids := range grouped {
		sort.Strings(ids)
		grouped[camp] = ids
	}
	return grouped
}
