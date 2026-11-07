package engine

import "touranki-core/internal/model"

// ActionType 是内部操作类型，取值与 docs/engine.md 的 action.type 一致。
//
// 注意事项：这些类型定义在 engine 包内，JSON → Action 的转换由 proto 层负责，
// 因此 engine 不依赖 proto（设计决策：保持 proto → engine 的单向依赖）。
type ActionType string

// 操作类型取值。
const (
	ActionCreate   ActionType = "create"    // 建立对局（此时不发牌）
	ActionStart    ActionType = "start"     // 开始：洗牌、发角色卡、选先手
	ActionMove     ActionType = "move"      // 移动步骤
	ActionArea     ActionType = "area"      // 场所行动步骤
	ActionAttack   ActionType = "attack"    // 攻击步骤
	ActionPlayCard ActionType = "play_card" // 主动打出一张持有的命莲寺手牌
	ActionAbility  ActionType = "ability"   // 使用特殊能力
	ActionReveal   ActionType = "reveal"    // 公开自己的角色卡
	ActionRespond  ActionType = "respond"   // 回应待处理选择
	ActionPass     ActionType = "pass"      // 放弃可选步骤 / 可选能力
	ActionState    ActionType = "state"     // 查询状态（不改变状态）
	ActionAbort    ActionType = "abort"     // 终止对局（预留，见 AGENTS.md OPEN-7）
)

// MoveMode 是移动步骤的移动方式（docs/engine.md）。
type MoveMode string

// 移动方式取值。
const (
	MoveDice     MoveMode = "dice"     // 掷 d4 + d6 按骰目合计移动
	MoveAdjacent MoveMode = "adjacent" // 移动到相邻场所（需要相邻移动能力，Q6：可跨射程）
)

// AreaMode 是永远亭的效果选择（docs/engine.md）。
type AreaMode string

// 永远亭效果取值。
const (
	AreaDamage AreaMode = "damage" // 对目标造成 2 点伤害
	AreaHeal   AreaMode = "heal"   // 为目标回复 1 点伤害
)

// PlayerSpec 描述 create 请求里的一个玩家。
type PlayerSpec struct {
	ID   string // 玩家 id，由调用方生成并保证唯一
	Name string // 显示名
	Seat int    // 座位号，0 起
}

// Action 是一次操作的强类型参数集合。
//
// 注意事项：字段为各 action 的并集，按 Type 选择性使用；
// 具体参数合法性由对应流程函数校验（校验失败返回哨兵错误且不改变状态，E-6）。
type Action struct {
	Type ActionType // 操作类型
	From string     // 发起玩家 id；create / state 不使用

	// create
	Players      []PlayerSpec  // 玩家列表
	Ruleset      model.Ruleset // 本局规则开关
	Seed         int64         // 随机种子
	SeedProvided bool          // 是否由调用方指定了 seed（未指定时 Core 生成并记入 game_created）

	// move
	MoveMode MoveMode // 移动方式
	Slot     *int     // adjacent 移动的目标场所格

	// area
	Place    model.PlaceID // 场所行动所在场所
	AreaMode AreaMode      // 永远亭：damage / heal
	Target   string        // 目标玩家 id
	Deck     model.DeckID  // 人类村落：选择的卡组
	Card     string        // 魔法之森：夺取的装备卡 id；play_card：要打出的手牌 id

	// attack
	Targets   []string // 攻击目标列表
	AttackAll bool     // 是否发动 Master Spark 的全体攻击模式

	// ability
	Ability string            // 能力 id
	Params  map[string]string // 能力参数（可选）

	// respond
	PromptID string            // 回应的 prompt_id
	Value    model.OptionValue // 回应的取值（强类型联合，与 pending.options[].value 对应）

	// state
	Viewer   string // 视角玩家 id；空表示全量公开
	SinceSeq int64  // 只返回该版本号之后的事件
}
