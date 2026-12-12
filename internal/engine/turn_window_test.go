package engine_test

import (
	"errors"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// 用实际枚举出的回答续接，兼测普通回合的存活门槛不会拦截合法询问。
func answerTurnChoice(t *testing.T, e *engine.Engine, g *model.Game, player string, accept bool) []model.Event {
	t.Helper()
	for _, action := range e.LegalActions(g, player) {
		if action.Type == engine.ActionRespond && action.Value.Bool != nil && *action.Value.Bool == accept {
			return doOK(t, e, g, action)
		}
	}
	t.Fatalf("no legal response %t for %s, pending=%+v", accept, player, g.Pending)
	return nil
}

func TestTurn_DeadOwnerCannotAct(t *testing.T) {
	e := newEngine()
	g := startQuiet(t, e, 17)
	p := playerByID(g, g.Turn.Player)
	p.Alive, p.Revealed = false, false
	seq, source := g.Seq, g.RNG
	for _, tc := range []struct {
		step   model.Step
		action engine.Action
	}{
		{model.StepMove, engine.Action{Type: engine.ActionMove, From: p.ID, MoveMode: engine.MoveDice}},
		{model.StepMove, engine.Action{Type: engine.ActionReveal, From: p.ID}},
		{model.StepArea, engine.Action{Type: engine.ActionPass, From: p.ID}},
		{model.StepAttack, engine.Action{Type: engine.ActionPass, From: p.ID}},
	} {
		g.Turn.Step = tc.step
		if actions := e.LegalActions(g, p.ID); len(actions) != 0 {
			t.Fatalf("dead player in %s can submit %+v", tc.step, actions)
		}
		if _, err := e.Do(g, tc.action); !errors.Is(err, engine.ErrNotYourTurn) {
			t.Fatalf("%s in %s: %v, want ErrNotYourTurn", tc.action.Type, tc.step, err)
		}
	}
	if seq != g.Seq || source != g.RNG || p.Revealed {
		t.Fatal("rejected action changed game state")
	}
}

func TestTurn_DeadOwnerSettlesLootAndKeepsInsertedTurns(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 17, 5, model.PlaceEientei, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	owner := playerByID(g, g.Turn.Player)
	next := g.Players[(owner.Seat+1)%len(g.Players)]
	inserted := g.Players[(owner.Seat+3)%len(g.Players)]
	owner.Role, owner.Damage = model.RoleKomachi, 10
	owner.Equipment = []string{model.CardExpandedOnbashira}
	next.Role, next.Revealed = model.RoleKaguya, true
	inserted.Role, inserted.Damage = model.RoleKanako, 11
	g.Players[(owner.Seat+2)%len(g.Players)].Role = model.RoleReimu
	g.Players[(owner.Seat+4)%len(g.Players)].Role = model.RoleRemilia
	g.Turn.ExtraTurns = 2
	g.Turn.ExtraTurnQueue = []string{owner.ID, inserted.ID}
	round := g.Round

	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionArea, From: owner.ID, Place: model.PlaceEientei, AreaMode: engine.AreaDamage, Target: owner.ID,
	})
	if owner.Alive || g.Pending == nil || g.Pending.Player != next.ID || g.Pending.Context.Reason != "kaguya_loot" {
		t.Fatalf("owner alive=%t, pending=%+v, want Kaguya's loot window", owner.Alive, g.Pending)
	}
	if _, ok := findEvent(events, model.EventTurnEnded); ok || len(e.LegalActions(g, owner.ID)) != 0 {
		t.Fatal("turn advanced or dead owner could act during loot")
	}
	answerTurnChoice(t, e, g, next.ID, true)
	if g.Pending == nil || g.Pending.Kind != model.PromptChooseEquipment || g.Pending.Player != next.ID {
		t.Fatalf("missing equipment choice: %+v", g.Pending)
	}
	events = doOK(t, e, g, engine.Action{
		Type: engine.ActionRespond, From: next.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Str: model.CardExpandedOnbashira},
	})
	if !next.HasEquipment(model.CardExpandedOnbashira) || g.Turn.Player != inserted.ID || g.Turn.Step != model.StepMove ||
		g.Turn.ExtraTurns != 0 || g.Turn.ExtraTurnResume != owner.ID || g.Round != round {
		t.Fatalf("after loot: equipment=%v turn=%+v round=%d", next.Equipment, g.Turn, g.Round)
	}
	if extra, ok := findEvent(events, model.EventExtraTurn); !ok || extra.Data.Player != inserted.ID {
		t.Fatalf("extra turn = %+v, want %s", extra, inserted.ID)
	}

	// 插入回合的拥有者也退场：不应从其座位继续，而应从最初的回合拥有者之后恢复。
	playMove(t, e, g)
	setSlot(t, g, inserted.ID, slotOfPlace(g, model.PlaceEientei))
	g.Turn.ExtraTurns = 1
	doOK(t, e, g, engine.Action{
		Type: engine.ActionArea, From: inserted.ID, Place: model.PlaceEientei, AreaMode: engine.AreaDamage, Target: inserted.ID,
	})
	if next.Seat < owner.Seat {
		round++
	}
	if inserted.Alive || g.Turn.Player != next.ID || g.Turn.Step != model.StepMove || g.Turn.ExtraTurns != 0 ||
		g.Turn.ExtraTurnResume != "" || len(g.Turn.ExtraTurnQueue) != 0 || g.Round != round {
		t.Fatalf("after inserted turn: alive=%t turn=%+v round=%d, want %s round %d", inserted.Alive, g.Turn, g.Round, next.ID, round)
	}
}

func TestTurn_CirnoMustAnswerRescueBeforeReveal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		accept bool
	}{
		{"accept", true},
		{"decline", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 17, 3, model.PlaceEientei, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
			actor := g.Turn.Player
			others := otherPlayers(g, actor)
			forceRole(g, actor, model.RoleReimu)
			forceRole(g, others[0], model.RoleRemilia)
			cirno := playerByID(g, others[1])
			cirno.Role, cirno.Revealed, cirno.Damage = model.RoleCirno, false, 8
			doOK(t, e, g, engine.Action{
				Type: engine.ActionArea, From: actor, Place: model.PlaceEientei, AreaMode: engine.AreaDamage, Target: cirno.ID,
			})
			prompt, seq := g.Pending, g.Seq
			if prompt == nil || prompt.Player != cirno.ID || prompt.Context.Ability != content.AbilityCirnoFreezeAtmosphere {
				t.Fatalf("pending=%+v, want Cirno rescue", prompt)
			}
			for _, a := range e.LegalActions(g, cirno.ID) {
				if a.Type == engine.ActionReveal {
					t.Fatal("standalone reveal offered during rescue")
				}
			}
			_, err := e.Do(g, engine.Action{Type: engine.ActionReveal, From: cirno.ID})
			if !errors.Is(err, engine.ErrIllegalAction) || g.Pending != prompt || g.Seq != seq || cirno.Revealed {
				t.Fatalf("standalone reveal: error=%v pending=%+v revealed=%t", err, g.Pending, cirno.Revealed)
			}
			events := answerTurnChoice(t, e, g, cirno.ID, tc.accept)
			_, died := findEvent(events, model.EventDied)
			if cirno.Alive != tc.accept || died == tc.accept || (tc.accept && (!cirno.Revealed || cirno.Damage != 0)) {
				t.Fatalf("Cirno=%+v events=%v", cirno, eventTypes(events))
			}
			if g.Pending != nil || g.Turn.Player != actor || g.Turn.Step != model.StepAttack {
				t.Fatalf("turn=%+v pending=%+v, want attack", g.Turn, g.Pending)
			}
		})
	}
}

func TestTurn_KanakoRevealWindow(t *testing.T) {
	for _, tc := range []struct {
		name                                          string
		equipped, restricted, revealed, offer, accept bool
	}{
		{"accept", true, true, false, true, true},
		{"decline", true, true, false, true, false},
		{"no_onbashira", false, true, false, false, false},
		{"unrestricted", true, false, false, false, false},
		{"already_revealed", true, true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 17, 3, model.PlaceEientei, model.Ruleset{Mode: model.ModeNormal, RevealCondition: tc.restricted})
			actor := playerByID(g, g.Turn.Player)
			kanako := g.Players[(actor.Seat+1)%len(g.Players)]
			kanako.Role, kanako.Revealed = model.RoleKanako, tc.revealed
			if tc.equipped {
				kanako.Equipment = []string{model.CardExpandedOnbashira}
			}
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: actor.ID})
			events := doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: actor.ID})
			if start, ok := findEvent(events, model.EventTurnStarted); !ok || start.Data.Player != kanako.ID {
				t.Fatalf("turn_started=%+v, want Kanako", start)
			}
			if tc.offer {
				if g.Turn.Step != model.StepTurnStart || g.Pending == nil || g.Pending.Kind != model.PromptYesNo ||
					g.Pending.Player != kanako.ID || g.Pending.Context.Reason != "kanako_reveal" || len(e.LegalActions(g, actor.ID)) != 0 {
					t.Fatalf("expected Kanako-only reveal window: turn=%+v pending=%+v", g.Turn, g.Pending)
				}
				events = answerTurnChoice(t, e, g, kanako.ID, tc.accept)
				if _, repeated := findEvent(events, model.EventTurnStarted); repeated {
					t.Fatal("answering reveal restarted the turn")
				}
				if _, revealed := findEvent(events, model.EventRevealed); revealed != tc.accept {
					t.Fatalf("revealed=%t, want %t", revealed, tc.accept)
				}
			}
			if kanako.Revealed != (tc.revealed || tc.accept) || g.Turn.Player != kanako.ID || g.Turn.Step != model.StepMove || g.Pending != nil {
				t.Fatalf("revealed=%t turn=%+v pending=%+v", kanako.Revealed, g.Turn, g.Pending)
			}
			if !kanako.Revealed {
				_, err := e.Do(g, engine.Action{Type: engine.ActionReveal, From: kanako.ID})
				if (tc.restricted && !errors.Is(err, engine.ErrIllegalAction)) || (!tc.restricted && err != nil) {
					t.Fatalf("reveal during move with restrictions=%t: %v", tc.restricted, err)
				}
			}
		})
	}
}
