// Package tourankicore 是 touranki-core 的唯一对外门面：JSON 进、JSON 出。
//
// Server 只需要 import 本包；对局状态与规则实现全部藏在 internal/ 里（D-3）。
package tourankicore

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/log"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
	"touranki-core/internal/rng"
	"touranki-core/internal/store"
)

// Options 构造 Core 所需的依赖（docs/READING.md）。
//
// 成员：
//   - Store：对局存储；为空取 store.NewMemory()。
//   - Content：内容集合；为空取 content.Default()。
//   - Logger：日志器；为空取 log.Default()。
//   - Debug：允许输出真值状态（仅测试 / 本地调试，P-6）。
type Options struct {
	Store   store.Store
	Content *content.Set
	Logger  *zap.Logger
	Debug   bool
}

// Core 持有存储、内容与引擎，按 game_id 串行处理请求。
//
// 注意事项：同一 game_id 串行、不同对局并行（S-2）：每局一把锁，不存在全局大锁。
type Core struct {
	store   store.Store
	content *content.Set
	engine  *engine.Engine
	logger  *zap.Logger
	debug   bool

	mu    sync.Mutex
	locks map[string]*gameLock
}

type gameLock struct {
	mu   sync.Mutex
	refs int // 由 Core.mu 保护，计入持锁者及所有等待者。
}

// New 构造 Core。
func New(opts Options) *Core {
	engineLogger := opts.Logger
	if engineLogger == nil {
		engineLogger = log.Default()
	}

	core := &Core{
		store:   opts.Store,
		content: opts.Content,
		engine:  engine.New(engine.Options{Content: opts.Content, Logger: engineLogger}),
		logger:  engineLogger.Named("core"),
		debug:   opts.Debug,
		locks:   make(map[string]*gameLock),
	}
	if core.store == nil {
		core.store = store.NewMemory()
	}
	if core.content == nil {
		core.content = content.Default()
	}
	return core
}

// Handle 处理一条 JSON 请求，返回一条 JSON 响应。
//
// 参数：
//   - ctx context.Context：调用上下文（存储与引擎不使用它做取消；内存实现无 IO）。
//   - req []byte：一条请求的 JSON 字节。
//
// 返回值：
//   - []byte：一条响应的 JSON 字节；协议层失败同样是正常的响应（ok=false）。
//   - error：仅在响应无法编码等「不该发生」的情况下非空。
//
// 注意事项：失败请求不改变存储中的状态（E-6）：引擎在副本上工作，只有成功才写回。
func (c *Core) Handle(ctx context.Context, req []byte) ([]byte, error) {
	return c.handle(ctx, req, false)
}

// HandlePlayer 只接受玩家动作。Server 必须用已认证身份构造信封；响应是供
// Server 分发的广播视图，事件仅含本次提交产生的增量。
func (c *Core) HandlePlayer(ctx context.Context, req []byte) ([]byte, error) {
	return c.handle(ctx, req, true)
}

func (c *Core) handle(ctx context.Context, req []byte, playerOnly bool) ([]byte, error) {
	decoded, err := proto.Decode(req)
	if err != nil {
		c.logger.Warn("bad request",
			zap.Error(err),
		)
		return c.encode(proto.Failure("", "", proto.CodeBadRequest))
	}

	requestID, gameID := decoded.Request.RequestID, decoded.Request.GameID
	if playerOnly && !decoded.PlayerAction {
		return c.encode(proto.Failure(requestID, gameID, proto.CodeBadRequest))
	}
	if decoded.Action.Type == proto.ActionCreate {
		return c.handleCreate(ctx, requestID, gameID, decoded)
	}

	unlock := c.lockGame(gameID)
	defer unlock()

	game, err := c.store.Load(ctx, gameID)
	if err != nil {
		return c.fail(ctx, requestID, gameID, err)
	}

	if decoded.Action.Type == proto.ActionState {
		return c.encode(proto.Success(requestID, gameID, game, c.content, c.viewOptions(decoded)))
	}

	action, err := toEngineAction(decoded)
	if err != nil {
		return c.encode(proto.Failure(requestID, gameID, proto.CodeBadRequest))
	}

	opts := c.viewOptions(decoded)
	if playerOnly {
		opts.SinceSeq = game.Seq
	}
	if _, err := c.engine.Do(game, action); err != nil {
		return c.fail(ctx, requestID, gameID, err)
	}
	if err := c.store.Save(ctx, game); err != nil {
		return c.fail(ctx, requestID, gameID, err)
	}
	return c.encode(proto.Success(requestID, gameID, game, c.content, opts))
}

// ValidateRuleset 与 create 共用规则校验。未提供或为 null 时采用默认规则。
func ValidateRuleset(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var rules proto.RulesetDTO
	return json.Unmarshal(raw, &rules)
}

// handleCreate 处理 create：game_id 唯一性检查 + 建立对局。
func (c *Core) handleCreate(ctx context.Context, requestID, gameID string, decoded proto.Decoded) ([]byte, error) {
	unlock := c.lockGame(gameID)
	defer unlock()

	if _, err := c.store.Load(ctx, gameID); err == nil {
		// TODO(OPEN-9)：重复 game_id 由调用方保证唯一；这里按 docs/engine.md 返回 BAD_REQUEST。
		c.logger.Warn("create with existing game_id",
			zap.String("game_id", gameID),
		)
		return c.encode(proto.Failure(requestID, gameID, proto.CodeBadRequest))
	} else if !errors.Is(err, store.ErrNotFound) {
		return c.fail(ctx, requestID, gameID, err)
	}

	spec := engine.CreateSpec{GameID: gameID}
	// 注意事项：ruleset 可省略（docs/engine.md：字段各有默认值），此时保持零值交给引擎归一
	// （mode 为空 → basic）。这里必须先判空再取值，否则会解引用空指针。
	if decoded.Action.Ruleset != nil {
		spec.Ruleset = decoded.Action.Ruleset.Ruleset()
	}
	for index, p := range decoded.Action.Players {
		seat := index
		if p.Seat != nil {
			seat = *p.Seat
		}
		spec.Players = append(spec.Players, engine.PlayerSpec{ID: p.ID, Name: p.Name, Seat: seat})
	}
	if seed := decoded.Action.Seed; seed != nil {
		spec.RNG = rng.New(*seed).State()
	} else {
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return c.fail(ctx, requestID, gameID, err)
		}
		spec.RNG = rng.NewChaCha8(key).State()
	}

	game, err := c.engine.Create(spec)
	if err != nil {
		return c.fail(ctx, requestID, gameID, err)
	}
	if err := c.store.Save(ctx, game); err != nil {
		return c.fail(ctx, requestID, gameID, err)
	}
	return c.encode(proto.Success(requestID, gameID, game, c.content, c.viewOptions(decoded)))
}

// fail 记录内部错误并返回映射后的协议错误码响应。
func (c *Core) fail(_ context.Context, requestID, gameID string, err error) ([]byte, error) {
	code := mapError(err)
	if code == proto.CodeInternal {
		c.logger.Error("request failed",
			zap.String("game_id", gameID),
			zap.Error(err),
		)
	} else {
		c.logger.Warn("request rejected",
			zap.String("game_id", gameID),
			zap.String("code", string(code)),
			zap.Error(err),
		)
	}
	return c.encode(proto.Failure(requestID, gameID, code))
}

// encode 编码响应。
func (c *Core) encode(response proto.Response) ([]byte, error) {
	encoded, err := proto.Marshal(response)
	if err != nil {
		return nil, fmt.Errorf("core: marshal response: %w", err)
	}
	return encoded, nil
}

// viewOptions 根据请求与 Core 配置构造视角选项。
func (c *Core) viewOptions(decoded proto.Decoded) proto.ViewOptions {
	return proto.ViewOptions{
		Viewer:   decoded.Action.Viewer,
		SinceSeq: decoded.Action.SinceSeq,
		Debug:    c.debug,
	}
}

// DeleteGame 与该对局的请求串行，删除不存在的对局也视为成功。
func (c *Core) DeleteGame(ctx context.Context, gameID string) error {
	unlock := c.lockGame(gameID)
	defer unlock()
	return c.store.Delete(ctx, gameID)
}

// lockGame 返回某对局的解锁函数；同一 game_id 串行执行（S-2）。
func (c *Core) lockGame(gameID string) func() {
	c.mu.Lock()
	lock := c.locks[gameID]
	if lock == nil {
		lock = new(gameLock)
		c.locks[gameID] = lock
	}
	lock.refs++
	c.mu.Unlock()

	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		c.mu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(c.locks, gameID)
		}
		c.mu.Unlock()
	}
}

// LegalAction 是一条「可以把玩家此刻能提交的 action 原样回发」的 JSON 形状。
//
// 注意事项：它是 proto.ActionDTO 的别名 —— legal_actions 的元素与请求里的 action 必须是
// 同一份形状（前端原样回发即被接受），因此不另立一份字段相同的 DTO，否则两边会漂移。
type LegalAction = proto.ActionDTO

// LegalActions 返回该玩家此刻可以合法提交的全部 action。
//
// 参数：
//   - gameID string：对局 id。
//   - playerID string：收件玩家 id。
//
// 返回值：
//   - []LegalAction：可以提交的 action，顺序稳定且无重复；空切片表示此刻只能等待
//     （例如别人正在处理 pending 询问）。
//   - error：对局不存在时包装了 store.ErrNotFound（与 Handle 的错误码映射一致）。
//
// 注意事项：
//   - 枚举走引擎自己的校验口径（与 Handle 同源），返回的每一条都能被原样提交；
//   - 对局状态只读，枚举不执行能力或读取随机流。
func (c *Core) LegalActions(gameID, playerID string) ([]LegalAction, error) {
	unlock := c.lockGame(gameID)
	defer unlock()

	game, err := c.store.Load(context.Background(), gameID)
	if err != nil {
		return nil, err
	}

	actions := c.engine.LegalActions(game, playerID)
	legal := make([]LegalAction, 0, len(actions))
	for _, action := range actions {
		encoded, err := toActionDTO(action)
		if err != nil {
			return nil, err
		}
		legal = append(legal, encoded)
	}
	return legal, nil
}

// toActionDTO 把引擎内部操作转回协议动作（toEngineAction 的逆过程）。
//
// 返回值：协议动作；respond 的取值编码失败时返回错误。
func toActionDTO(action engine.Action) (proto.ActionDTO, error) {
	dto := proto.ActionDTO{
		Type:      string(action.Type),
		Slot:      action.Slot,
		Place:     string(action.Place),
		Target:    action.Target,
		Targets:   action.Targets,
		AttackAll: action.AttackAll,
		Deck:      string(action.Deck),
		Card:      action.Card,
		Ability:   action.Ability,
		Params:    action.Params,
		PromptID:  action.PromptID,
	}
	switch action.Type {
	case engine.ActionMove:
		dto.Mode = string(action.MoveMode)
	case engine.ActionArea:
		// 永远亭的效果与移动方式共用协议字段 mode（docs/engine.md）；其他场所不带 mode。
		dto.Mode = string(action.AreaMode)
	}
	if action.Type == engine.ActionRespond {
		value, err := proto.OptionJSON(action.Value)
		if err != nil {
			return proto.ActionDTO{}, err
		}
		dto.Value = value
	}
	return dto, nil
}

// toEngineAction 把协议层解析结果转换成引擎内部操作。
//
// 注意事项：转换放在 core.go 而不是 proto 包：proto 不得 import engine（D-2）。
func toEngineAction(decoded proto.Decoded) (engine.Action, error) {
	action := engine.Action{
		Type:      engine.ActionType(decoded.Action.Type),
		From:      decoded.Request.From,
		Slot:      decoded.Action.Slot,
		Place:     model.PlaceID(decoded.Action.Place),
		AreaMode:  engine.AreaMode(decoded.Action.Mode),
		Target:    decoded.Action.Target,
		Targets:   decoded.Action.Targets,
		AttackAll: decoded.Action.AttackAll,
		Deck:      model.DeckID(decoded.Action.Deck),
		Card:      decoded.Action.Card,
		Ability:   decoded.Action.Ability,
		Params:    decoded.Action.Params,
		PromptID:  decoded.Action.PromptID,
		Value:     decoded.Option,
		Viewer:    decoded.Action.Viewer,
		SinceSeq:  decoded.Action.SinceSeq,
	}

	switch engine.ActionType(decoded.Action.Type) {
	case engine.ActionMove:
		action.MoveMode = engine.MoveMode(decoded.Action.Mode)
	case engine.ActionArea:
		// 永远亭的 mode 与移动方式共用协议字段，这里按场所区分（docs/engine.md）。
		if model.PlaceID(decoded.Action.Place) != model.PlaceEientei {
			action.AreaMode = ""
		}
	}
	return action, nil
}

// mapError 把存储 / 引擎的哨兵错误映射为协议错误码（docs/engine.md）。
func mapError(err error) proto.ErrorCode {
	switch {
	case err == nil:
		return proto.CodeInternal
	case errors.Is(err, store.ErrNotFound):
		return proto.CodeUnknownGame
	case errors.Is(err, engine.ErrGameFinished):
		return proto.CodeGameFinished
	case errors.Is(err, engine.ErrNotYourTurn):
		return proto.CodeNotYourTurn
	case errors.Is(err, engine.ErrNoPending):
		return proto.CodeNoPending
	case errors.Is(err, engine.ErrWrongPrompt):
		return proto.CodeWrongPrompt
	case errors.Is(err, engine.ErrInvalidOption):
		return proto.CodeInvalidOption
	case errors.Is(err, engine.ErrIllegalAction),
		errors.Is(err, engine.ErrBadPhase),
		errors.Is(err, engine.ErrDeckEmpty),
		errors.Is(err, content.ErrIllegalAbility),
		errors.Is(err, content.ErrPlayerCount),
		errors.Is(err, content.ErrInsufficientRoles):
		return proto.CodeIllegalAction
	}
	return proto.CodeInternal
}
