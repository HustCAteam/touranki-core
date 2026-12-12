package engine_test

import (
	"reflect"
	"slices"
	"testing"

	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// Put existing physical copies at the top of the deck; do not create extra copies.
func putKleinCardsFirst(t *testing.T, g *model.Game, ids ...string) {
	t.Helper()
	deck := g.Decks[model.DeckKleinji]
	for _, id := range ids {
		i := slices.Index(deck.Cards, id)
		if i < 0 {
			t.Fatalf("deck has no remaining copy of %s", id)
		}
		deck.Cards = slices.Delete(deck.Cards, i, i+1)
	}
	deck.Cards = append(slices.Clone(ids), deck.Cards...)
}

// Advance using legal moves and passes only, without collecting or consuming cards.
func advanceKleinTurnUntil(t *testing.T, e *engine.Engine, g *model.Game, done func() bool) {
	t.Helper()
	for range 100 {
		if done() {
			return
		}
		actor := g.Turn.Player
		if g.Pending != nil {
			actor = g.Pending.Player
		}
		legal := e.LegalActions(g, actor)
		var next *engine.Action
		for _, kind := range []engine.ActionType{engine.ActionPass, engine.ActionMove, engine.ActionRespond} {
			for _, action := range legal {
				if action.Type == kind {
					next = &action
					break
				}
			}
			if next != nil {
				break
			}
		}
		if next == nil {
			t.Fatalf("no legal turn progress at %s / %s", g.Turn.Player, g.Turn.Step)
		}
		doOK(t, e, g, *next)
	}
	t.Fatal("turn progress did not reach the expected card window")
}

func playHeldKlein(t *testing.T, e *engine.Engine, g *model.Game, giver, card, target string) {
	t.Helper()
	doOK(t, e, g, engine.Action{Type: engine.ActionPlayCard, From: giver, Card: card})
	if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer {
		t.Fatalf("expected target choice, got %+v", g.Pending)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: giver,
		PromptID: g.Pending.ID, Value: model.OptionValue{Str: target}})
}

func TestKleinji_DirectDeliveryPreservesRetainedCopy(t *testing.T) {
	for _, held := range []string{"kleinji_a1", "kleinji_a2"} {
		t.Run(held, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 106, 3, model.PlaceKleinji, model.Ruleset{Mode: model.ModeBasic})
			giver := g.Turn.Player
			others := otherPlayers(g, giver)
			target, other := others[0], others[1]
			playerByID(g, giver).Role = model.RoleRemilia
			playerByID(g, target).Role = model.RoleKaguya // A1 对野次马无效。
			playerByID(g, other).Role = model.RoleMarisa  // 留存的 A1、A2 都对自机生效。
			putKleinCardsFirst(t, g, held, "kleinji_a1")
			doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: giver, Place: model.PlaceKleinji})
			before := slices.Clone(playerByID(g, giver).Hand)
			heldSeq := playerByID(g, giver).KleinMemory[0].Seq

			// Relocate the actual Scripture copy to the equipment zone and let its
			// production turn-start handler draw and deliver the second card.
			deck := g.Decks[model.DeckKleinji]
			i := slices.Index(deck.Cards, "kleinji_hourin_scripture")
			if i < 0 {
				t.Fatal("Scripture absent from deck")
			}
			deck.Cards = slices.Delete(deck.Cards, i, i+1)
			playerByID(g, giver).Equipment = []string{"kleinji_hourin_scripture"}
			advanceKleinTurnUntil(t, e, g, func() bool {
				return g.Turn.Player == giver && g.Pending != nil && g.Pending.Context.Card != nil &&
					g.Pending.Context.Card.ID == "kleinji_hourin_scripture"
			})
			doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: giver,
				PromptID: g.Pending.ID, Value: model.OptionValue{Str: target}})
			if got := playerByID(g, giver).Hand; !slices.Equal(got, before) {
				t.Fatalf("direct delivery consumed held copy: %v -> %v", before, got)
			}
			var err error
			g, err = g.Clone() // Restore while the direct-delivery response is pending.
			if err != nil {
				t.Fatal(err)
			}
			respondKlein(t, e, g, "nothing")
			memory := playerByID(g, giver).KleinMemory
			if len(memory) != 2 || memory[0].Seq != heldSeq || memory[0].Judgment != nil ||
				memory[1].Judgment == nil || memory[1].Judgment.Declaration != "nothing" || !memory[0].Held || memory[1].Held {
				t.Fatalf("direct declaration attached to the wrong draw: %+v", memory)
			}
			if got := playerByID(g, giver).Hand; !slices.Equal(got, before) {
				t.Fatalf("direct resolution consumed held copy: %v -> %v", before, got)
			}
			if got := g.Decks[model.DeckKleinji].Discard; !reflect.DeepEqual(got, []string{"kleinji_a1"}) {
				t.Fatalf("direct discard = %v", got)
			}

			// The retained instance can still be played, and its own older draw
			// receives the later declaration instead of overwriting the direct draw.
			playHeldKlein(t, e, g, giver, held, other)
			respondKlein(t, e, g, "obey")
			memory = playerByID(g, giver).KleinMemory
			if len(playerByID(g, giver).Hand) != 0 || memory[0].Judgment == nil ||
				memory[0].Judgment.Declaration != "obey" || memory[1].Judgment.Declaration != "nothing" || memory[0].Held {
				t.Fatalf("retained declaration lost or rewrote direct declaration: %+v", memory)
			}
		})
	}
}

func TestKleinji_DuplicateHandDeclarationsFollowEachDraw(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 466, 3, model.PlaceKleinji, model.Ruleset{Mode: model.ModeBasic})
	giver := g.Turn.Player
	putKleinCardsFirst(t, g, "kleinji_a2", "kleinji_a2")
	doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: giver, Place: model.PlaceKleinji})
	advanceKleinTurnUntil(t, e, g, func() bool {
		return g.Turn.Player == giver && g.Turn.Step == model.StepArea && g.Pending == nil
	})
	setSlot(t, g, giver, slotOfPlace(g, model.PlaceKleinji))
	doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: giver, Place: model.PlaceKleinji})
	if got := playerByID(g, giver).Hand; !reflect.DeepEqual(got, []string{"kleinji_a2", "kleinji_a2"}) {
		t.Fatalf("hand = %v", got)
	}
	var targets []string
	for _, p := range g.Players {
		if p.ID != giver {
			targets = append(targets, p.ID)
		}
	}
	playerByID(g, giver).Role = model.RoleKaguya
	playerByID(g, targets[0]).Role = model.RoleRemilia
	playerByID(g, targets[1]).Role = model.RoleMarisa
	for i, declaration := range []string{"nothing", "obey"} {
		playHeldKlein(t, e, g, giver, "kleinji_a2", targets[i])
		var err error
		g, err = g.Clone()
		if err != nil {
			t.Fatal(err)
		}
		events := respondKlein(t, e, g, declaration)
		resolved, ok := findEvent(events, model.EventKleinResolved)
		if !ok {
			t.Fatal("missing public declaration")
		}
		want := model.KleinJudgment{Seq: resolved.Seq, Giver: giver, Receiver: targets[i], Declaration: declaration}
		memory := playerByID(g, giver).KleinMemory
		if memory[i].Judgment == nil || *memory[i].Judgment != want {
			t.Fatalf("draw %d judgment = %+v, want %+v", i, memory[i].Judgment, want)
		}
		received := playerByID(g, targets[i]).KleinMemory
		if len(received) != 1 || received[0].Judgment == nil || *received[0].Judgment != want {
			t.Fatalf("receiver declaration = %+v, want %+v", received, want)
		}
		if memory[i].Held {
			t.Fatal("delivered copy still marked held")
		}
		if i == 0 && (memory[1].Judgment != nil || !memory[1].Held) {
			t.Fatal("first delivery wrote to the still-held second copy")
		}
	}
	memory := playerByID(g, giver).KleinMemory
	if len(playerByID(g, giver).Hand) != 0 || memory[0].Judgment.Declaration != "nothing" || memory[1].Judgment.Declaration != "obey" {
		t.Fatalf("independent declarations did not survive: %+v", memory)
	}
}
