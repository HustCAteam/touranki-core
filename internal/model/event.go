package model

// Visibility 是事件的可见性。
type Visibility string

// 可见性取值。
const (
	VisibilityPublic  Visibility = "public"  // 所有玩家可见
	VisibilityPrivate Visibility = "private" // 只对 To 列表中的玩家可见
)

// EventType 是事件种类，取值与 Core README 5.5 的常用 type 一致。
type EventType string

// 事件种类取值。
const (
	EventGameCreated     EventType = "game_created"     // 对局建立（记录 Core 生成的种子）
	EventGameStarted     EventType = "game_started"     // 准备阶段完成，进入第一回合
	EventTurnStarted     EventType = "turn_started"     // 回合开始
	EventTurnEnded       EventType = "turn_ended"       // 回合结束
	EventDiceRolled      EventType = "dice_rolled"      // 实际掷骰完成，先于目的地选择或攻击反应
	EventMove            EventType = "move"             // 移动：骰目与去向
	EventReroll          EventType = "reroll"           // 重掷：骰目落回自己所在场所，本次作废
	EventCardDrawn       EventType = "card_drawn"       // 从博丽 / 守矢 / 人类村落指定的卡组抽卡
	EventCardResolved    EventType = "card_resolved"    // 一次性卡结算完成
	EventEquipmentGained EventType = "equipment_gained" // 获得装备
	EventEquipmentLost   EventType = "equipment_lost"   // 失去装备
	EventKleinDrawn      EventType = "klein_drawn"      // 抽到命莲寺卡（仅抽卡者可见）
	EventKleinGiven      EventType = "klein_given"      // 命莲寺卡已交付（仅抽卡者与被交付者可见）
	EventKleinResolved   EventType = "klein_resolved"   // 命莲寺卡处理结果（宣言内容公开）
	EventDamage          EventType = "damage"           // 伤害
	EventHeal            EventType = "heal"             // 回复
	EventRevealed        EventType = "revealed"         // 公开角色卡
	EventDied            EventType = "died"             // 死亡退场
	EventLoot            EventType = "loot"             // 战利品拾取与其余装备弃置
	EventExtraTurn       EventType = "extra_turn"       // 追加回合
	EventJudgeCheck      EventType = "judge_check"      // 审判员公示（困难 / Lunatic）
	EventGameOver        EventType = "game_over"        // 终局
)

// 伤害、回复与掷骰的原因取值。
const (
	CauseMove    = "move"    // 移动掷骰（包括灵摆与重掷）
	CauseSetup   = "setup"   // 开局落位掷骰
	CauseAttack  = "attack"  // 攻击结算
	CauseAbility = "ability" // 特殊能力
	CausePlace   = "place"   // 场所行动（永远亭）
	CauseCard    = "card"    // 卡牌效果
)

// EventData 是事件载荷字段的并集。
//
// 采用「组合字段 struct + omitempty」而非接口多态（实现计划 7.3 决策 1）：
// 序列化形状稳定、可 DeepEqual 对照、无需接口注册。
//
// 注意事项：取值为 0 有意义的数值字段（Slot / Amount / After）使用指针，
// 以便区分「取值为 0」与「字段不适用」——0 号场所格与 0 点伤害都是合法值。
type EventData struct {
	Player    string   `json:"player,omitempty"`    // 事件主体玩家 id
	Target    string   `json:"target,omitempty"`    // 事件对象玩家 id（交付、指定、拾取）
	By        string   `json:"by,omitempty"`        // 行为发起者玩家 id（伤害来源、击杀者）
	Cause     string   `json:"cause,omitempty"`     // 原因，取值见 CauseAttack 等常量
	Place     string   `json:"place,omitempty"`     // 场所 id
	Deck      DeckID   `json:"deck,omitempty"`      // 卡组 id
	Ability   string   `json:"ability,omitempty"`   // 能力 id
	D4        int      `json:"d4,omitempty"`        // 四面骰骰目
	D6        int      `json:"d6,omitempty"`        // 六面骰骰目
	Sum       int      `json:"sum,omitempty"`       // 骰目合计
	FromSlot  *int     `json:"from_slot,omitempty"` // 移动起点场所格
	ToSlot    *int     `json:"to_slot,omitempty"`   // 移动终点场所格
	Slot      *int     `json:"slot,omitempty"`      // 单格引用（指定场所、抽取结果等）
	Amount    *int     `json:"amount,omitempty"`    // 数值：伤害 / 回复量、额外回合数
	After     *int     `json:"after,omitempty"`     // 变化后的伤害计数
	Card      *CardRef `json:"card,omitempty"`      // 卡牌引用（含卡面文本）
	Role      string   `json:"role,omitempty"`      // 角色 id（南无三：角色卡交给递卡者）
	CardID    string   `json:"card_id,omitempty"`   // 单张卡牌 id（弃置、拾取）
	Cards     []string `json:"cards,omitempty"`     // 多张卡牌 id（装备列表、弃牌）
	Direction string   `json:"direction,omitempty"` // 命莲寺卡记忆方向，取值见 KleinDirectionDrawn 等常量
	Reason    string   `json:"reason,omitempty"`    // 终局原因，取值见 ReasonBossAllDead 等常量
	Winners   []Winner `json:"winners,omitempty"`   // 终局胜者列表
	Judge     string   `json:"judge,omitempty"`     // 审判员玩家 id
	Round     int      `json:"round,omitempty"`     // 轮次
	Seed      *int64   `json:"seed,omitempty"`      // Core 生成的种子（仅在未指定 seed 的 create 里记录）
}

// Event 是一条领域事件；Events 日志只追加。
//
// 成员：
//   - Seq：产生该事件的状态版本号（与响应 seq 同源）。
//   - Type：事件种类。
//   - Visibility：public 或 private；private 必须带 To。
//   - To：可见该私有事件的玩家 id 列表。
//   - Data：事件载荷。
type Event struct {
	Seq        int64      `json:"seq"`
	Type       EventType  `json:"type"`
	Visibility Visibility `json:"visibility"`
	To         []string   `json:"to,omitempty"`
	Data       EventData  `json:"data"`
}
