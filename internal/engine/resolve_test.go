package engine_test

import (
	"errors"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// moveSetup 建立一局并走到「p-1 已掷骰移动」的场面，返回对局、引擎与本次移动产生的事件。
func moveSetup(t *testing.T, seed int64) (*engine.Engine, *model.Game, []model.Event) {
	t.Helper()
	e := newEngine()
	g := newGame(t, e, seed)
	doOK(t, e, g, engine.Action{Type: engine.ActionStart})
	clearPending(t, e, g)
	events := doOK(t, e, g, engine.Action{Type: engine.ActionMove, From: g.Turn.Player, MoveMode: engine.MoveDice})
	return e, g, events
}

// findSeedForChoosePlace 找一个会让骰目合计为 7（从而挂起 choose_place）的种子。
func findSeedForChoosePlace(t *testing.T) (*engine.Engine, *model.Game) {
	t.Helper()
	for seed := int64(1); seed <= 500; seed++ {
		e, g, _ := moveSetup(t, seed)
		if g.Pending != nil {
			return e, g
		}
	}
	t.Fatal("no seed produced a choose_place prompt within 500 seeds")
	return nil, nil
}

// findSeedForPlainMove 找一个不挂起选择（骰目合计不为 7）的种子。
func findSeedForPlainMove(t *testing.T) (*engine.Engine, *model.Game, []model.Event) {
	t.Helper()
	for seed := int64(1); seed <= 500; seed++ {
		e, g, events := moveSetup(t, seed)
		if g.Pending == nil {
			return e, g, events
		}
	}
	t.Fatal("no seed produced a plain move within 500 seeds")
	return nil, nil, nil
}

func TestAbilityBatchSettlesBeforeGameOver(t *testing.T) {
	e := newEngine()
	g := startQuiet(t, e, 7)
	owner := playerByID(g, g.Turn.Player)
	for _, p := range g.Players {
		switch p.Seat {
		case owner.Seat:
			p.Role = model.RoleUtsuho
		case (owner.Seat + 1) % 3:
			p.Role = model.RoleMarisa
		default:
			p.Role = model.RoleKaguya
		}
		p.Slot, p.Revealed, p.Damage = 0, true, e.Content().Roles[p.Role].HP-1
	}
	events := doOK(t, e, g, engine.Action{Type: engine.ActionAbility, From: owner.ID, Ability: content.AbilityUtsuhoMegaFlare, Params: map[string]string{"slot": "0"}})
	dead, finished := 0, 0
	for _, ev := range events {
		switch ev.Type {
		case model.EventDied:
			dead++
		case model.EventGameOver:
			if dead != 3 {
				t.Errorf("game ended after only %d deaths", dead)
			}
			finished++
		}
	}
	if finished != 1 || g.Result == nil || g.Result.Reason != model.ReasonJikiAllDead ||
		len(g.Result.Winners) != 1 || g.Result.Winners[0].Player != owner.ID {
		t.Fatalf("unexpected simultaneous outcome: %+v, ends=%d", g.Result, finished)
	}
}

func TestHardModeAllDeadWithJikiReserved(t *testing.T) {
	for _, tc := range []struct {
		name   string
		roles  []string
		reason string
	}{
		{"no_eligible_winner", []string{model.RoleKaguya, model.RoleKomachi}, model.ReasonNoSurvivors},
		{"third_bystander", []string{model.RoleKaguya, model.RoleKomachi, model.RoleCirno}, model.ReasonYajiumaDeaths},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEngine()
			g := startGame(t, e, 7, len(tc.roles)+1, model.Ruleset{Mode: model.ModeHard, Abilities: true})
			clearPending(t, e, g)
			owner := g.Turn.Player
			forceRole(g, owner, model.RoleUtsuho)
			for i, other := range otherPlayers(g, owner) {
				forceRole(g, other, tc.roles[i])
			}
			for _, p := range g.Players {
				p.Slot, p.Revealed, p.Damage = 0, true, e.Content().Roles[p.Role].HP-1
			}
			events := doOK(t, e, g, engine.Action{Type: engine.ActionAbility, From: owner, Ability: content.AbilityUtsuhoMegaFlare, Params: map[string]string{"slot": "0"}})
			assertEventCount(t, events, model.EventDied, len(g.Players))
			assertEventCount(t, events, model.EventGameOver, 1)
			if g.Phase != model.PhaseFinished || g.Result == nil || g.Result.Reason != tc.reason {
				t.Fatalf("phase=%s result=%+v", g.Phase, g.Result)
			}
			if tc.reason == model.ReasonNoSurvivors {
				if len(g.Result.Winners) != 0 {
					t.Fatalf("invented winner: %+v", g.Result)
				}
			} else if len(g.Result.Winners) != 1 || g.Result.Winners[0].Player != owner {
				t.Fatalf("missing boss winner: %+v", g.Result)
			}
		})
	}
}

func TestMove_DiceMove(t *testing.T) {
	_, g, events := findSeedForPlainMove(t)
	seqBefore := g.Seq - 1 // findSeedForPlainMove 已完成移动，这里只校验「一次移动一个版本号」

	if g.Turn.Step != model.StepArea {
		t.Errorf("step = %q, want %q", g.Turn.Step, model.StepArea)
	}
	if g.Seq != seqBefore+1 {
		t.Errorf("seq = %d, want %d (一次移动只推进一个版本号)", g.Seq, seqBefore+1)
	}
	if len(g.Stack) != 1 || g.Stack[0].Kind != model.FrameTurn {
		t.Errorf("stack = %+v, want a single turn frame", g.Stack)
	}

	moveEvent, ok := findEvent(events, model.EventMove)
	if !ok {
		t.Fatalf("no move event in %v", eventTypes(events))
	}
	if moveEvent.Data.D4 == 0 || moveEvent.Data.D6 == 0 {
		t.Errorf("dice = %d/%d, want both recorded (R-3)", moveEvent.Data.D4, moveEvent.Data.D6)
	}
	if moveEvent.Data.Sum != moveEvent.Data.D4+moveEvent.Data.D6 {
		t.Errorf("sum = %d, want %d", moveEvent.Data.Sum, moveEvent.Data.D4+moveEvent.Data.D6)
	}

	p := playerByID(g, g.Turn.Player)
	slot, ok := g.Board.DiceMap[moveEvent.Data.Sum]
	if !ok {
		t.Fatalf("dice sum %d is not mapped on the board", moveEvent.Data.Sum)
	}
	if p.Slot != slot {
		t.Errorf("player slot = %d, want %d", p.Slot, slot)
	}
	if moveEvent.Data.ToSlot == nil || *moveEvent.Data.ToSlot != slot {
		t.Errorf("event to_slot = %v, want %d", moveEvent.Data.ToSlot, slot)
	}
	// 移动必须离开当前场所：掷回原场所的那次会被重掷掉，所以 move 事件的 from/to 不能相同。
	if moveEvent.Data.FromSlot != nil && *moveEvent.Data.FromSlot == slot {
		t.Errorf("move stayed in place (from=%v to=%d)：应当重掷而不是原地", moveEvent.Data.FromSlot, slot)
	}
}

func TestMove_ChoosePlacePrompt(t *testing.T) {
	e, g := findSeedForChoosePlace(t)
	seqBeforeRespond := g.Seq
	rngBeforeRespond := g.RNG
	rolled := lastEventOf(g.Events, model.EventDiceRolled)
	if rolled == nil || rolled.Seq != g.Seq || rolled.Data.Sum != 7 ||
		rolled.Data.Player != g.Turn.Player || rolled.Data.Cause != model.CauseMove {
		t.Fatalf("seven must already be public before choosing: %+v", rolled)
	}

	pending := g.Pending
	if pending.Kind != model.PromptChoosePlace {
		t.Fatalf("pending kind = %q, want %q", pending.Kind, model.PromptChoosePlace)
	}
	if pending.Player != g.Turn.Player {
		t.Errorf("pending player = %q, want %q", pending.Player, g.Turn.Player)
	}
	if pending.Context.D4+pending.Context.D6 != 7 {
		t.Errorf("prompt dice = %d/%d, want sum 7", pending.Context.D4, pending.Context.D6)
	}
	if len(pending.Options) != wantOptionCount(g, pending) {
		t.Fatalf("options = %v, want %d entries", pending.Options, wantOptionCount(g, pending))
	}
	for _, option := range pending.Options {
		if option.Value.Int == nil {
			t.Fatalf("option %+v has no int value", option)
		}
		if pending.Context.Slot != nil && *option.Value.Int == *pending.Context.Slot {
			t.Errorf("option %d is the current slot %d, but 掷出 7 点时不可原地", *option.Value.Int, *pending.Context.Slot)
		}
	}

	// 「手压两帧 + 一次 Pending」：回合帧 + 移动帧仍在栈上，等待玩家回应。
	if len(g.Stack) != 2 {
		t.Fatalf("stack = %+v, want the turn frame plus the move frame", g.Stack)
	}
	if g.Stack[1].Kind != model.FrameMove || g.Stack[1].Stage != "prompt" {
		t.Errorf("top frame = %+v, want move frame waiting for the prompt", g.Stack[1])
	}
	// 注意：这里不断言绝对 seq —— 开局落位若掷出 7 会先消耗一次询问与版本号，
	// 「一次移动只推进一个版本号」由 TestMove_PlainMove 用相对断言覆盖。

	// respond 之后栈继续走空，步骤推进到 area。
	chosen := *pending.Options[0].Value.Int
	events := doOK(t, e, g, engine.Action{
		Type:     engine.ActionRespond,
		From:     pending.Player,
		PromptID: pending.ID,
		Value:    pending.Options[0].Value,
	})
	if g.RNG != rngBeforeRespond {
		t.Errorf("choosing a destination consumed RNG: before=%+v after=%+v", rngBeforeRespond, g.RNG)
	}
	assertEventCount(t, events, model.EventDiceRolled, 0)

	if g.Pending != nil {
		t.Errorf("pending = %+v, want nil after respond", g.Pending)
	}
	if g.Seq != seqBeforeRespond+1 {
		t.Errorf("seq = %d, want %d（回应选点只推进一个版本号）", g.Seq, seqBeforeRespond+1)
	}
	if g.Turn.Step != model.StepArea {
		t.Errorf("step = %q, want %q", g.Turn.Step, model.StepArea)
	}
	if len(g.Stack) != 1 || g.Stack[0].Kind != model.FrameTurn {
		t.Errorf("stack = %+v, want only the turn frame", g.Stack)
	}
	if got := playerByID(g, g.Turn.Player).Slot; got != chosen {
		t.Errorf("player slot = %d, want %d", got, chosen)
	}
	moveEvent, ok := findEvent(events, model.EventMove)
	if !ok {
		t.Fatalf("no move event in %v", eventTypes(events))
	}
	if moveEvent.Data.ToSlot == nil || *moveEvent.Data.ToSlot != chosen {
		t.Errorf("move to_slot = %v, want %d", moveEvent.Data.ToSlot, chosen)
	}
	if moveEvent.Seq != g.Seq {
		t.Errorf("move event seq = %d, want %d（事件与状态共享版本号）", moveEvent.Seq, g.Seq)
	}
}

func TestRespond_Errors(t *testing.T) {
	e, g := findSeedForChoosePlace(t)
	pending := g.Pending

	tests := []struct {
		name   string
		action engine.Action
		want   error
	}{
		{
			name:   "wrong_prompt",
			action: engine.Action{Type: engine.ActionRespond, From: pending.Player, PromptID: "pr-99", Value: pending.Options[0].Value},
			want:   engine.ErrWrongPrompt,
		},
		{
			name:   "invalid_option",
			action: engine.Action{Type: engine.ActionRespond, From: pending.Player, PromptID: pending.ID, Value: model.OptionValue{Str: "nope"}},
			want:   engine.ErrInvalidOption,
		},
		{
			name:   "not_the_prompt_owner",
			action: engine.Action{Type: engine.ActionRespond, From: otherPlayer(g), PromptID: pending.ID, Value: pending.Options[0].Value},
			want:   engine.ErrNotYourTurn,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seq := g.Seq
			if _, err := e.Do(g, tt.action); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if g.Seq != seq || g.Pending == nil {
				t.Errorf("失败的回应改变了状态: seq %d→%d, pending %v", seq, g.Seq, g.Pending)
			}
		})
	}

	// pass 在不可放弃的选择上非法。
	if _, err := e.Do(g, engine.Action{Type: engine.ActionPass, From: pending.Player}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Errorf("pass error = %v, want ErrIllegalAction", err)
	}
}

func TestTurn_PassAdvancesAndNextPlayer(t *testing.T) {
	e, g, _ := findSeedForPlainMove(t)
	turn := g.Turn.Player
	round := g.Round

	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: turn})
	if g.Turn.Step != model.StepAttack {
		t.Fatalf("step = %q, want %q", g.Turn.Step, model.StepAttack)
	}

	events := doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: turn})
	if g.Turn.Player == turn {
		t.Errorf("turn player = %q, want the next player", g.Turn.Player)
	}
	if g.Turn.Step != model.StepMove {
		t.Errorf("step = %q, want %q", g.Turn.Step, model.StepMove)
	}
	// 轮次只在「走完一圈」时 +1：下一位座号比当前大 ⇒ 同轮；否则说明刚好跨轮。
	wantRound := round
	if seatOf(g, g.Turn.Player) <= seatOf(g, turn) {
		wantRound = round + 1
	}
	if g.Round != wantRound {
		t.Errorf("round = %d, want %d（turn %q → %q）", g.Round, wantRound, turn, g.Turn.Player)
	}
	if len(g.Stack) != 1 || g.Stack[0].Kind != model.FrameTurn {
		t.Errorf("stack = %+v, want a single turn frame", g.Stack)
	}

	// 回合切换事件：turn_ended 与下一位玩家的 turn_started。
	for _, want := range []model.EventType{model.EventTurnEnded, model.EventTurnStarted} {
		if _, ok := findEvent(events, want); !ok {
			t.Errorf("missing %q in %v", want, eventTypes(events))
		}
	}
}

func TestTurn_RoundAdvancesAfterLastSeat(t *testing.T) {
	e := newEngine()
	g := newGame(t, e, 2024)
	doOK(t, e, g, engine.Action{Type: engine.ActionStart})
	clearPending(t, e, g)
	first := g.Turn.Player

	// 依次走完 3 名玩家的回合（每回合：移动 → pass → pass）。
	for i := 0; i < 3; i++ {
		clearPending(t, e, g) // 下一位是角色能力在回合开始询问的话，先拒绝掉
		if g.Turn.Step != model.StepMove {
			t.Fatalf("round %d: step = %q, want move", i, g.Turn.Step)
		}
		playMove(t, e, g)
		doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
		doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
	}

	if g.Turn.Player != first {
		t.Errorf("turn player = %q, want %q (走完一圈回到先手)", g.Turn.Player, first)
	}
	if g.Round != 2 {
		t.Errorf("round = %d, want 2 (走完一圈后轮次 +1)", g.Round)
	}
}

func TestMove_ChoosePlaceExcludesCurrentSlot(t *testing.T) {
	// 连走若干回合，直到出现「已落位的玩家掷出 7」的局面：此时目的地必须排除当前场所。
	for seed := int64(1); seed <= 200; seed++ {
		e := newEngine()
		g := newGame(t, e, seed)
		doOK(t, e, g, engine.Action{Type: engine.ActionStart})

		for turn := 0; turn < 12; turn++ {
			pending := playMove(t, e, g)
			if pending != nil && pending.Context.Slot != nil && *pending.Context.Slot >= 0 {
				for _, option := range pending.Options {
					if option.Value.Int != nil && *option.Value.Int == *pending.Context.Slot {
						t.Fatalf("seed %d: 选项包含当前场所 %d，但掷出 7 点时不可原地", seed, *pending.Context.Slot)
					}
				}
				if len(pending.Options) != len(g.Board.Places)-1 {
					t.Fatalf("seed %d: options = %d, want %d", seed, len(pending.Options), len(g.Board.Places)-1)
				}
				return
			}
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
		}
	}
	t.Fatal("no turn produced a choose_place prompt for a placed player within 200 seeds")
}

// playMove 执行当前玩家的移动步骤，返回掷出 7 点时挂起的选择（没有则 nil），并清掉它。
func playMove(t *testing.T, e *engine.Engine, g *model.Game) *model.Pending {
	t.Helper()
	clearPending(t, e, g)
	doOK(t, e, g, engine.Action{Type: engine.ActionMove, From: g.Turn.Player, MoveMode: engine.MoveDice})

	pending := g.Pending
	if pending == nil {
		return nil
	}
	doOK(t, e, g, engine.Action{
		Type:     engine.ActionRespond,
		From:     pending.Player,
		PromptID: pending.ID,
		Value:    pending.Options[0].Value,
	})
	return pending
}

// wantOptionCount 给「骰目 7 的目的地选项数」：玩家尚未落位时 6 个场所都可选，否则排除当前格。
func wantOptionCount(g *model.Game, pending *model.Pending) int {
	count := len(g.Board.Places)
	if pending.Context.Slot != nil && *pending.Context.Slot >= 0 {
		count--
	}
	return count
}

// findEvent 在事件列表中查找给定类型之一。
func findEvent(events []model.Event, types ...model.EventType) (model.Event, bool) {
	for _, event := range events {
		for _, want := range types {
			if event.Type == want {
				return event, true
			}
		}
	}
	return model.Event{}, false
}

// seatOf 返回玩家座位号；玩家不存在时返回 -1。
func seatOf(g *model.Game, playerID string) int {
	if p := playerByID(g, playerID); p != nil {
		return p.Seat
	}
	return -1
}
