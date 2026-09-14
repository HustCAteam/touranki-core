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
