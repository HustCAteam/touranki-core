package proto_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
	"touranki-core/internal/rng"
)

// buildGame 建立一局 3 人对局并开始，返回对局与内容集合。
func buildGame(t *testing.T, seed int64) (*model.Game, *content.Set) {
	t.Helper()
	set := content.Default()
	e := engine.New(engine.Options{Content: set, Logger: zap.NewNop()})

	players := []engine.PlayerSpec{
		{ID: "p-1", Name: "A", Seat: 0},
		{ID: "p-2", Name: "B", Seat: 1},
		{ID: "p-3", Name: "C", Seat: 2},
	}
	g, err := e.Create(engine.CreateSpec{
		GameID:  "g-1",
		Players: players,
		Ruleset: model.Ruleset{Mode: model.ModeNormal, Abilities: true},
		RNG:     rng.New(seed).State(),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := e.Do(g, engine.Action{Type: engine.ActionStart}); err != nil {
		t.Fatalf("start: %v", err)
	}
	// 开局落位帧：掷出 7 的玩家需要自己选起始场所，测试里一律选第一个选项。
	for guard := 0; guard < 32 && g.Pending != nil && g.Pending.Kind == model.PromptChoosePlace; guard++ {
		if _, err := e.Do(g, engine.Action{
			Type: engine.ActionRespond, From: g.Pending.Player,
			PromptID: g.Pending.ID, Value: g.Pending.Options[0].Value,
		}); err != nil {
			t.Fatalf("settle placement: %v", err)
		}
	}
	return g, set
}

func TestDecode_EnvelopeValidation(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{name: "invalid_json", raw: `{`},
		{name: "old_protocol", raw: `{"protocol":0,"request_id":"r-1","game_id":"g-1","action":{"type":"state"}}`},
		{name: "missing_request_id", raw: `{"protocol":1,"game_id":"g-1","action":{"type":"state"}}`},
		{name: "missing_game_id", raw: `{"protocol":1,"request_id":"r-1","action":{"type":"state"}}`},
		{name: "missing_action", raw: `{"protocol":1,"request_id":"r-1","game_id":"g-1"}`},
		{name: "unknown_action", raw: `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"teleport"}}`},
		{name: "move_without_from", raw: `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"move","mode":"dice"}}`},
		{name: "unknown_move_mode", raw: `{"protocol":1,"request_id":"r-1","game_id":"g-1","from":"p-1","action":{"type":"move","mode":"fly"}}`},
		{name: "adjacent_without_slot", raw: `{"protocol":1,"request_id":"r-1","game_id":"g-1","from":"p-1","action":{"type":"move","mode":"adjacent"}}`},
		{name: "attack_without_targets", raw: `{"protocol":1,"request_id":"r-1","game_id":"g-1","from":"p-1","action":{"type":"attack"}}`},
		{name: "respond_without_value", raw: `{"protocol":1,"request_id":"r-1","game_id":"g-1","from":"p-1","action":{"type":"respond","prompt_id":"pr-1"}}`},
		{name: "create_without_players", raw: `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"create"}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := proto.Decode([]byte(tt.raw)); !errors.Is(err, proto.BadRequest) {
				t.Errorf("Decode error = %v, want BadRequest", err)
			}
		})
	}
}

func TestDecode_ValueTypes(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want model.OptionValue
	}{
		{
			name: "int",
			raw:  `{"protocol":1,"request_id":"r","game_id":"g","from":"p-1","action":{"type":"respond","prompt_id":"pr-1","value":3}}`,
			want: model.OptionValue{Int: new(3)},
		},
		{
			name: "string",
			raw:  `{"protocol":1,"request_id":"r","game_id":"g","from":"p-1","action":{"type":"respond","prompt_id":"pr-1","value":"obey"}}`,
			want: model.OptionValue{Str: "obey"},
		},
		{
			name: "bool",
			raw:  `{"protocol":1,"request_id":"r","game_id":"g","from":"p-1","action":{"type":"respond","prompt_id":"pr-1","value":true}}`,
			want: model.OptionValue{Bool: new(true)},
		},
		{
			name: "dice_object",
			raw:  `{"protocol":1,"request_id":"r","game_id":"g","from":"p-1","action":{"type":"respond","prompt_id":"pr-1","value":{"die":"d4","face":3}}}`,
			want: model.OptionValue{Dice: &model.DiceChoice{Die: "d4", Face: 3}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decoded, err := proto.Decode([]byte(tt.raw))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if !decoded.HasValue {
				t.Fatal("HasValue = false, want true")
			}
			if !reflect.DeepEqual(decoded.Option, tt.want) {
				t.Errorf("value = %+v, want %+v", decoded.Option, tt.want)
			}
		})
	}
}

func TestView_Privacy(t *testing.T) {
	g, set := buildGame(t, 12345)
	g.Players[0].Revealed = true

	state, views, _ := proto.Build(g, set, proto.ViewOptions{})

	if len(views) != len(g.Players) {
		t.Fatalf("views = %d, want %d", len(views), len(g.Players))
	}
	for _, p := range g.Players {
		view, ok := views[p.ID]
		if !ok {
			t.Fatalf("view for %q missing", p.ID)
		}
		if view.Private.RoleCard == nil {
			t.Errorf("player %q has no role card", p.ID)
		}
		if view.Private.RoleCard.ID != p.Role {
			t.Errorf("player %q role card = %q, want %q", p.ID, view.Private.RoleCard.ID, p.Role)
		}
		if view.Private.RoleCard.WinCondition == "" {
			t.Errorf("player %q has no win condition text", p.ID)
		}
		if len(view.Private.Abilities) == 0 {
			t.Errorf("player %q has no ability list", p.ID)
		}
	}

	// 公开状态里：只有已公开的玩家带 role，其他玩家不带。
	for _, p := range state.Players {
		switch p.ID {
		case "p-1":
			if p.Role == nil || p.HP == nil {
				t.Errorf("revealed player p-1 must expose role and hp")
			}
		default:
			if p.Role != nil || p.HP != nil {
				t.Errorf("player %q must not expose role/hp before reveal", p.ID)
			}
		}
	}
}

func TestView_KleinJudgmentPrivacy(t *testing.T) {
	g, set := buildGame(t, 12345)
	judgment := model.KleinJudgment{Seq: g.Seq, Giver: "p-1", Receiver: "p-2", Declaration: "nothing"}
	for i, direction := range []string{model.KleinDirectionDrawn, model.KleinDirectionReceived} {
		g.Players[i].KleinMemory = []model.KleinRecord{
			{Seq: 1, Direction: direction, CardID: "kleinji_a1", Text: "private card text", Judgment: &judgment},
			{Seq: 2, Direction: direction, CardID: "kleinji_a2", Text: "seen only", Held: direction == model.KleinDirectionDrawn},
		}
	}
	want := proto.KleinJudgment{Seq: judgment.Seq, Giver: "p-1", Receiver: "p-2", Declaration: "nothing"}
	for _, viewer := range []string{"", "p-1", "p-2", "p-3", "spectator"} {
		t.Run("viewer="+viewer, func(t *testing.T) {
			state, views, _ := proto.Build(g, set, proto.ViewOptions{Viewer: viewer})
			for id, view := range views {
				if viewer != "" && id != viewer {
					t.Fatalf("viewer %s received another player's view %s", viewer, id)
				}
				memory := view.Private.KleinMemory
				if id == "p-3" {
					if len(memory) != 0 {
						t.Errorf("third party received private memory: %+v", memory)
					}
					continue
				}
				if len(memory) != 2 || memory[0].Judgment == nil || *memory[0].Judgment != want {
					t.Fatalf("%s memory = %+v, want private declaration %+v", id, memory, want)
				}
				if memory[1].Judgment != nil {
					t.Error("seen-only entry acquired a declaration")
				}
				encoded, err := json.Marshal(memory)
				if err != nil {
					t.Fatal(err)
				}
				if id == "p-1" {
					if memory[0].Held == nil || *memory[0].Held || memory[1].Held == nil || !*memory[1].Held ||
						!strings.Contains(string(encoded), `"held":false`) || !strings.Contains(string(encoded), `"held":true`) {
						t.Fatalf("drawn occurrences must explicitly distinguish held and consumed: %s", encoded)
					}
					*memory[1].Held = false
					if !g.Players[0].KleinMemory[1].Held {
						t.Error("view mutation changed stored held status")
					}
				} else if strings.Contains(string(encoded), `"held"`) {
					t.Errorf("received records are not held cards: %s", encoded)
				}
				memory[0].Judgment.Declaration = "obey"
				if judgment.Declaration != "nothing" {
					t.Error("view mutation changed the stored declaration")
				}
			}
			if viewer == "spectator" && len(views) != 0 {
				t.Error("spectator received private views")
			}
			if viewer != "" && viewer != "spectator" {
				if _, ok := views[viewer]; !ok {
					t.Fatalf("missing viewer %s", viewer)
				}
			}
			public, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(public), "klein_memory") || strings.Contains(string(public), "private card text") || strings.Contains(string(public), "judgment") || strings.Contains(string(public), `"held"`) {
				t.Errorf("public state leaked private memory: %s", public)
			}
		})
	}
}

func TestView_FinishedGameRevealsEveryRole(t *testing.T) {
	g, set := buildGame(t, 54321)
	for _, player := range g.Players {
		player.Revealed = false
	}
	g.Phase = model.PhaseFinished

	state, _, _ := proto.Build(g, set, proto.ViewOptions{})
	if len(state.Players) != len(g.Players) {
		t.Fatalf("players = %d, want %d", len(state.Players), len(g.Players))
	}
	for _, player := range state.Players {
		if !player.Revealed || player.Role == nil || player.HP == nil {
			t.Errorf("finished player %q = %+v, want revealed role and hp", player.ID, player)
		}
	}
}

func TestView_Spectator(t *testing.T) {
	g, set := buildGame(t, 999)
	g.Events = append(g.Events, model.Event{
		Seq:        g.Seq,
		Type:       model.EventKleinDrawn,
		Visibility: model.VisibilityPrivate,
		To:         []string{"p-1"},
		Data:       model.EventData{Player: "p-1"},
	})

	t.Run("player_viewer", func(t *testing.T) {
		_, views, events := proto.Build(g, set, proto.ViewOptions{Viewer: "p-2"})
		if len(views) != 1 {
			t.Fatalf("views = %d, want only the viewer", len(views))
		}
		if _, ok := views["p-2"]; !ok {
			t.Error("viewer p-2 missing")
		}
		for _, event := range events {
			if event.Visibility == string(model.VisibilityPrivate) {
				t.Errorf("player viewer must not see others' private events: %s to %v", event.Type, event.To)
			}
		}
	})

	t.Run("spectator", func(t *testing.T) {
		_, views, events := proto.Build(g, set, proto.ViewOptions{Viewer: "p-9"})
		if len(views) != 0 {
			t.Errorf("spectator views = %d, want 0", len(views))
		}
		for _, event := range events {
			if event.Visibility == string(model.VisibilityPrivate) {
				t.Error("spectator must not receive private events")
			}
		}
	})

	t.Run("broadcast", func(t *testing.T) {
		_, _, events := proto.Build(g, set, proto.ViewOptions{})
		seen := false
		for _, event := range events {
			if event.Visibility == string(model.VisibilityPrivate) {
				seen = true
			}
		}
		if !seen {
			t.Error("broadcast mode must include private events (Server filters by `to`)")
		}
	})

	t.Run("since_seq", func(t *testing.T) {
		_, _, events := proto.Build(g, set, proto.ViewOptions{SinceSeq: g.Events[0].Seq})
		for _, event := range events {
			if event.Seq <= g.Events[0].Seq {
				t.Errorf("event seq %d must be filtered out", event.Seq)
			}
		}
	})
}

// TestView_PlayerViewerPrivateEvents 验证玩家视角的事件过滤（docs/engine.md）：
// 只能看到公开事件与 to 含自己的私有事件，他人的命莲寺卡面不得泄漏。
func TestView_PlayerViewerPrivateEvents(t *testing.T) {
	g, set := buildGame(t, 777)
	g.Events = append(g.Events,
		model.Event{
			Seq:        g.Seq,
			Type:       model.EventKleinDrawn,
			Visibility: model.VisibilityPrivate,
			To:         []string{"p-1"},
			Data:       model.EventData{Player: "p-1"},
		},
		model.Event{
			Seq:        g.Seq,
			Type:       model.EventKleinGiven,
			Visibility: model.VisibilityPrivate,
			To:         []string{"p-1", "p-2"},
			Data:       model.EventData{Player: "p-1"},
		},
	)

	_, _, events := proto.Build(g, set, proto.ViewOptions{Viewer: "p-2"})
	for _, event := range events {
		if event.Visibility != string(model.VisibilityPrivate) {
			continue
		}
		allowed := false
		for _, to := range event.To {
			if to == "p-2" {
				allowed = true
			}
		}
		if !allowed {
			t.Errorf("p-2 must not see private event %s to %v", event.Type, event.To)
		}
	}
	if len(events) == 0 {
		t.Fatal("viewer must still see public events")
	}
}

// TestView_AbilityUsable 验证 abilities[].usable 的时机窗口（docs/engine.md）。
func TestView_AbilityUsable(t *testing.T) {
	g, set := buildGame(t, 321)
	p := g.Players[0]
	g.Turn.Player = p.ID
	for _, tt := range []struct {
		name, role, ability       string
		step                      model.Step
		revealed, enabled, usable bool
	}{
		{"marisa_turn_start", model.RoleMarisa, content.AbilityMarisaMasterSpark, model.StepTurnStart, true, true, true},
		{"marisa_after_start", model.RoleMarisa, content.AbilityMarisaMasterSpark, model.StepMove, true, true, false},
		{"marisa_hidden", model.RoleMarisa, content.AbilityMarisaMasterSpark, model.StepTurnStart, false, true, false},
		{"nue_hidden", model.RoleNue, content.AbilityNueRyuujiBow, model.StepMove, false, true, false},
		{"nue_revealed", model.RoleNue, content.AbilityNueRyuujiBow, model.StepMove, true, true, true},
		{"nue_disabled", model.RoleNue, content.AbilityNueRyuujiBow, model.StepMove, true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p.Role, p.Revealed = tt.role, tt.revealed
			g.Turn.Step, g.Ruleset.Abilities = tt.step, tt.enabled
			_, views, _ := proto.Build(g, set, proto.ViewOptions{Viewer: p.ID})
			for _, ability := range views[p.ID].Private.Abilities {
				if ability.ID == tt.ability {
					if ability.Usable != tt.usable {
						t.Errorf("%s usable=%v, want %v", tt.ability, ability.Usable, tt.usable)
					}
					return
				}
			}
			t.Fatalf("missing private ability %s", tt.ability)
		})
	}
}

func TestView_DebugExposesTruth(t *testing.T) {
	g, set := buildGame(t, 555)
	state, _, _ := proto.Build(g, set, proto.ViewOptions{Debug: true})

	for _, p := range state.Players {
		if p.Role == nil || p.HP == nil {
			t.Errorf("debug state must expose role/hp for %q", p.ID)
		}
	}
}

func TestPending_ValueTypes(t *testing.T) {
	slot := 2
	pending := &model.Pending{
		ID:     "pr-7",
		Player: "p-1",
		Kind:   model.PromptChoosePlace,
		Text:   "选择目的地",
		Options: []model.Option{
			{Value: model.OptionValue{Int: &slot}, Label: "命莲寺"},
			{Value: model.OptionValue{Str: "obey"}, Label: "遵从"},
			{Value: model.OptionValue{Bool: new(true)}, Label: "使用"},
			{Value: model.OptionValue{Dice: &model.DiceChoice{Die: "d6", Face: 4}}, Label: "改六面骰为 4"},
		},
		Context: model.PromptContext{Card: &model.CardRef{ID: "kleinji-07", Text: "..."}},
	}

	built := proto.BuildPending(pending, "")
	if built == nil {
		t.Fatal("BuildPending returned nil")
	}
	if built.PromptID != "pr-7" || built.Player != "p-1" || built.Kind != proto.PromptChoosePlace {
		t.Errorf("pending = %+v, want the model values", built)
	}
	if built.PrivateInfo == nil || built.PrivateInfo.Card == nil {
		t.Fatal("private info card missing")
	}

	encoded, err := json.Marshal(built)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	text := string(encoded)
	for _, want := range []string{`"value":2`, `"value":"obey"`, `"value":true`, `"value":{"die":"d6","face":4}`} {
		if !strings.Contains(text, want) {
			t.Errorf("encoded pending %s missing %s", text, want)
		}
	}

	if proto.BuildPending(nil, "") != nil {
		t.Error("BuildPending(nil) must be nil")
	}
}

// TestPending_PrivateInfoVisibility 验证 pending.private_info 的视角过滤（docs/engine.md）：
// 仅 pending.player（或广播模式）可见，其他玩家视角与观战必须省略。
func TestPending_PrivateInfoVisibility(t *testing.T) {
	pending := &model.Pending{
		ID:        "pr-3",
		Player:    "p-1",
		Kind:      model.PromptKleinResolve,
		Text:      "命莲寺卡：请按卡片指示处理",
		Options:   []model.Option{{Value: model.OptionValue{Str: "obey"}, Label: "private option"}},
		AllowPass: true,
		Context: model.PromptContext{
			Params:  map[string]string{"secret": "internal"},
			Handler: "server-only",
			Reason:  "card_effect", Effect: "damage", Amount: 3, Player: "p-2", Targets: []string{"p-2", "p-3"}, AttackAll: true,
			Ability: "reimu_dream_seal",
			D4:      2,
			D6:      5,
			Card: &model.CardRef{
				ID:   "kleinji-07",
				Text: "你其实是『ボス』吧。受到 1 点伤害。",
			},
		},
	}
	tests := []struct {
		name   string
		viewer string
		want   bool
	}{
		{name: "owner", viewer: "p-1", want: true},
		{name: "other_player", viewer: "p-2", want: false},
		{name: "spectator", viewer: "p-9", want: false},
		{name: "broadcast", viewer: "", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			built := proto.BuildPending(pending, tt.viewer)
			if built == nil {
				t.Fatal("BuildPending returned nil")
			}
			if got := built.PrivateInfo != nil; got != tt.want {
				t.Errorf("viewer %q private_info = %v, want %v", tt.viewer, got, tt.want)
			}
			if got := built.Context != nil; got != tt.want {
				t.Errorf("viewer %q context = %v, want %v", tt.viewer, got, tt.want)
			}
			if tt.want {
				if built.Text == "" || len(built.Options) != 1 || !built.AllowPass || built.Context.Amount != 3 || !built.Context.AttackAll || len(built.Context.Targets) != 2 {
					t.Fatal("missing known prompt details")
				}
			} else if built.Text != "" || built.Options == nil || len(built.Options) != 0 || built.AllowPass {
				t.Fatal("disclosed another player's prompt")
			}
			raw, err := json.Marshal(built)
			if err != nil || strings.Contains(string(raw), "internal") || strings.Contains(string(raw), "server-only") {
				t.Fatal("private handler context leaked")
			}
			if tt.want && (built.Context.Ability != "reimu_dream_seal" || built.Context.D4 != 2 || built.Context.D6 != 5) {
				t.Errorf("context lacks the source ability and dice: %+v", built.Context)
			}
		})
	}
}

func TestPending_HeldBelongsToRespondersCard(t *testing.T) {
	for _, tt := range []struct {
		name     string
		kind     model.PromptKind
		fromHand bool
		held     bool
	}{
		{"held_target", model.PromptChoosePlayer, true, true},
		{"held_equipment", model.PromptYesNo, true, true},
		{"direct_equipment", model.PromptYesNo, false, false},
		{"received_from_hand", model.PromptKleinResolve, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pending := &model.Pending{
				ID: "pr-1", Player: "p-1", Kind: tt.kind,
				Context: model.PromptContext{
					Card:  &model.CardRef{ID: "kleinji_hourin_scripture"},
					Klein: &model.KleinContext{FromHand: tt.fromHand, DrawRecord: 3, ReceivedRecord: 5},
				},
			}
			for _, viewer := range []string{"p-1", "p-2", "p-9", ""} {
				raw, err := json.Marshal(proto.BuildPending(pending, viewer))
				if err != nil {
					t.Fatal(err)
				}
				var wire struct {
					PrivateInfo *struct {
						Held *bool `json:"held"`
					} `json:"private_info"`
				}
				if err := json.Unmarshal(raw, &wire); err != nil {
					t.Fatal(err)
				}
				if viewer == "p-1" || viewer == "" {
					if wire.PrivateInfo == nil || wire.PrivateInfo.Held == nil || *wire.PrivateInfo.Held != tt.held {
						t.Fatalf("responder held (including false) missing/wrong: %s", raw)
					}
				} else if wire.PrivateInfo != nil {
					t.Fatalf("private card ownership exposed to %s: %s", viewer, raw)
				}
				for _, internal := range []string{"from_hand", "draw_record", "received_record"} {
					if strings.Contains(string(raw), internal) {
						t.Fatalf("internal source %s exposed: %s", internal, raw)
					}
				}
			}
		})
	}
}
