package engine_test

import (
	"errors"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// prepareTurn 建立一局并推进到「当前回合玩家位于指定场所」的场所行动步骤。
func prepareTurn(t *testing.T, e *engine.Engine, seed int64, players int, place model.PlaceID, rs model.Ruleset) *model.Game {
	t.Helper()
	g := startGame(t, e, seed, players, rs)
	clearPending(t, e, g)
	playMove(t, e, g)
	setSlot(t, g, g.Turn.Player, slotOfPlace(g, place))
	return g
}

func TestArea_PlaceMustMatch(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 1, 3, model.PlaceKleinji, model.Ruleset{Mode: model.ModeNormal})
	if g.Turn.Step != model.StepArea {
		t.Fatalf("step = %q, want area", g.Turn.Step)
	}

	other := otherPlace(model.PlaceKleinji)
	if _, err := e.Do(g, engine.Action{Type: engine.ActionArea, From: g.Turn.Player, Place: other}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Errorf("area at %q while at kleinji: error = %v, want ErrIllegalAction", other, err)
	}
}

func TestArea_EienteiDamageAndHeal(t *testing.T) {
	t.Run("damage", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 2, 3, model.PlaceEientei, model.Ruleset{Mode: model.ModeNormal})
		turn := g.Turn.Player
		victim := otherPlayer(g)

		events := doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: turn,
			Place: model.PlaceEientei, Target: victim, AreaMode: engine.AreaDamage,
		})
		damage, ok := findEvent(events, model.EventDamage)
		if !ok {
			t.Fatalf("no damage event in %v", eventTypes(events))
		}
		if damage.Data.Amount == nil || *damage.Data.Amount != 2 {
			t.Errorf("damage amount = %v, want 2", damage.Data.Amount)
		}
		if got := playerByID(g, victim).Damage; got != 2 {
			t.Errorf("victim damage = %d, want 2", got)
		}
		if g.Turn.Step != model.StepAttack {
			t.Errorf("step = %q, want attack", g.Turn.Step)
		}
	})

	t.Run("heal_self", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 2, 3, model.PlaceEientei, model.Ruleset{Mode: model.ModeNormal})
		turn := g.Turn.Player
		setDamage(t, g, turn, 3)

		events := doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: turn,
			Place: model.PlaceEientei, Target: turn, AreaMode: engine.AreaHeal,
		})
		heal, ok := findEvent(events, model.EventHeal)
		if !ok {
			t.Fatalf("no heal event in %v", eventTypes(events))
		}
		if heal.Data.After == nil || *heal.Data.After != 2 {
			t.Errorf("damage after heal = %v, want 2", heal.Data.After)
		}
	})
}

func TestArea_EienteiLethalDamageEndsGame(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 2, 3, model.PlaceEientei, model.Ruleset{Mode: model.ModeNormal})
	actor := g.Turn.Player
	others := otherPlayers(g, actor)
	victim := playerByID(g, others[0])
	forceRole(g, actor, model.RoleReimu)
	forceRole(g, others[1], model.RoleKaguya)
	victim.Role, victim.Damage = model.RoleRemilia, 12

	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionArea, From: actor, Place: model.PlaceEientei,
		AreaMode: engine.AreaDamage, Target: victim.ID,
	})
	if victim.Alive || g.Phase != model.PhaseFinished || g.Result == nil || g.Result.Reason != model.ReasonBossAllDead {
		t.Fatalf("victim alive=%t, phase=%s, result=%+v", victim.Alive, g.Phase, g.Result)
	}
	if died, ok := findEvent(events, model.EventDied); !ok || died.Data.Player != victim.ID || died.Data.Cause != model.CausePlace {
		t.Fatalf("missing Eientei death: %v", eventTypes(events))
	}
	if _, ok := findEvent(events, model.EventTurnStarted, model.EventTurnEnded); ok {
		t.Fatalf("advanced turn before finishing: %v", eventTypes(events))
	}
}

func TestArea_EienteiMirrorResumesOnce(t *testing.T) {
	for _, tc := range []struct {
		name   string
		accept bool
	}{
		{"decline", false},
		{"copy_lethal_damage", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 2, 4, model.PlaceEientei, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
			actor := g.Turn.Player
			others := otherPlayers(g, actor)
			forceRole(g, actor, model.RoleReimu)
			forceRole(g, others[0], model.RoleRemilia)
			victim, eirin := playerByID(g, others[1]), playerByID(g, others[2])
			victim.Role, victim.Damage = model.RoleKomachi, 10
			eirin.Role, eirin.Revealed, eirin.Damage = model.RoleEirin, true, 7

			doOK(t, e, g, engine.Action{
				Type: engine.ActionArea, From: actor, Place: model.PlaceEientei,
				AreaMode: engine.AreaDamage, Target: victim.ID,
			})
			if g.Pending == nil || g.Pending.Player != eirin.ID || g.Pending.Context.Reason != "eirin_mirror" {
				t.Fatalf("pending = %+v, want Eirin's mirror", g.Pending)
			}
			doOK(t, e, g, engine.Action{
				Type: engine.ActionRespond, From: eirin.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: &tc.accept},
			})
			if victim.Alive || victim.Damage != 12 || eirin.Alive == tc.accept {
				t.Fatalf("victim alive=%t damage=%d, Eirin alive=%t", victim.Alive, victim.Damage, eirin.Alive)
			}
			if g.Pending != nil || g.Turn.Player != actor || g.Turn.Step != model.StepAttack {
				t.Fatalf("turn=%+v pending=%+v, want original actor's attack", g.Turn, g.Pending)
			}
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: actor})
		})
	}
}

func TestArea_EirinMirrorRespectsOrnament(t *testing.T) {
	for _, tc := range []struct {
		mode engine.AreaMode
		want int
	}{
		{engine.AreaDamage, 7},
		{engine.AreaHeal, 6},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 2, 3, model.PlaceEientei, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
			owner := g.Turn.Player
			others := otherPlayers(g, owner)
			forceRole(g, owner, model.RoleReimu)
			target, eirin := playerByID(g, others[0]), playerByID(g, others[1])
			target.Role, target.Damage = model.RoleRemilia, 2
			eirin.Role, eirin.Revealed, eirin.Damage = model.RoleEirin, true, 7
			eirin.Equipment = []string{model.CardFrogSnakeOrnament}
			doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: owner, Place: model.PlaceEientei, Target: target.ID, AreaMode: tc.mode})
			if g.Pending == nil || g.Pending.Player != eirin.ID || g.Pending.Context.Reason != "eirin_mirror" {
				t.Fatalf("expected mirror: %+v", g.Pending)
			}
			doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: eirin.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: new(true)}})
			if !eirin.Alive || eirin.Damage != tc.want || g.Pending != nil || g.Turn.Step != model.StepAttack {
				t.Fatalf("Eirin=%+v turn=%+v", eirin, g.Turn)
			}
		})
	}
}

func TestArea_MagicForest(t *testing.T) {
	t.Run("steals_equipment", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 3, 4, model.PlaceMagicForest, model.Ruleset{Mode: model.ModeNormal})
		turn := g.Turn.Player
		holder := otherPlayer(g)
		playerByID(g, holder).Equipment = []string{"moriya_reaper_scythe"}

		events := doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: turn,
			Place: model.PlaceMagicForest, Card: "moriya_reaper_scythe",
		})
		if _, ok := findEvent(events, model.EventEquipmentGained); !ok {
			t.Errorf("missing equipment_gained in %v", eventTypes(events))
		}
		if !playerByID(g, turn).HasEquipment("moriya_reaper_scythe") {
			t.Error("attacker did not gain the equipment")
		}
		if playerByID(g, holder).HasEquipment("moriya_reaper_scythe") {
			t.Error("victim still holds the equipment")
		}
		if g.Turn.Step != model.StepAttack {
			t.Errorf("step = %q, want attack", g.Turn.Step)
		}
	})

	t.Run("no_equipment_is_noop", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 3, 4, model.PlaceMagicForest, model.Ruleset{Mode: model.ModeNormal})
		turn := g.Turn.Player

		events := doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: turn, Place: model.PlaceMagicForest,
		})
		if _, ok := findEvent(events, model.EventEquipmentGained); ok {
			t.Errorf("unexpected equipment_gained in %v", eventTypes(events))
		}
		if g.Turn.Step != model.StepAttack {
			t.Errorf("step = %q, want attack (无装备时视为已执行，Q3)", g.Turn.Step)
		}
	})

	t.Run("kaguya_wins_immediately", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 3, 4, model.PlaceMagicForest, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
		turn := g.Turn.Player
		holder := otherPlayer(g)
		forceRole(g, turn, model.RoleKaguya)
		// 辉夜已持 3 种装备，夺取第 4 种的瞬间获胜（规则 §二・胜负：于那一瞬间结束）。
		playerByID(g, turn).Equipment = []string{
			"moriya_reaper_scythe", "moriya_phoenix", "moriya_pocket_watch",
		}
		playerByID(g, holder).Equipment = []string{"moriya_chainsaw"}

		events := doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: turn,
			Place: model.PlaceMagicForest, Card: "moriya_chainsaw",
		})
		if _, ok := findEvent(events, model.EventGameOver); !ok {
			t.Fatalf("missing game_over in %v（辉夜第 4 件装备的瞬间必须结束）", eventTypes(events))
		}
		if g.Phase != model.PhaseFinished {
			t.Fatalf("phase = %q, want finished", g.Phase)
		}
		winner := false
		for _, w := range g.Result.Winners {
			if w.Player == turn {
				winner = true
			}
		}
		if !winner {
			t.Errorf("winners = %v, want kaguya %q", g.Result.Winners, turn)
		}
	})

	t.Run("wrong_card_is_rejected", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 3, 4, model.PlaceMagicForest, model.Ruleset{Mode: model.ModeNormal})

		if _, err := e.Do(g, engine.Action{
			Type: engine.ActionArea, From: g.Turn.Player,
			Place: model.PlaceMagicForest, Card: "moriya_pocket_watch",
		}); !errors.Is(err, engine.ErrIllegalAction) {
			t.Errorf("error = %v, want ErrIllegalAction", err)
		}
	})
}

func TestArea_KleinjiObeyAndNueIgnore(t *testing.T) {
	tests := []struct {
		name     string
		declared string
		nue      bool
	}{
		{name: "obey", declared: "obey"},
		{name: "nue_ignores", declared: "nothing", nue: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 4, 3, model.PlaceKleinji, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
			putKleinCardsFirst(t, g, "kleinji_a1")
			turn := g.Turn.Player
			target := otherPlayer(g)
			playerByID(g, target).Role = model.RoleMarisa
			if tt.nue {
				playerByID(g, target).Role = model.RoleNue
				playerByID(g, target).Revealed = false
			}
			before := playerByID(g, target).Damage

			drawEvents := doOK(t, e, g, engine.Action{
				Type: engine.ActionArea, From: turn, Place: model.PlaceKleinji,
			})
			if got := len(playerByID(g, turn).Hand); got != 1 {
				t.Fatalf("hand count = %d, want 1 after drawing", got)
			}
			cardID := playerByID(g, turn).Hand[0]
			doOK(t, e, g, engine.Action{Type: engine.ActionPlayCard, From: turn, Card: cardID})
			pending := g.Pending
			if pending == nil || pending.Kind != model.PromptChoosePlayer || pending.Player != turn {
				t.Fatalf("pending = %+v, want drawer's choose_player hand prompt", pending)
			}
			if pending.Context.Card == nil || pending.Context.Card.ID == "" {
				t.Errorf("pending context = %+v, want the drawn card", pending.Context)
			}
			if _, ok := findEvent(drawEvents, model.EventKleinDrawn); !ok {
				t.Errorf("missing klein_drawn in %v", eventTypes(drawEvents))
			}
			doOK(t, e, g, engine.Action{
				Type: engine.ActionRespond, From: turn,
				PromptID: pending.ID, Value: model.OptionValue{Str: target},
			})

			pending = g.Pending
			if pending == nil || pending.Kind != model.PromptKleinResolve || pending.Player != target {
				t.Fatalf("pending = %+v, want receiver's klein_resolve", pending)
			}

			events := doOK(t, e, g, engine.Action{
				Type: engine.ActionRespond, From: target,
				PromptID: pending.ID, Value: model.OptionValue{Str: tt.declared},
			})

			if _, ok := findEvent(events, model.EventKleinResolved); !ok {
				t.Errorf("missing klein_resolved in %v", eventTypes(events))
			}
			after := playerByID(g, target).Damage
			if tt.nue && after != before || !tt.nue && after != before+1 {
				t.Errorf("damage after %s = %d (before %d)", tt.declared, after, before)
			}
			if g.Pending != nil {
				t.Errorf("pending = %+v, want nil", g.Pending)
			}
			if g.Turn.Step != model.StepAttack {
				t.Errorf("step = %q, want attack", g.Turn.Step)
			}
			if !hasKleinMemory(g, turn) || !hasKleinMemory(g, target) {
				t.Error("both the drawer and the receiver must remember the card")
			}
			if got := len(g.Decks[model.DeckKleinji].Discard); got != 1 {
				t.Errorf("kleinji discard = %d, want 1", got)
			}
		})
	}
}

func TestArea_KleinjiCardStaysInHandUntilPlayed(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 44, 3, model.PlaceKleinji, model.Ruleset{Mode: model.ModeNormal})
	turn := g.Turn.Player

	events := doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: turn, Place: model.PlaceKleinji})
	if _, ok := findEvent(events, model.EventKleinDrawn); !ok {
		t.Fatalf("missing klein_drawn in %v", eventTypes(events))
	}
	if g.Pending != nil {
		t.Fatalf("pending = %+v, want nil: drawing a white card must not force it to be played", g.Pending)
	}
	if g.Turn.Step != model.StepAttack {
		t.Fatalf("step = %q, want attack after the area action completes", g.Turn.Step)
	}
	p := playerByID(g, turn)
	if p == nil || len(p.Hand) != 1 {
		t.Fatalf("hand = %v, want one retained white card", p)
	}
	cardID := p.Hand[0]
	found := false
	for _, action := range e.LegalActions(g, turn) {
		if action.Type == engine.ActionPlayCard && action.Card == cardID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("legal actions do not contain play_card for %q", cardID)
	}

	doOK(t, e, g, engine.Action{Type: engine.ActionPlayCard, From: turn, Card: cardID})
	if g.Pending == nil {
		t.Fatal("playing the retained card did not start its resolution prompt")
	}
	if len(playerByID(g, turn).Hand) != 1 {
		t.Fatal("card must remain in hand until its destination is confirmed")
	}
}

func TestArea_KleinjiDeckRefill(t *testing.T) {
	tests := []struct {
		name     string
		noRefill bool
	}{
		{name: "refill_from_discard"},
		{name: "no_deck_refill", noRefill: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 5, 3, model.PlaceKleinji, model.Ruleset{Mode: model.ModeNormal, NoDeckRefill: tt.noRefill})

			deck := g.Decks[model.DeckKleinji]
			deck.Cards = nil
			deck.Discard = []string{"kleinji-07"}

			turn := g.Turn.Player
			target := otherPlayer(g)
			doOK(t, e, g, engine.Action{
				Type: engine.ActionArea, From: turn, Place: model.PlaceKleinji,
			})

			if tt.noRefill {
				if g.Pending != nil {
					t.Errorf("pending = %+v, want nil (卡组耗尽且不补充：什么都不会发生)", g.Pending)
				}
				if g.Turn.Step != model.StepAttack {
					t.Errorf("step = %q, want attack", g.Turn.Step)
				}
				return
			}
			if got := len(playerByID(g, turn).Hand); got != 1 {
				t.Fatalf("hand count = %d, want 1 after refill", got)
			}
			doOK(t, e, g, engine.Action{Type: engine.ActionPlayCard, From: turn, Card: playerByID(g, turn).Hand[0]})
			if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer {
				t.Fatalf("pending = %+v, want choose_player after playing refilled card", g.Pending)
			}
			doOK(t, e, g, engine.Action{
				Type: engine.ActionRespond, From: turn,
				PromptID: g.Pending.ID, Value: model.OptionValue{Str: target},
			})
			if g.Pending == nil || g.Pending.Kind != model.PromptKleinResolve {
				t.Fatalf("pending = %+v, want klein_resolve after target choice", g.Pending)
			}
			doOK(t, e, g, engine.Action{
				Type: engine.ActionRespond, From: g.Pending.Player,
				PromptID: g.Pending.ID, Value: g.Pending.Options[0].Value,
			})
			if got := g.Decks[model.DeckKleinji].Remaining(); got != 0 {
				t.Errorf("kleinji remaining = %d, want 0", got)
			}
		})
	}
}

func TestArea_ShrineDrawsEquipment(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 6, 3, model.PlaceMoriya, model.Ruleset{Mode: model.ModeNormal})

	turn := g.Turn.Player
	// 真实守矢卡组既有装备也有一次性卡；本用例只关心「抽到装备」的路径，因此把卡组钉成一张已知装备。
	for i := range g.Decks {
		if g.Decks[i].ID == model.DeckMoriya {
			g.Decks[i].Cards = []string{"moriya_hisou_sword"}
		}
	}
	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionArea, From: turn, Place: model.PlaceMoriya,
	})

	if _, ok := findEvent(events, model.EventCardDrawn); !ok {
		t.Fatalf("missing card_drawn in %v", eventTypes(events))
	}
	if _, ok := findEvent(events, model.EventEquipmentGained); !ok {
		t.Fatalf("missing equipment_gained in %v（抽到装备）", eventTypes(events))
	}
	if got := len(playerByID(g, turn).Equipment); got != 1 {
		t.Errorf("equipment count = %d, want 1", got)
	}
}

// TestArea_ShrineDrawKaguyaFourth 验证辉夜在神社抽到第 4 种装备的瞬间对局立即结束
// （规则 §二・胜负：任何一位玩家达成胜利条件的瞬间游戏结束；docs/READING.md 装备转移也触发检查点）。
func TestArea_ShrineDrawKaguyaFourth(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 6, 3, model.PlaceMoriya, model.Ruleset{Mode: model.ModeNormal, Abilities: true})

	turn := g.Turn.Player
	forceRole(g, turn, model.RoleKaguya)
	playerByID(g, turn).Equipment = []string{
		"moriya_reaper_scythe", "moriya_phoenix", "moriya_pocket_watch",
	}
	// 把守矢卡组钉成一张已知装备：真实卡组混有一次性卡，若不钉死则抽到哪张取决于洗牌结果。
	for i := range g.Decks {
		if g.Decks[i].ID == model.DeckMoriya {
			g.Decks[i].Cards = []string{"moriya_hisou_sword"}
		}
	}

	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionArea, From: turn, Place: model.PlaceMoriya,
	})
	if _, ok := findEvent(events, model.EventGameOver); !ok {
		t.Fatalf("missing game_over in %v（第 4 件装备的瞬间必须结束）", eventTypes(events))
	}
	if g.Phase != model.PhaseFinished || g.Result == nil {
		t.Fatalf("phase = %q result = %v, want finished", g.Phase, g.Result)
	}
	winner := false
	for _, w := range g.Result.Winners {
		if w.Player == turn {
			winner = true
		}
	}
	if !winner {
		t.Errorf("winners = %v, want kaguya %q", g.Result.Winners, turn)
	}
}

func TestArea_OneShotCardUsesDrawDeck(t *testing.T) {
	for _, tc := range []struct {
		name       string
		place      model.PlaceID
		requested  model.DeckID
		source     model.DeckID
		card       string
		needTarget bool
	}{
		{"shrine_ignores_wrong_deck", model.PlaceHakurei, model.DeckKleinji, model.DeckHakurei, "hakurei_sake", false},
		{"shrine_ignores_wrong_deck_after_choice", model.PlaceMoriya, model.DeckHakurei, model.DeckMoriya, "moriya_servant_flier", true},
		{"village_uses_selected_deck", model.PlaceHumanVillage, model.DeckHakurei, model.DeckHakurei, "hakurei_sake", false},
		{"village_uses_selected_deck_after_choice", model.PlaceHumanVillage, model.DeckMoriya, model.DeckMoriya, "moriya_servant_flier", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 2, 3, tc.place, model.Ruleset{Mode: model.ModeBasic})
			g.Decks[tc.source].Cards = []string{tc.card}
			setDamage(t, g, g.Turn.Player, 2) // 酒能正常回复，不经过无效牌询问。
			events := doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: g.Turn.Player, Place: tc.place, Deck: tc.requested})
			drawn, ok := findEvent(events, model.EventCardDrawn)
			if !ok || drawn.Data.Deck != tc.source || drawn.Data.Card == nil || drawn.Data.Card.ID != tc.card {
				t.Fatalf("card_drawn = %+v, want %s from %s", drawn.Data, tc.card, tc.source)
			}
			if tc.needTarget {
				if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer {
					t.Fatalf("pending = %+v, want target choice", g.Pending)
				}
				if _, done := findEvent(events, model.EventCardResolved); done {
					t.Fatal("card_resolved before target choice")
				}
				target := otherPlayers(g, g.Turn.Player)[0]
				prompt := g.Pending
				events = doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: prompt.Player, PromptID: prompt.ID, Value: model.OptionValue{Str: target}})
			}
			resolved, ok := findEvent(events, model.EventCardResolved)
			if !ok || resolved.Data.Deck != tc.source || resolved.Data.Card == nil || resolved.Data.Card.ID != tc.card || resolved.Data.Reason != "" {
				t.Errorf("card_resolved = %+v, want %s from %s", resolved.Data, tc.card, tc.source)
			}
			for id, deck := range g.Decks {
				if id == tc.source {
					if len(deck.Discard) != 1 || deck.Discard[0] != tc.card {
						t.Errorf("%s discard = %v, want [%s]", id, deck.Discard, tc.card)
					}
				} else if len(deck.Discard) != 0 {
					t.Errorf("%s discard = %v, want empty", id, deck.Discard)
				}
			}
		})
	}
}

func TestArea_HumanVillageDeckChoice(t *testing.T) {
	t.Run("moriya_deck", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 7, 3, model.PlaceHumanVillage, model.Ruleset{Mode: model.ModeNormal})
		turn := g.Turn.Player

		events := doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: turn,
			Place: model.PlaceHumanVillage, Deck: model.DeckMoriya,
		})
		// 注意事项：真实守矢卡组既有装备也有【使用后舍弃】卡（卡面数据），因此只断言
		// 「抽到并结算」，并核对抽到的卡确实来自所选卡组。
		drawn, ok := findEvent(events, model.EventCardDrawn)
		if !ok {
			t.Fatalf("missing card_drawn in %v", eventTypes(events))
		}
		if _, resolved := findEvent(events, model.EventCardResolved); !resolved {
			// 抽到装备时走的是装备获得路径，不会有 card_resolved。
			if _, gained := findEvent(events, model.EventEquipmentGained); !gained {
				t.Fatalf("card was neither resolved nor gained: %v", eventTypes(events))
			}
		}
		if drawn.Data.Card == nil {
			t.Fatal("card_drawn carries no card reference")
		}
		inDeck := false
		for _, id := range content.DeckCards(content.Cards(), model.DeckMoriya) {
			if id == drawn.Data.Card.ID {
				inDeck = true
				break
			}
		}
		if !inDeck {
			t.Errorf("drawn card %q is not in the moriya deck", drawn.Data.Card.ID)
		}
	})

	t.Run("unknown_deck", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 7, 3, model.PlaceHumanVillage, model.Ruleset{Mode: model.ModeNormal})

		if _, err := e.Do(g, engine.Action{
			Type: engine.ActionArea, From: g.Turn.Player,
			Place: model.PlaceHumanVillage, Deck: "unknown_deck",
		}); !errors.Is(err, engine.ErrIllegalAction) {
			t.Errorf("unknown deck error = %v, want ErrIllegalAction", err)
		}
	})
}

// hasKleinMemory 报告玩家是否至少记住了一张命莲寺卡。
func hasKleinMemory(g *model.Game, id string) bool {
	p := playerByID(g, id)
	return p != nil && len(p.KleinMemory) > 0
}

// otherPlace 返回一个与 given 不同的场所 id。
func otherPlace(given model.PlaceID) model.PlaceID {
	for _, id := range []model.PlaceID{
		model.PlaceHakurei, model.PlaceMoriya, model.PlaceEientei,
		model.PlaceMagicForest, model.PlaceKleinji, model.PlaceHumanVillage,
	} {
		if id != given {
			return id
		}
	}
	return model.PlaceHakurei
}

// slotOfPlace 返回某场所当前所在的场所格。
func slotOfPlace(g *model.Game, place model.PlaceID) int {
	slot, ok := g.Board.SlotOf(place)
	if !ok {
		panic("place not on the board: " + string(place))
	}
	return slot
}
