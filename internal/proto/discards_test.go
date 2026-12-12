package proto_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

func TestDiscardCardsVisibleInOrder(t *testing.T) {
	g, set := buildGame(t, 119)
	hakurei := g.Decks[model.DeckHakurei]
	cards := []string{"hakurei_a", "hakurei_b", "hakurei_a"}
	hakurei.Discard = slices.Clone(cards)
	g.Decks[model.DeckMoriya].Discard = []string{"moriya_underground_rose"}
	g.Decks[model.DeckKleinji].Discard = []string{"kleinji_a2"}
	hakurei.Cards = []string{"next_draw"}
	state := proto.BuildState(g, set, false)
	if deck := state.Decks["hakurei"]; deck.Discard != 3 || !slices.Equal(deck.DiscardCards, cards) {
		t.Fatalf("public pile lost order or duplicates: %+v", deck)
	}
	if deck := state.Decks["moriya"]; !slices.Equal(deck.DiscardCards, []string{"moriya_underground_rose"}) {
		t.Fatalf("missing public discard: %+v", deck)
	}
	data, err := json.Marshal(state.Decks)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("kleinji_a2")) || bytes.Contains(data, []byte("next_draw")) {
		t.Fatalf("leaked hidden cards: %s", data)
	}
	// 补堆时引擎可复用底层切片，不能回改已发出的公开历史。
	hakurei.Discard[0] = "reused"
	hakurei.Discard = hakurei.Discard[:0]
	if !slices.Equal(state.Decks["hakurei"].DiscardCards, cards) {
		t.Fatal("refill mutated the previous snapshot")
	}
	if after := proto.BuildState(g, set, false).Decks["hakurei"]; after.Discard != 0 || len(after.DiscardCards) != 0 {
		t.Fatalf("stale pile after refill: %+v", after)
	}
}
