package model_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/rng"
)

// miniGame 手工拼一个覆盖各类字段的对局，作为序列化 roundtrip 的固定数据。
func miniGame() *model.Game {
	slot0, slot2 := 0, 2
	return &model.Game{
		ID:      "g-1",
		Ruleset: model.Ruleset{Mode: model.ModeNormal, Abilities: true, RevealCondition: true},
		Phase:   model.PhaseRunning,
		Players: []*model.Player{
			{
				ID:        "p-1",
				Name:      "A",
				Seat:      0,
				Alive:     true,
				Role:      "reimu",
				Revealed:  true,
				Damage:    3,
				Slot:      0,
				Equipment: []string{"reaper_scythe"},
				KleinMemory: []model.KleinRecord{
					{
						Seq: 4, Direction: model.KleinDirectionDrawn, CardID: "kleinji-07", Text: "...",
						Judgment: &model.KleinJudgment{Seq: 5, Giver: "p-1", Receiver: "p-2", Declaration: "nothing"},
					},
					{Seq: 6, Direction: model.KleinDirectionDrawn, CardID: "kleinji-08", Held: true},
				},
				Kills:       []model.KillRecord{{Player: "p-3", Role: "cirno", HP: 9, Seq: 9}},
				AbilityUses: map[string]int{"reimu_dream_seal": 1},
			},
			{
				ID:        "p-2",
				Name:      "B",
				Seat:      1,
				Alive:     true,
				Role:      "yukari",
				Revealed:  false,
				Damage:    0,
				Slot:      2,
				Equipment: []string{},
			},
		},
		Board: model.Board{
			Places: [6]model.Place{
				{ID: "human_village", Name: "人类村落", Numbers: []int{3, 9}},
				{ID: "hakurei", Name: "博丽神社", Numbers: []int{2, 8}},
				{ID: "kleinji", Name: "命莲寺", Numbers: []int{4, 10}},
				{ID: "moriya", Name: "守矢神社", Numbers: []int{5, 11}},
				{ID: "eientei", Name: "永远亭", Numbers: []int{6, 12}},
				{ID: "magic_forest", Name: "魔法之森", Numbers: []int{1, 13}},
			},
			DiceMap: map[int]int{2: 1, 3: 0, 4: 2, 5: 3, 6: 4, 7: -1, 8: 1, 9: 0, 10: 2, 11: 3, 12: 4},
			Ranges:  [3][2]int{{0, 1}, {2, 3}, {4, 5}},
		},
		Decks: map[model.DeckID]*model.Deck{
			model.DeckHakurei: {ID: model.DeckHakurei, Cards: []string{"hakurei-01"}, Discard: []string{"hakurei-02"}},
			model.DeckMoriya:  {ID: model.DeckMoriya, Cards: []string{}, Discard: []string{}},
			model.DeckKleinji: {ID: model.DeckKleinji, Cards: []string{"kleinji-01"}, Discard: []string{}},
		},
		Turn: model.TurnState{Player: "p-1", Step: model.StepAttack, ExtraTurns: 1},
		Stack: []model.Frame{
			{Kind: model.FrameTurn, Player: "p-1"},
			{Kind: model.FrameMove, Player: "p-1", Stage: "choosing", Slot: &slot0},
		},
		Pending: &model.Pending{
			ID:     "pr-2",
			Player: "p-2",
			Kind:   model.PromptKleinResolve,
			Text:   "命莲寺卡：请按卡片指示处理",
			Options: []model.Option{
				{Value: model.OptionValue{Str: "obey"}, Label: "遵从指示"},
				{Value: model.OptionValue{Str: "nothing"}, Label: "宣言「什么都不会发生」"},
			},
			Context: model.PromptContext{
				Card:  &model.CardRef{ID: "kleinji-07", Text: "你其实是『ボス』吧。"},
				Klein: &model.KleinContext{FromHand: true, DrawRecord: 1, ReceivedRecord: 3},
			},
		},
		Events: []model.Event{
			{
				Seq:        1,
				Type:       model.EventMove,
				Visibility: model.VisibilityPublic,
				Data: model.EventData{
					Player:   "p-1",
					D4:       3,
					D6:       4,
					Sum:      7,
					FromSlot: &slot2,
					ToSlot:   &slot0,
				},
			},
			{
				Seq:        2,
				Type:       model.EventKleinDrawn,
				Visibility: model.VisibilityPrivate,
				To:         []string{"p-1"},
				Data: model.EventData{
					Direction: model.KleinDirectionDrawn,
					Card:      &model.CardRef{ID: "kleinji-07", Text: "你其实是『ボス』吧。"},
					Amount:    new(0),
					After:     new(0),
					Winners:   []model.Winner{{Player: "p-1", Camp: model.CampJiki}},
				},
			},
		},
		RNG:       rng.State{Seed: 12345, Calls: 7},
		Seq:       2,
		PromptSeq: 2,
		Round:     1,
		Result:    &model.Result{Reason: model.ReasonBossAllDead, Winners: []model.Winner{{Player: "p-1", Camp: model.CampJiki}}},
	}
}

func TestGame_JSONRoundTrip(t *testing.T) {
	original := miniGame()

	encoded, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal game: %v", err)
	}

	var decoded model.Game
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal game: %v", err)
	}

	if !reflect.DeepEqual(&decoded, original) {
		t.Fatalf("roundtrip mismatch:\n got %+v\nwant %+v", decoded, *original)
	}
}

func TestGame_JSONOmitEmpty(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*model.Game)
		absent  []string
		present []string
	}{
		{
			name:    "empty_optional_objects",
			mutate:  func(g *model.Game) { g.Result = nil; g.Pending = nil },
			absent:  []string{`"result"`, `"pending"`},
			present: []string{`"events"`, `"stack"`},
		},
		{
			name: "zero_slot_is_kept",
			mutate: func(g *model.Game) {
				g.Events[0].Data.ToSlot = new(0)
				g.Events[0].Data.FromSlot = nil
			},
			present: []string{`"to_slot":0`},
			absent:  []string{`"from_slot"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			game := miniGame()
			tt.mutate(game)

			encoded, err := json.Marshal(game)
			if err != nil {
				t.Fatalf("marshal game: %v", err)
			}
			text := string(encoded)

			for _, key := range tt.absent {
				if strings.Contains(text, key) {
					t.Errorf("expected %s to be omitted, got %s", key, text)
				}
			}
			for _, key := range tt.present {
				if !strings.Contains(text, key) {
					t.Errorf("expected %s to be present, got %s", key, text)
				}
			}
		})
	}
}

func TestGame_JSONRoundTripNilSlices(t *testing.T) {
	game := miniGame()
	game.Players[1].Equipment = nil
	game.Decks[model.DeckMoriya].Discard = nil

	encoded, err := json.Marshal(game)
	if err != nil {
		t.Fatalf("marshal game: %v", err)
	}
	var decoded model.Game
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal game: %v", err)
	}
	if !reflect.DeepEqual(&decoded, game) {
		t.Fatalf("nil slice roundtrip mismatch:\n got %+v\nwant %+v", decoded, *game)
	}
}

func TestRuleset_Normalize(t *testing.T) {
	tests := []struct {
		name string
		in   model.Ruleset
		want model.Ruleset
	}{
		{name: "empty_mode", in: model.Ruleset{}, want: model.Ruleset{Mode: model.ModeBasic}},
		{name: "keeps_normal", in: model.Ruleset{Mode: model.ModeNormal}, want: model.Ruleset{Mode: model.ModeNormal}},
		{
			name: "basic 关闭能力（docs/engine.md：基础规则无特殊能力）",
			in:   model.Ruleset{Mode: model.ModeBasic, Abilities: true},
			want: model.Ruleset{Mode: model.ModeBasic, Abilities: false},
		},
		{
			name: "normal 保留能力与其它选择规则",
			in:   model.Ruleset{Mode: model.ModeNormal, Abilities: true, ShortTime: true, HimeKomeAdjust: true},
			want: model.Ruleset{Mode: model.ModeNormal, Abilities: true, ShortTime: true, HimeKomeAdjust: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.in.Normalize(); got != tt.want {
				t.Errorf("Normalize() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestPlayer_AbilityUses(t *testing.T) {
	player := &model.Player{ID: "p-1"}

	if got := player.Uses("reimu_dream_seal"); got != 0 {
		t.Errorf("Uses on fresh player = %d, want 0", got)
	}
	if got := player.AddUse("reimu_dream_seal"); got != 1 {
		t.Errorf("first AddUse = %d, want 1", got)
	}
	if got := player.AddUse("reimu_dream_seal"); got != 2 {
		t.Errorf("second AddUse = %d, want 2", got)
	}
	if got := player.Uses("reimu_dream_seal"); got != 2 {
		t.Errorf("Uses = %d, want 2", got)
	}
	if got := player.Uses("marisa_master_spark"); got != 0 {
		t.Errorf("Uses of unused ability = %d, want 0", got)
	}
}

func TestPlayer_EquipmentAndKills(t *testing.T) {
	player := &model.Player{
		Equipment: []string{"reaper_scythe", "phoenix"},
		Kills:     []model.KillRecord{{Player: "p-3"}},
	}

	if !player.HasEquipment("phoenix") {
		t.Error("HasEquipment(phoenix) = false, want true")
	}
	if player.HasEquipment("chainsaw") {
		t.Error("HasEquipment(chainsaw) = true, want false")
	}
	if got := player.KillCount(); got != 1 {
		t.Errorf("KillCount() = %d, want 1", got)
	}
}

func TestBoard_PlaceAt(t *testing.T) {
	board := model.Board{Places: [6]model.Place{{ID: "kleinji", Name: "命莲寺"}}}

	if got := board.PlaceAt(0); got.ID != "kleinji" {
		t.Errorf("PlaceAt(0).ID = %q, want kleinji", got.ID)
	}
	if got := board.PlaceAt(6); got.ID != "" {
		t.Errorf("PlaceAt(6).ID = %q, want empty", got.ID)
	}
	if got := board.PlaceAt(-1); got.ID != "" {
		t.Errorf("PlaceAt(-1).ID = %q, want empty", got.ID)
	}
}
