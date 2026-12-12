// Package engine 实现 touranki 的规则引擎：回合状态机与结算流水线。
//
// 只有本包可以修改 model.Game（P-2 / S-1）；所有状态变化都经过同一条流水线
// Action → Event → Effect → Pending（docs/READING.md）。
package engine

import (
	"errors"
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/log"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
	"touranki-core/internal/rules"
)

// 引擎的哨兵错误；proto 层据此映射协议错误码（docs/engine.md）。
var (
	ErrNotYourTurn   = errors.New("engine: not your turn")     // 不是该玩家的操作窗口
	ErrIllegalAction = errors.New("engine: illegal action")    // 时机或参数不合法
	ErrNoPending     = errors.New("engine: no pending prompt") // 当前没有等待中的选择
	ErrWrongPrompt   = errors.New("engine: wrong prompt id")   // prompt_id 不匹配
	ErrInvalidOption = errors.New("engine: invalid option")    // 取值不在 options 中
	ErrGameFinished  = errors.New("engine: game finished")     // 对局已结束
	ErrBadPhase      = errors.New("engine: wrong phase")       // 阶段不允许该操作
	ErrDeckEmpty     = errors.New("engine: deck empty")        // 卡组耗尽且不允许补充
)

// Options 构造引擎所需的依赖。
type Options struct {
	Content *content.Set // 内容集合；为空取 content.Default()
	Logger  *zap.Logger  // 日志器；为空取 log.Default()
}

// Engine 是规则引擎：持有可注入的内容与日志，按请求驱动一局 model.Game。
type Engine struct {
	content *content.Set
	logger  *zap.Logger
}

// New 构造规则引擎。
func New(opts Options) *Engine {
	set := opts.Content
	if set == nil {
		set = content.Default()
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	return &Engine{content: set, logger: logger.Named("engine")}
}

// Content 返回引擎使用的内容集合。
func (e *Engine) Content() *content.Set {
	return e.content
}

// slotOffBoard 表示玩家棋子尚未放上棋盘（准备阶段棋子留在手边，第一次移动才落位）。
const slotOffBoard = -1

// 支持的人数范围（规则 §一：游玩人数 3~8 人）。
const (
	minPlayers = 3
	maxPlayers = 8
)

// CreateSpec 描述 create 请求的强类型参数。
type CreateSpec struct {
	GameID  string       // 对局 id，由调用方生成并保证唯一
	Players []PlayerSpec // 玩家列表，座位号必须为 0..n-1 且互不重复
	Ruleset model.Ruleset
	RNG     rng.State
}

// Create 构造一局尚未开始的对局（phase=waiting）。
//
// 参数与返回值：见 CreateSpec；玩家数量不足 2 人、座位或 id 重复时返回 ErrIllegalAction。
//
// 注意事项：洗牌与发牌都在 start 时进行；调用方需自行保证 game_id 唯一（docs/engine.md）。
func (e *Engine) Create(spec CreateSpec) (*model.Game, error) {
	if err := validatePlayers(spec.Players); err != nil {
		return nil, err
	}

	players := make([]*model.Player, len(spec.Players))
	for _, p := range spec.Players {
		players[p.Seat] = &model.Player{
			ID:        p.ID,
			Name:      p.Name,
			Seat:      p.Seat,
			Alive:     true,
			Damage:    0,
			Slot:      slotOffBoard,
			Equipment: []string{},
		}
	}

	game := &model.Game{
		ID:      spec.GameID,
		Ruleset: spec.Ruleset.Normalize(),
		Phase:   model.PhaseWaiting,
		Players: players,
		Board:   e.content.Board(),
		Decks:   map[model.DeckID]*model.Deck{},
		RNG:     spec.RNG,
		Round:   1,
	}

	if spec.RNG.Algorithm != "" {
		game.Seq++
		e.newRunner(game).Emit(model.EventGameCreated, model.EventData{})
	}

	e.logger.Info("game created",
		zap.String("game_id", game.ID),
		zap.Int("players", len(players)),
		zap.String("mode", string(game.Ruleset.Mode)),
	)
	return game, nil
}

// Do 处理一次操作。
//
// 参数：
//   - g *model.Game：对局状态；**失败时可能已被部分修改**，调用方必须丢弃该副本
//     （core.go 只在成功时写回存储，因此对外仍表现为「失败不改变状态」，E-6）。
//   - action Action：操作的强类型参数。
//
// 返回值：
//   - []model.Event：本次操作产生的事件，全部带有新的状态版本号。
//   - error：哨兵错误（ErrNotYourTurn / ErrIllegalAction / ErrNoPending / ...）。
//
// 注意事项：状态版本号 Game.Seq 在每次成功改变状态的操作上 +1（同一操作的事件共享该版本号，
// 见 docs/engine.md 与实现计划 §7.3 决策 6）；state 查询不改变版本号。
func (e *Engine) Do(g *model.Game, action Action) ([]model.Event, error) {
	if g == nil {
		return nil, fmt.Errorf("engine: do %s: nil game: %w", action.Type, ErrIllegalAction)
	}
	run := e.newRunner(g)
	if err := run.validate(action); err != nil {
		return nil, err
	}

	if action.Type == ActionState {
		return nil, nil
	}
	source, err := rng.FromState(g.RNG)
	if err != nil {
		return nil, err
	}
	run.rng = source
	start := len(g.Events)
	g.Seq++
	if err := run.execute(action); err != nil {
		return nil, err
	}
	if err := run.run(); err != nil {
		return nil, err
	}
	g.RNG = source.State()

	if start > len(g.Events) {
		start = len(g.Events)
	}
	events := make([]model.Event, len(g.Events)-start)
	copy(events, g.Events[start:])
	e.logger.Debug("action done",
		zap.String("game_id", g.ID),
		zap.String("action", string(action.Type)),
		zap.String("player_id", action.From),
		zap.Int64("seq", g.Seq),
		zap.Int("events", len(events)),
	)
	return events, nil
}

// validate 校验信封与时机；失败时不得改变任何状态（E-6）。
func (r *runner) validate(action Action) error {
	g := r.game
	switch action.Type {
	case ActionState:
		return nil
	case ActionStart:
		if g.Phase != model.PhaseWaiting {
			return fmt.Errorf("engine: start in phase %q: %w", g.Phase, ErrBadPhase)
		}
		return nil
	case ActionAbort:
		// TODO(OPEN-7): abort 在 docs/engine.md 中为预留接口，需要时再设计。
		return fmt.Errorf("engine: abort is reserved: %w", ErrIllegalAction)
	}

	if g.Phase == model.PhaseFinished {
		return ErrGameFinished
	}
	if g.Phase != model.PhaseRunning {
		return fmt.Errorf("engine: phase %q: %w", g.Phase, ErrBadPhase)
	}
	if action.Type != ActionAbility && len(action.Params) != 0 {
		return fmt.Errorf("engine: unexpected ability parameters: %w", ErrIllegalAction)
	}

	// 有等待中的选择时，只有该玩家可以 respond / pass，或依 docs/READING.md 公开自己的身份。
	if g.Pending != nil {
		if action.From != g.Pending.Player {
			return ErrNotYourTurn
		}
		switch action.Type {
		case ActionRespond:
			if action.PromptID == "" || action.PromptID != g.Pending.ID {
				return fmt.Errorf("engine: respond %q: %w", action.PromptID, ErrWrongPrompt)
			}
			option, ok := findOption(g.Pending, action.Value)
			if !ok {
				return ErrInvalidOption
			}
			if ability := g.Pending.Context.Ability; ability != "" &&
				(option.Value.Bool == nil || *option.Value.Bool) && !r.canExecuteAbility(action.From, ability) {
				return ErrIllegalAction
			}
			return nil
		case ActionPass:
			if !g.Pending.AllowPass {
				return fmt.Errorf("engine: pass: prompt %q does not allow pass: %w", g.Pending.ID, ErrIllegalAction)
			}
			if action.PromptID != "" && action.PromptID != g.Pending.ID {
				return fmt.Errorf("engine: pass %q: %w", action.PromptID, ErrWrongPrompt)
			}
			return nil
		case ActionReveal:
			// 待弃牌时只允许确认；涉及身份公开的选择也不能另发 reveal 绕过。
			if g.Pending.Kind == model.PromptDiscardCard ||
				g.Pending.Context.Ability == content.AbilityCirnoFreezeAtmosphere || g.Pending.Context.Reason == kanakoReveal ||
				(g.Pending.Kind == model.PromptYesNo && g.Pending.Context.Handler == content.HandlerMoriyaServantFlier) {
				return ErrIllegalAction
			}
			return r.validateReveal(action)
		default:
			return ErrNotYourTurn
		}
	}

	if action.Type == ActionRespond {
		return ErrNoPending
	}
	if r.liveTurnPlayer(action.From) == nil {
		return ErrNotYourTurn
	}

	switch action.Type {
	case ActionMove:
		return r.validateMove(action)
	case ActionArea:
		return r.validateArea(action)
	case ActionAttack:
		return r.validateAttack(action)
	case ActionPlayCard:
		return r.validatePlayCard(action)
	case ActionAbility:
		return r.validateAbility(action)
	case ActionReveal:
		return r.validateReveal(action)
	case ActionPass:
		return r.validatePass()
	}
	return nil
}

// validatePass 校验无 Pending 时的 pass：只能在可选步骤（场所行动 / 攻击）放弃。
//
// 注意事项：持有「火の鳥」或琪露诺公开身份后，只要有可能就必须攻击，此时不允许 pass。
func (r *runner) validatePass() error {
	switch r.game.Turn.Step {
	case model.StepArea:
		return nil
	case model.StepAttack:
		p := playerByID(r.game, r.game.Turn.Player)
		// 「必须攻击」只在射程内确实有目标时成立。
		if p != nil && r.forcedToAttack(p) && len(rules.LegalAttackTargets(r.game, p.ID)) > 0 {
			return fmt.Errorf("engine: pass: %q must attack: %w", p.ID, ErrIllegalAction)
		}
		return nil
	}
	return fmt.Errorf("engine: pass in step %q: %w", r.game.Turn.Step, ErrIllegalAction)
}

// execute 按操作类型分发到对应流程。
func (r *runner) execute(action Action) error {
	switch action.Type {
	case ActionStart:
		return r.execStart()
	case ActionMove:
		return r.execMove(action)
	case ActionArea:
		return r.execArea(action)
	case ActionAttack:
		return r.execAttack(action)
	case ActionPlayCard:
		return r.execPlayCard(action)
	case ActionAbility:
		return r.execAbility(action)
	case ActionReveal:
		return r.execReveal(action)
	case ActionRespond:
		return r.execRespond(action)
	case ActionPass:
		return r.execPass(action)
	}
	return fmt.Errorf("engine: execute %q: %w", action.Type, ErrIllegalAction)
}

// validatePlayers 校验 create 的玩家列表：人数为 3~8（规则 §一）、座位号连续且 id 不重复。
func validatePlayers(players []PlayerSpec) error {
	if len(players) < minPlayers || len(players) > maxPlayers {
		return fmt.Errorf("engine: create: %d players (want %d..%d): %w", len(players), minPlayers, maxPlayers, ErrIllegalAction)
	}
	ids := make(map[string]bool, len(players))
	seats := make(map[int]bool, len(players))
	for _, p := range players {
		if p.ID == "" {
			return fmt.Errorf("engine: create: empty player id: %w", ErrIllegalAction)
		}
		if ids[p.ID] {
			return fmt.Errorf("engine: create: duplicate player id %q: %w", p.ID, ErrIllegalAction)
		}
		if p.Seat < 0 || p.Seat >= len(players) || seats[p.Seat] {
			return fmt.Errorf("engine: create: bad seat %d: %w", p.Seat, ErrIllegalAction)
		}
		ids[p.ID] = true
		seats[p.Seat] = true
	}
	return nil
}

// playerByID 返回玩家指针；对局或玩家不存在时返回 nil。
func playerByID(g *model.Game, id string) *model.Player {
	if g == nil {
		return nil
	}
	for _, p := range g.Players {
		if p != nil && p.ID == id {
			return p
		}
	}
	return nil
}
