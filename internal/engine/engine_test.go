package engine_test

import (
	"errors"
	"fmt"
	"testing"

	"go.uber.org/zap"

	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// newEngine 构造一个使用内置内容、日志丢弃的引擎。
func newEngine() *engine.Engine {
	return engine.New(engine.Options{Logger: zap.NewNop()})
}

// testPlayers 生成 n 名座位连续的玩家。
func testPlayers(n int) []engine.PlayerSpec {
	specs := make([]engine.PlayerSpec, 0, n)
	for i := 0; i < n; i++ {
		specs = append(specs, engine.PlayerSpec{
			ID:   fmt.Sprintf("p-%d", i+1),
			Name: fmt.Sprintf("P%d", i+1),
			Seat: i,
		})
	}
	return specs
}

// newGame 建立一局 3 人普通对局（seed 由调用方指定）。
func newGame(t *testing.T, e *engine.Engine, seed int64) *model.Game {
	t.Helper()
	g, err := e.Create(engine.CreateSpec{
		GameID:       "g-1",
		Players:      testPlayers(3),
		Ruleset:      model.Ruleset{Mode: model.ModeNormal, Abilities: true},
		Seed:         seed,
		SeedProvided: true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return g
}

// startQuiet 建立并开始一局 3 人普通对局，并把开局时的能力窗（若有）拒绝掉，
// 使对局停在「回合开始步骤完成、无等待中的选择」的可预期状态。
//
// 注意事项：能力窗是否出现取决于随机种子发出的角色（回合开始时会询问是否使用能力），
// 因此依赖「无 prompt」前提的用例都应使用本 helper，而不是自己 doOK(start)。
func startQuiet(t *testing.T, e *engine.Engine, seed int64) *model.Game {
	t.Helper()
	g := newGame(t, e, seed)
	doOK(t, e, g, engine.Action{Type: engine.ActionStart})
	clearPending(t, e, g)
	return g
}

// doOK 执行一次操作并要求成功。
func doOK(t *testing.T, e *engine.Engine, g *model.Game, action engine.Action) []model.Event {
	t.Helper()
	events, err := e.Do(g, action)
	if err != nil {
		t.Fatalf("Do(%s): %v", action.Type, err)
	}
	return events
}

func TestCreate_WithSeed(t *testing.T) {
	e := newEngine()
	g := newGame(t, e, 12345)

	if g.Phase != model.PhaseWaiting {
		t.Errorf("phase = %q, want %q", g.Phase, model.PhaseWaiting)
	}
	if g.Seq != 0 {
		t.Errorf("seq = %d, want 0 (create 不产生事件时版本号保持 0)", g.Seq)
	}
	if len(g.Events) != 0 {
		t.Errorf("events = %v, want empty", g.Events)
	}
	if g.Board.Places[0].ID == "" {
		t.Error("board places were not filled")
	}
	for _, p := range g.Players {
		if p.Slot >= 0 {
			t.Errorf("player %q slot = %d, want -1 (尚未落位)", p.ID, p.Slot)
		}
	}
}

func TestCreate_WithoutSeedRecordsIt(t *testing.T) {
	e := newEngine()
	g, err := e.Create(engine.CreateSpec{
		GameID:  "g-1",
		Players: testPlayers(3),
		Ruleset: model.Ruleset{Mode: model.ModeNormal},
		Seed:    4242,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if g.Seq != 1 {
		t.Errorf("seq = %d, want 1", g.Seq)
	}
	if len(g.Events) != 1 {
		t.Fatalf("events = %v, want 1 entry", g.Events)
	}
	event := g.Events[0]
	if event.Type != model.EventGameCreated {
		t.Errorf("event type = %q, want %q", event.Type, model.EventGameCreated)
	}
	if event.Seq != 1 {
		t.Errorf("event seq = %d, want 1", event.Seq)
	}
	if event.Data.Seed == nil || *event.Data.Seed != 4242 {
		t.Errorf("event seed = %v, want 4242", event.Data.Seed)
	}
}

func TestCreate_InvalidPlayers(t *testing.T) {
	e := newEngine()
	tests := []struct {
		name    string
		players []engine.PlayerSpec
	}{
		{name: "too_few", players: testPlayers(1)},
		{
			name: "duplicate_id",
			players: []engine.PlayerSpec{
				{ID: "p-1", Seat: 0},
				{ID: "p-1", Seat: 1},
			},
		},
		{
			name: "bad_seat",
			players: []engine.PlayerSpec{
				{ID: "p-1", Seat: 0},
				{ID: "p-2", Seat: 5},
			},
		},
		{
			name: "empty_id",
			players: []engine.PlayerSpec{
				{ID: "", Seat: 0},
				{ID: "p-2", Seat: 1},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := e.Create(engine.CreateSpec{GameID: "g-1", Players: tt.players}); !errors.Is(err, engine.ErrIllegalAction) {
				t.Errorf("Create error = %v, want ErrIllegalAction", err)
			}
		})
	}
}

func TestStart_EntersFirstTurn(t *testing.T) {
	e := newEngine()
	g := newGame(t, e, 12345)

	events := doOK(t, e, g, engine.Action{Type: engine.ActionStart})
	for g.Pending != nil && g.Pending.Kind == model.PromptChoosePlace {
		pending := g.Pending
		events = append(events, doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: pending.Player,
			PromptID: pending.ID, Value: pending.Options[0].Value,
		})...)
	}

	if g.Phase != model.PhaseRunning {
		t.Errorf("phase = %q, want %q", g.Phase, model.PhaseRunning)
	}
	if g.Seq < 1 {
		t.Errorf("seq = %d, want a committed start", g.Seq)
	}
	if !containsPlayer(g, g.Turn.Player) {
		t.Errorf("turn player = %q, want one of the players", g.Turn.Player)
	}
	if len(g.Stack) != 1 || g.Stack[0].Kind != model.FrameTurn {
		t.Errorf("stack = %+v, want a single turn frame", g.Stack)
	}
	if g.Stack[0].Player != g.Turn.Player {
		t.Errorf("turn frame player = %q, want %q", g.Stack[0].Player, g.Turn.Player)
	}

	// 回合开始能力若出现，放弃后应进入移动步骤。
	for g.Pending != nil {
		if g.Pending.Kind != model.PromptYesNo || g.Pending.Player != g.Turn.Player {
			t.Fatalf("pending = %+v, want the turn player's ability window", g.Pending)
		}
		events = append(events, doOK(t, e, g, engine.Action{
			Type: engine.ActionPass, From: g.Turn.Player, PromptID: g.Pending.ID,
		})...)
	}
	if g.Turn.Step != model.StepMove {
		t.Errorf("step = %q, want %q (能力窗处理完后进入移动)", g.Turn.Step, model.StepMove)
	}
	if g.Pending != nil {
		t.Errorf("pending = %+v, want nil", g.Pending)
	}

	// 完成所有开局选择后，每名玩家先公开骰目再落位。
	want := []model.EventType{model.EventGameStarted}
	for range len(g.Players) {
		want = append(want, model.EventDiceRolled, model.EventMove)
	}
	want = append(want, model.EventTurnStarted)
	if len(events) != len(want) {
		t.Fatalf("events = %v, want %v", eventTypes(events), want)
	}
	for i, expected := range want {
		if events[i].Type != expected {
			t.Errorf("event[%d] = %q, want %q", i, events[i].Type, expected)
		}
	}
	if len(events) > 0 && events[0].Seq != 1 {
		t.Errorf("game_started seq = %d, want 1", events[0].Seq)
	}
}

func TestStart_RejectedWhenRunning(t *testing.T) {
	e := newEngine()
	g := newGame(t, e, 1)
	doOK(t, e, g, engine.Action{Type: engine.ActionStart})

	if _, err := e.Do(g, engine.Action{Type: engine.ActionStart}); !errors.Is(err, engine.ErrBadPhase) {
		t.Errorf("second start error = %v, want ErrBadPhase", err)
	}
}

func TestState_QueryDoesNotChangeState(t *testing.T) {
	e := newEngine()
	g := newGame(t, e, 1)
	doOK(t, e, g, engine.Action{Type: engine.ActionStart})

	seq := g.Seq
	events := doOK(t, e, g, engine.Action{Type: engine.ActionState, Viewer: "p-2", SinceSeq: 0})

	if g.Seq != seq {
		t.Errorf("seq = %d, want %d (state 查询不改变状态)", g.Seq, seq)
	}
	if len(events) != 0 {
		t.Errorf("state 查询产生了事件: %v", eventTypes(events))
	}
}

func TestDo_Errors(t *testing.T) {
	e := newEngine()

	t.Run("not_your_turn", func(t *testing.T) {
		g := newGame(t, e, 1)
		doOK(t, e, g, engine.Action{Type: engine.ActionStart})

		seq, events := g.Seq, len(g.Events)
		_, err := e.Do(g, engine.Action{Type: engine.ActionMove, From: otherPlayer(g), MoveMode: engine.MoveDice})
		if !errors.Is(err, engine.ErrNotYourTurn) {
			t.Fatalf("error = %v, want ErrNotYourTurn", err)
		}
		if g.Seq != seq || len(g.Events) != events {
			t.Errorf("校验失败改变了状态: seq %d→%d, events %d→%d", seq, g.Seq, events, len(g.Events))
		}
	})

	t.Run("pass_in_move_step", func(t *testing.T) {
		g := startQuiet(t, e, 1)

		if _, err := e.Do(g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player}); !errors.Is(err, engine.ErrIllegalAction) {
			t.Errorf("error = %v, want ErrIllegalAction", err)
		}
	})

	t.Run("respond_without_pending", func(t *testing.T) {
		g := startQuiet(t, e, 1)

		_, err := e.Do(g, engine.Action{Type: engine.ActionRespond, From: g.Turn.Player, PromptID: "pr-1", Value: model.OptionValue{Str: "obey"}})
		if !errors.Is(err, engine.ErrNoPending) {
			t.Errorf("error = %v, want ErrNoPending", err)
		}
	})

	t.Run("game_finished", func(t *testing.T) {
		g := newGame(t, e, 1)
		doOK(t, e, g, engine.Action{Type: engine.ActionStart})
		g.Phase = model.PhaseFinished

		_, err := e.Do(g, engine.Action{Type: engine.ActionMove, From: g.Turn.Player, MoveMode: engine.MoveDice})
		if !errors.Is(err, engine.ErrGameFinished) {
			t.Errorf("error = %v, want ErrGameFinished", err)
		}
	})

	t.Run("unknown_action", func(t *testing.T) {
		g := startQuiet(t, e, 1)

		_, err := e.Do(g, engine.Action{Type: "teleport", From: g.Turn.Player})
		if !errors.Is(err, engine.ErrIllegalAction) {
			t.Errorf("error = %v, want ErrIllegalAction", err)
		}
	})

	t.Run("nil_game", func(t *testing.T) {
		if _, err := e.Do(nil, engine.Action{Type: engine.ActionState}); !errors.Is(err, engine.ErrIllegalAction) {
			t.Errorf("error = %v, want ErrIllegalAction", err)
		}
	})

	t.Run("reserved_abort", func(t *testing.T) {
		g := newGame(t, e, 1)

		if _, err := e.Do(g, engine.Action{Type: engine.ActionAbort, From: g.Players[0].ID}); !errors.Is(err, engine.ErrIllegalAction) {
			t.Errorf("error = %v, want ErrIllegalAction", err)
		}
	})

	t.Run("ability_not_owned", func(t *testing.T) {
		g := startQuiet(t, e, 1)

		turn := playerByID(g, g.Turn.Player)
		_ = turn
		_, err := e.Do(g, engine.Action{Type: engine.ActionAbility, From: g.Turn.Player, Ability: "not_a_real_ability"})
		if !errors.Is(err, engine.ErrIllegalAction) {
			t.Errorf("error = %v, want ErrIllegalAction", err)
		}
	})
}

// clearPending 把当前的待处理选择一律按最后一个选项处理（通常是「不使用 / 放弃」）。
//
// 用途：Phase 7 之后回合开始会出现能力询问，测试助手在推进步骤前先清掉它。
func clearPending(t *testing.T, e *engine.Engine, g *model.Game) {
	t.Helper()
	for guard := 0; g.Pending != nil; guard++ {
		if guard > 8 {
			t.Fatalf("pending prompts do not settle: %+v", g.Pending)
		}
		pending := g.Pending
		doOK(t, e, g, engine.Action{
			Type:     engine.ActionRespond,
			From:     pending.Player,
			PromptID: pending.ID,
			Value:    pending.Options[len(pending.Options)-1].Value,
		})
	}
}

// setSlot 直接把玩家放到指定场所格（测试专用：绕过掷骰构造确定性剧本）。
func setSlot(t *testing.T, g *model.Game, id string, slot int) {
	t.Helper()
	p := playerByID(g, id)
	if p == nil {
		t.Fatalf("player %q not found", id)
	}
	p.Slot = slot
}

// setDamage 直接设置玩家的伤害计数（测试专用）。
func setDamage(t *testing.T, g *model.Game, id string, damage int) {
	t.Helper()
	p := playerByID(g, id)
	if p == nil {
		t.Fatalf("player %q not found", id)
	}
	p.Damage = damage
}

// containsPlayer 报告 id 是否对局内的玩家。
func containsPlayer(g *model.Game, id string) bool {
	for _, p := range g.Players {
		if p.ID == id {
			return true
		}
	}
	return false
}

// otherPlayer 返回不是当前回合玩家的一个玩家 id。
func otherPlayer(g *model.Game) string {
	for _, p := range g.Players {
		if p.ID != g.Turn.Player {
			return p.ID
		}
	}
	return ""
}

// playerByID 返回对局内的玩家。
func playerByID(g *model.Game, id string) *model.Player {
	for _, p := range g.Players {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// notOwnedAbility 已并入测试：使用不存在的能力 id 即可验证「不拥有」分支。

// eventTypes 把事件列表压成类型切片，便于断言。
func eventTypes(events []model.Event) []model.EventType {
	types := make([]model.EventType, 0, len(events))
	for _, event := range events {
		types = append(types, event.Type)
	}
	return types
}
