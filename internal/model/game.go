// Package model 定义对局的领域数据：只有数据结构与常量，不含流程逻辑。
//
// 对局状态只存在于 Game 中，只有 internal/engine 可以修改它，其余包只读。
// 进入存档路径的字段一律强类型：禁止 any / map[string]any，保证「存档 = 一份 Game 的 JSON」。
package model

import (
	"encoding/json"
	"errors"
	"fmt"

	"touranki-core/internal/rng"
)

// Phase 表示对局所处的阶段，取值与 docs/engine.md 的 phase 一致。
type Phase string

// 对局阶段取值。
const (
	PhaseWaiting  Phase = "waiting"  // 已建立、尚未开始（未发牌）
	PhaseRunning  Phase = "running"  // 进行中
	PhaseFinished Phase = "finished" // 已结束
)

// Step 表示回合内的步骤，取值与 docs/engine.md 的 turn.step 一致。
type Step string

// 回合步骤取值，顺序即回合流程：TurnStart → Move → Area → Attack → TurnEnd。
const (
	StepTurnStart Step = "turn_start" // 回合开始：能力询问
	StepMove      Step = "move"       // 移动（必须）
	StepArea      Step = "area"       // 场所行动（可选）
	StepAttack    Step = "attack"     // 攻击（可选）
	StepTurnEnd   Step = "turn_end"   // 回合结束：额外回合结算
)

// Clone 深拷贝对局，返回一份与原对局完全独立的副本。
//
// 参数：无（接收者就是要拷贝的对局）。
//
// 返回值：
//   - *Game：副本；接收者为 nil 时返回 nil。
//   - error：编码 / 解码失败时非空（正常不可达：存档路径字段全部强类型且可无损 roundtrip）。
//
// 注意事项：实现用 JSON 编解码 —— 与「存档 = 一份 Game 的 JSON」是同一份形状，因此不需要
// 手写易与 model 脱节的逐字段拷贝。store 使用它隔离存储与调用方。
func (g *Game) Clone() (*Game, error) {
	if g == nil {
		return nil, errors.New("model: clone: nil game")
	}

	encoded, err := json.Marshal(g)
	if err != nil {
		return nil, fmt.Errorf("model: clone: %w", err)
	}

	var cloned Game
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return nil, fmt.Errorf("model: clone: %w", err)
	}
	return &cloned, nil
}

// Game 是一局对局的全部真值状态；存档即本结构的一份 JSON。
//
// 注意事项：除 engine 外任何包都不得修改本结构；Events 只追加不修改。
type Game struct {
	ID      string           `json:"id"`      // 对局 id，由调用方生成并保证唯一
	Ruleset Ruleset          `json:"ruleset"` // 本局启用的规则开关
	Phase   Phase            `json:"phase"`   // 对局阶段
	Players []*Player        `json:"players"` // 按座位顺序排列的玩家
	Board   Board            `json:"board"`   // 棋盘：场所排列、骰目分布、射程
	Decks   map[DeckID]*Deck `json:"decks"`   // 三类卡组的剩余牌序与弃牌堆
	Turn    TurnState        `json:"turn"`    // 当前回合
	Stack   []Frame          `json:"stack"`   // 结算栈，栈顶为切片最后一个元素
	// 死亡或装备转移触发检查；等同一效果的伤害、战利品与吸血结清后消费。
	WinCheckNeeded bool      `json:"win_check_needed,omitempty"`
	Pending        *Pending  `json:"pending,omitempty"` // 当前阻塞等待的选择，同一时刻最多 1 个
	Events         []Event   `json:"events"`            // 事件日志，按 seq 递增追加
	RNG            rng.State `json:"rng"`               // 随机源状态：种子 + 抽取次数
	Seq            int64     `json:"seq"`               // 状态版本号，每次状态实际变化 +1
	PromptSeq      int64     `json:"prompt_seq"`        // prompt_id 计数器，下一个 Pending 取 pr-<PromptSeq+1>
	Round          int       `json:"round"`             // 轮次，从 1 起
	Result         *Result   `json:"result,omitempty"`  // 终局结果，仅 phase 为 finished 时非空
	// JudgeCards 是困难 / Lunatic 模式下多出来的角色卡 id（审判员开局确认，不对其他玩家公开）。
	JudgeCards []string `json:"judge_cards,omitempty"`
}

// PlayerIDsAt 返回位于指定场所格上的存活玩家 id，按座位顺序排列。
//
// 注意事项：占用者由 Player.Slot 推导，不存第二份数据（棋盘只存场所卡本身）。
func (g *Game) PlayerIDsAt(slot int) []string {
	ids := make([]string, 0, len(g.Players))
	for _, p := range g.Players {
		if p != nil && p.Alive && p.Slot == slot {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// TurnState 描述当前回合：谁在行动、走到哪一步、还有几个额外回合要连续进行。
//
// 注意事项：ExtraTurns 由 TurnEnd 处的额外回合挂点消费（幽幽子「开花」）。
type TurnState struct {
	Player          string   `json:"player"`                      // 当前回合玩家 id
	Step            Step     `json:"step"`                        // 当前步骤
	ExtraTurns      int      `json:"extra_turns"`                 // 当前玩家待执行的额外回合数
	ExtraTurnQueue  []string `json:"extra_turn_queue,omitempty"`  // 其他玩家插入的额外回合
	ExtraTurnResume string   `json:"extra_turn_resume,omitempty"` // 插入回合结束后从谁之后恢复顺序
}

// Winner 描述一名胜者；同一阵营可以同时有多名胜者。
type Winner struct {
	Player string `json:"player"` // 玩家 id
	Camp   Camp   `json:"camp"`   // 该玩家所属阵营
}

// Result 是对局终局结果，只在 Phase 为 finished 时非空。
type Result struct {
	Reason  string   `json:"reason"`  // 结束原因，取值见 ReasonBossAllDead 等常量
	Winners []Winner `json:"winners"` // 胜者列表，可为多人
}

// 终局原因取值；Ruleset 开关与各角色胜利条件共同决定最终采用哪一个。
const (
	ReasonBossAllDead   = "boss_all_dead"  // BOSS 阵营全灭：自机方获胜
	ReasonJikiAllDead   = "jiki_all_dead"  // 自机阵营全灭：BOSS 方获胜
	ReasonYajiumaDeaths = "yajiuma_deaths" // 野次马死亡 3 人以上：BOSS 方获胜
	ReasonYajiumaWin    = "yajiuma_win"    // 野次马达成个人胜利条件
	ReasonNoSurvivors   = "no_survivors"   // 全员退场且没有胜者
)

// FrameKind 是结算栈帧的种类，对应 docs/READING.md 的主要帧类型。
type FrameKind string

// 帧种类取值。
const (
	FramePlacement FrameKind = "placement"  // 开局落位帧：按座位顺序每人掷骰决定起始场所
	FrameTurn      FrameKind = "turn"       // 回合帧：驱动 TurnStart → Move → Area → Attack → TurnEnd
	FrameMove      FrameKind = "move"       // 移动帧
	FrameArea      FrameKind = "area"       // 场所行动帧
	FrameAttack    FrameKind = "attack"     // 攻击帧
	FrameDamage    FrameKind = "damage"     // 伤害结算帧（含受击时触发的反应能力）
	FrameDeath     FrameKind = "death"      // 死亡结算帧
	FrameWinCheck  FrameKind = "win_check"  // 胜负检查帧
	FrameExtraTurn FrameKind = "extra_turn" // 额外回合帧
	FrameShortTime FrameKind = "short_time" // 时间缩短规则的开局命莲寺轮（规则 §三）
)

// Frame 是结算栈上的一帧。
//
// 采用「组合字段 struct + omitempty」，而非接口多态：序列化形状稳定、可 DeepEqual 对照、
// 无需接口注册（实现计划 7.3 决策 1）。
//
// 成员：
//   - Kind：帧种类，决定 engine 如何推进本帧。
//   - Stage：帧内子阶段（同一帧多次恢复时用来记住进度）。
//   - Player：帧的主体玩家（回合玩家 / 受害者 / 攻击者 / 拾取者）。
//   - Targets：帧涉及的多个玩家 id（多目标攻击、战利品候选等）。
//   - By：行为发起者 id（伤害来源、击杀者）。
//   - Amount：数值（伤害量、回复量、剩余次数）。
//   - Cause：原因，取值见 CauseAttack 等常量。
//   - Card / Ability：本次结算关联的卡牌 id / 能力 id。
//   - Place / Slot / Deck：场所 id / 场所格编号 / 卡组 id。
type Frame struct {
	Kind           FrameKind `json:"kind"`
	Stage          string    `json:"stage,omitempty"`
	Player         string    `json:"player,omitempty"`
	Target         string    `json:"target,omitempty"` // 单一目标玩家 id（场所行动等）
	Targets        []string  `json:"targets,omitempty"`
	By             string    `json:"by,omitempty"`
	Mode           string    `json:"mode,omitempty"` // 帧内的子模式（移动方式 / 永远亭的 damage-heal 等）
	Amount         int       `json:"amount,omitempty"`
	Cause          string    `json:"cause,omitempty"`
	Card           string    `json:"card,omitempty"`
	Ability        string    `json:"ability,omitempty"`
	Place          string    `json:"place,omitempty"`
	Slot           *int      `json:"slot,omitempty"`
	Deck           DeckID    `json:"deck,omitempty"`
	D4             int       `json:"d4,omitempty"`              // 本次结算涉及的四面骰骰目（攻击 / 伤害帧记录用，R-3）
	D6             int       `json:"d6,omitempty"`              // 本次结算涉及的六面骰骰目
	DamagedTargets int       `json:"damaged_targets,omitempty"` // 本次攻击实际伤及的其他角色数
	Queue          []string  `json:"queue,omitempty"`           // 帧内待处理队列（如回合开始要逐个询问的能力 id）
}
