package model

// Camp 表示角色所属阵营，取值与 Core README 5.2 的 camp 一致。
type Camp string

// 阵营取值。
const (
	CampBoss    Camp = "boss"    // BOSS：异变的犯人
	CampJiki    Camp = "jiki"    // 自机：以解决异变为目标
	CampYajiuma Camp = "yajiuma" // 野次马：各有算盘的围观者
)

// Role 是角色卡的数据部分。
//
// 成员：
//   - ID / Name：角色 id 与显示名。
//   - Camp：所属阵营。
//   - HP：承受伤害上限；Damage >= HP 即死亡。
//   - WinCond：胜利条件求值器 id，对应 rules/win.go 中的求值函数。
//   - Reveal：公开限制 id，对应 rules/win.go 中的揭示条件求值；空表示无限制。
//   - Abilities：能力 id 列表，对应 content 的能力注册表。
//
// 注意事项：本结构只有数据；能力的行为实现在 content/abilities.go（D-4 / G-2）。
type Role struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Camp      Camp     `json:"camp"`
	HP        int      `json:"hp"`
	WinCond   string   `json:"win_cond"`
	Reveal    string   `json:"reveal,omitempty"`
	Abilities []string `json:"abilities,omitempty"`
}

// 16 名角色的 id；卡表（content/roles.go）与规则求值（rules）共用，避免两处漂移。
const (
	RoleCirno   = "cirno"   // 琪露诺
	RoleKaguya  = "kaguya"  // 蓬莱山辉夜
	RoleKomachi = "komachi" // 小野塚小町
	RoleEirin   = "eirin"   // 八意永琳
	RoleKanako  = "kanako"  // 八坂神奈子
	RoleParsee  = "parsee"  // 水桥帕露西
	RoleReimu   = "reimu"   // 博丽灵梦
	RoleMarisa  = "marisa"  // 雾雨魔理沙
	RoleSakuya  = "sakuya"  // 十六夜咲夜
	RoleYoumu   = "youmu"   // 魂魄妖梦
	RoleSanae   = "sanae"   // 东风谷早苗
	RoleRemilia = "remilia" // 蕾米莉亚・斯卡蕾特
	RoleYuyuko  = "yuyuko"  // 西行寺幽幽子
	RoleYukari  = "yukari"  // 八云紫
	RoleUtsuho  = "utsuho"  // 灵乌路空
	RoleNue     = "nue"     // 封兽鵺
)

// 胜利条件 id，对应 rules/win.go 的求值分支；同阵营角色共用一个阵营条件 id。
const (
	WinBossCamp         = "boss_camp"           // BOSS：自机全灭，或野次马死亡 3 人以上
	WinJikiCamp         = "jiki_camp"           // 自机：BOSS 全灭
	WinCirnoSurvive     = "cirno_survive"       // 琪露诺：活到游戏结束
	WinKaguyaEquipment  = "kaguya_equipment"    // 辉夜：持有 4 件以上装备
	WinKomachiKills     = "komachi_kills"       // 小町：以攻击击杀 3 人以上
	WinEirinFollow      = "eirin_follow"        // 永琳：右手边的玩家获胜
	WinKanakoHpKill     = "kanako_hp_kill"      // 神奈子：以攻击击杀 HP 13 以上的角色
	WinParseeFirstOrTwo = "parsee_first_or_two" // 帕露西：最先死亡，或场上只剩 2 人
)

// 公开限制 id（仅在 reveal_condition 开关开启时生效），对应 rules/win.go 的求值分支。
const (
	RevealYoumuDamage   = "youmu_damage"   // 妖梦：伤害不属于 4,5,6,8,9 时不能主动公开
	RevealRemiliaDamage = "remilia_damage" // 蕾米莉亚：伤害 9 以下时不能主动公开
	RevealYukariDamage  = "yukari_damage"  // 八云紫：伤害 8~9 时必须公开
	RevealKanakoLimit   = "kanako_limit"   // 神奈子：击杀 HP 12 以下角色时必须公开，且平时无法公开
)

// 规则求值需要按 id 识别的能力（其余能力 id 由 content 定义）。
const (
	// AbilityEirinChuutenNoTenchi 是永琳「天丸『壺中の天地』」：使用后把跟随方向由右手边改为左手边，
	// 因此 rules 的胜利条件求值必须能识别它。
	AbilityEirinChuutenNoTenchi = "eirin_chuuten_no_tenchi"
	// AbilityKanakoKamiNoKayu 是神奈子「筒粥『神の粥』」：胜利条件追加「游戏结束时身处守矢神社」，
	// 因此 rules 的判断必须能识别它（能力未启用时不得套用这条追加条件）。
	AbilityKanakoKamiNoKayu = "kanako_kami_no_kayu"
)
