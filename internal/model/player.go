package model

// 命莲寺卡记忆的方向取值。
const (
	KleinDirectionDrawn    = "drawn"    // 自己抽到（可留在手牌中以后再交付）
	KleinDirectionReceived = "received" // 自己被交付
)

// KleinRecord 记录玩家见过的一张命莲寺卡。
//
// 成员：
//   - Seq：见到该卡时的状态版本号。
//   - Direction：drawn（自己抽到）或 received（被交付）。
//   - CardID / Text：卡牌 id 与卡面文本。
//   - Held：本次 drawn 对应的副本是否仍在手中，供交付与显示关联具体实例。
//   - Judgment：收卡者的公开宣言；尚未宣言或自行留下装备时为空，不表示条件真假。
//
// 注意事项：命莲寺卡内容不得外传，本字段只进本人视角（docs/READING.md）。
type KleinRecord struct {
	Seq       int64          `json:"seq"`
	Direction string         `json:"direction"`
	CardID    string         `json:"card_id"`
	Text      string         `json:"text"`
	Held      bool           `json:"held,omitempty"` // 该次 drawn 对应的实体副本仍在手中
	Judgment  *KleinJudgment `json:"judgment,omitempty"`
}

// KleinJudgment 只记录收卡者实际作出的公开宣言，不记录真实角色、条件判定或鵺的能力结果。
type KleinJudgment struct {
	Seq         int64  `json:"seq"` // 宣言发生时的状态版本号
	Giver       string `json:"giver"`
	Receiver    string `json:"receiver"`
	Declaration string `json:"declaration"` // obey / nothing
}

// KillRecord 记录一次由本玩家攻击造成的击杀。
//
// 成员：
//   - Player：被击杀者 id。
//   - Role / HP：被击杀者的角色 id 与其 HP；小町的杀害计数与神奈子的 HP 门槛判定都依赖它。
//   - Seq：击杀发生时的状态版本号。
type KillRecord struct {
	Player      string `json:"player"`
	Role        string `json:"role"`
	HP          int    `json:"hp"`
	Seq         int64  `json:"seq"`
	PriorDeaths int    `json:"prior_deaths,omitempty"`
}

// Player 是一名玩家的真值状态。
//
// 注意事项：Role 永远是内部真值，Revealed 只控制对外可见性；
// Alive 为 false 的玩家不再参与回合与目标计算。
type Player struct {
	ID              string         `json:"id"`                         // 玩家 id，形如 p-1，由 Server 生成
	Name            string         `json:"name"`                       // 显示名
	Seat            int            `json:"seat"`                       // 座位号，0 起，顺时针
	Alive           bool           `json:"alive"`                      // 是否仍在局中
	Role            string         `json:"role"`                       // 角色 id（内部真值，永远有效）
	Revealed        bool           `json:"revealed"`                   // 是否已公开身份
	ForcedReveal    bool           `json:"forced_reveal"`              // 是否因公开限制被迫公开（神奈子的胜利条件追加判定用）
	Damage          int            `json:"damage"`                     // 伤害计数，GRAZE = 0；Damage >= 角色 HP 即死亡
	Slot            int            `json:"slot"`                       // 所在场所格编号 0..5；-1 表示尚未落位（准备阶段的玩家棋子在手边）
	Equipment       []string       `json:"equipment"`                  // 持有的装备卡 id（公开信息）
	Hand            []string       `json:"hand,omitempty"`             // 持有的命莲寺手牌 id（私有信息）
	KleinMemory     []KleinRecord  `json:"klein_memory,omitempty"`     // 自己见过的命莲寺卡（私有信息）
	Kills           []KillRecord   `json:"kills,omitempty"`            // 由自己的攻击造成的击杀
	AbilityUses     map[string]int `json:"ability_uses,omitempty"`     // 能力 id → 已使用次数
	AbilityProgress map[string]int `json:"ability_progress,omitempty"` // 能力 id → 跨回合累计值（如魔理沙总伤害）
	IsJudge         bool           `json:"is_judge"`                   // 是否为审判员（困难 / Lunatic 模式的死亡玩家）
	// RevealPermission 是本回合内无视公开限制的许可（蕾米莉亚受到 Servant flier 伤害）。
	RevealPermission bool `json:"reveal_permission,omitempty"`
	// AttackImmuneUntilMove 由「三月精的隐蔽处」授予，在自己的下一次移动开始时清除。
	AttackImmuneUntilMove bool `json:"attack_immune_until_move,omitempty"`
}

// Uses 返回某能力已使用的次数；未使用过时返回 0。
func (p *Player) Uses(abilityID string) int {
	return p.AbilityUses[abilityID]
}

// AddUse 为某能力记一次使用，并返回使用后的次数。
func (p *Player) AddUse(abilityID string) int {
	if p.AbilityUses == nil {
		p.AbilityUses = make(map[string]int)
	}
	p.AbilityUses[abilityID]++
	return p.AbilityUses[abilityID]
}

// Progress 返回能力的跨回合累计值。
func (p *Player) Progress(abilityID string) int {
	return p.AbilityProgress[abilityID]
}

// AddProgress 累加能力进度，并返回累加后的值。
func (p *Player) AddProgress(abilityID string, amount int) int {
	if p.AbilityProgress == nil {
		p.AbilityProgress = make(map[string]int)
	}
	p.AbilityProgress[abilityID] += amount
	return p.AbilityProgress[abilityID]
}

// HasEquipment 报告玩家是否持有某件装备。
func (p *Player) HasEquipment(cardID string) bool {
	for _, id := range p.Equipment {
		if id == cardID {
			return true
		}
	}
	return false
}

// KillCount 返回由本玩家攻击造成的击杀人数。
func (p *Player) KillCount() int {
	return len(p.Kills)
}
