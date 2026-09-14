package model

// Mode 是游戏模式，取值与 Core README 4.3 的 ruleset.mode 一致。
type Mode string

// 游戏模式取值。
const (
	ModeBasic   Mode = "basic"   // 基础规则：无特殊能力
	ModeNormal  Mode = "normal"  // 普通游戏：启用特殊能力
	ModeHard    Mode = "hard"    // 困难：多发角色卡，死亡玩家成为审判员
	ModeLunatic Mode = "lunatic" // Lunatic：BOSS / 自机各 1 张加随机混合
)

// Ruleset 是本局启用的规则开关。
//
// 注意事项：所有规则分支只读这些开关（G-1），禁止在流程代码里写死模式判断。
type Ruleset struct {
	Mode            Mode `json:"mode"`             // 游戏模式，空值按 basic 处理
	Abilities       bool `json:"abilities"`        // 是否启用特殊能力
	RevealCondition bool `json:"reveal_condition"` // 选择规则「真实身份公开条件」
	ShortTime       bool `json:"short_time"`       // 时间缩短规则（6 人以上开局命莲寺轮）
	NoDeckRefill    bool `json:"no_deck_refill"`   // 选择规则「卡组耗尽不补充」
	HimeKomeAdjust  bool `json:"hime_kome_adjust"` // 选择规则「辉夜 4→3 / 小町 3→2」
}

// Normalize 补齐零值：mode 为空时按 basic 处理（Core README 4.3 的默认值）。
func (rs Ruleset) Normalize() Ruleset {
	if rs.Mode == "" {
		rs.Mode = ModeBasic
	}
	return rs
}
