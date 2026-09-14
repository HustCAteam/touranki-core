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
		GameID:       "g-1",
		Players:      players,
		Ruleset:      model.Ruleset{Mode: model.ModeNormal, Abilities: true},
		Seed:         seed,
		SeedProvided: true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := e.Do(g, engine.Action{Type: engine.ActionStart}); err != nil {
		t.Fatalf("start: %v", err)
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
			want: model.OptionValue{Int: model.Ptr(3)},
		},
		{
			name: "string",
			raw:  `{"protocol":1,"request_id":"r","game_id":"g","from":"p-1","action":{"type":"respond","prompt_id":"pr-1","value":"obey"}}`,
			want: model.OptionValue{Str: "obey"},
		},
		{
			name: "bool",
			raw:  `{"protocol":1,"request_id":"r","game_id":"g","from":"p-1","action":{"type":"respond","prompt_id":"pr-1","value":true}}`,
			want: model.OptionValue{Bool: model.Ptr(true)},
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

func TestView_Spectator(t *testing.T) {
	g, set := buildGame(t, 999)
	privateSeen := false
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
				privateSeen = true
			}
		}
		if !privateSeen {
			t.Error("a player viewer must receive private events (Server filters by `to`)")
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

	t.Run("since_seq", func(t *testing.T) {
		_, _, events := proto.Build(g, set, proto.ViewOptions{SinceSeq: g.Events[0].Seq})
		for _, event := range events {
			if event.Seq <= g.Events[0].Seq {
				t.Errorf("event seq %d must be filtered out", event.Seq)
			}
		}
	})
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
			{Value: model.OptionValue{Bool: model.Ptr(true)}, Label: "使用"},
			{Value: model.OptionValue{Dice: &model.DiceChoice{Die: "d6", Face: 4}}, Label: "改六面骰为 4"},
		},
		Context: model.PromptContext{Card: &model.CardRef{ID: "kleinji-07", Text: "..."}},
	}

	built := proto.BuildPending(pending)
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

	if proto.BuildPending(nil) != nil {
		t.Error("BuildPending(nil) must be nil")
	}
}
