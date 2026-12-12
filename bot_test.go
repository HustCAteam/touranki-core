package tourankicore_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	core "touranki-core"
	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

// Only the responding seat's projection and current legal actions enter the policy.
func botView(t *testing.T, f *legalFixture, r proto.Response, rules proto.RulesetDTO) core.DecisionView {
	t.Helper()
	if !r.OK || r.State == nil {
		t.Fatalf("missing game state: %+v", r.Error)
	}
	actor := r.State.Turn.Player
	if r.Pending != nil {
		actor = r.Pending.Player
	}
	own, ok := r.Views[actor]
	if !ok || own.Private.RoleCard == nil {
		t.Fatalf("seq %d: missing private view for %q", r.Seq, actor)
	}
	legal, err := f.core.LegalActions(r.GameID, actor)
	if err != nil || len(legal) == 0 {
		t.Fatalf("seq %d: no actions for %q at %+v, pending %+v: %v", r.Seq, actor, r.State.Turn, r.Pending, err)
	}
	return core.DecisionView{
		PlayerID: actor, Seq: r.Seq, State: *r.State, Private: own.Private,
		Pending: r.Pending, Ruleset: rules, Legal: legal,
	}
}

func botChoice(t *testing.T, policy *core.BotPolicy, v core.DecisionView) core.LegalAction {
	t.Helper()
	order := policy.Rank(v, core.Competitive)
	if len(order) == 0 || order[0] < 0 || order[0] >= len(v.Legal) {
		t.Fatalf("seq %d: invalid choice %v for %v", v.Seq, order, actionList(v.Legal))
	}
	return v.Legal[order[0]]
}

func playBotChoice(t *testing.T, f *legalFixture, v core.DecisionView, a core.LegalAction) proto.Response {
	t.Helper()
	r := f.submit(t, v.PlayerID, a)
	if !r.OK || r.Seq <= v.Seq {
		t.Fatalf("seq %d: %s submitted %s: got seq %d, error %+v", v.Seq, v.PlayerID, encodeAction(a), r.Seq, r.Error)
	}
	return r
}

func TestBotCoreRoundTrip(t *testing.T) {
	policy := core.NewBotPolicy()
	for _, seats := range []int{3, 8} {
		t.Run(fmt.Sprintf("%d seats", seats), func(t *testing.T) {
			// Short time opens the eight-seat game with a chain of off-turn Klein prompts.
			rules := proto.RulesetDTO{Mode: "normal", Abilities: true, ShortTime: seats == 8}
			players := make([]proto.PlayerDTO, seats)
			for i := range players {
				id := fmt.Sprintf("p-%d", i+1)
				players[i] = proto.PlayerDTO{ID: id, Name: id}
			}
			f := &legalFixture{core: newCore(t)}
			create := proto.ActionDTO{Type: proto.ActionCreate, Players: players, Ruleset: &rules, Seed: new(int64(55))}
			if r := f.submit(t, "", create); !r.OK {
				t.Fatal(r.Error)
			}
			r := f.submit(t, "", proto.ActionDTO{Type: proto.ActionStart})
			transfers, offTurn := 0, 0
			for range 12 * seats {
				v := botView(t, f, r, rules)
				a := botChoice(t, policy, v)
				r = playBotChoice(t, f, v, a)
				if v.Pending != nil && v.Pending.Kind == proto.PromptKleinResolve && v.PlayerID != v.State.Turn.Player && a.Type == proto.ActionRespond {
					offTurn++
				}
				if v.State.Turn.Player != "" && r.State.Turn.Player != v.State.Turn.Player {
					transfers++
				}
				if transfers >= seats || r.State.Result != nil {
					break
				}
			}
			if transfers < seats && r.State.Result == nil {
				t.Fatalf("only %d turn changes before action bound, stuck at %+v, pending %+v", transfers, r.State.Turn, r.Pending)
			}
			if rules.ShortTime && offTurn < 2 {
				t.Fatalf("expected chained off-turn replies, got %d", offTurn)
			}
		})
	}
}

func TestKleinDeclarationsRoundTrip(t *testing.T) {
	policy := core.NewBotPolicy()
	for _, tc := range []struct {
		role, card, want string
		optional         bool
	}{
		{model.RoleSakuya, "kleinji_a1", `"obey"`, false},
		{model.RoleCirno, "kleinji_a1", `"nothing"`, false},
		{model.RoleNue, "kleinji_a1", `"nothing"`, true},
		{model.RoleNue, "kleinji_namusam", `"obey"`, false},
	} {
		t.Run(tc.role+"/"+tc.card, func(t *testing.T) {
			f := newLegalFixture(t)
			f.patch(t, func(g *model.Game) {
				settle(g)
				g.Players[0].Hand = []string{tc.card}
				g.Players[1].Role = tc.role
				g.Stack = []model.Frame{{Kind: model.FrameTurn, Player: g.Turn.Player}}
			})
			draw := f.submit(t, "p-1", core.LegalAction{Type: proto.ActionPlayCard, Card: tc.card})
			if !draw.OK || draw.Pending == nil {
				t.Fatalf("play card: %+v", draw.Error)
			}
			delivery := f.submit(t, "p-1", core.LegalAction{Type: proto.ActionRespond, PromptID: draw.Pending.PromptID, Value: []byte(`"p-2"`)})
			v := botView(t, f, delivery, proto.RulesetDTO{Mode: "normal", Abilities: true})
			for _, value := range []string{`"obey"`, `"nothing"`} {
				a := core.LegalAction{Type: proto.ActionRespond, PromptID: v.Pending.PromptID, Value: []byte(value)}
				if tc.optional || value == tc.want {
					has(t, v.Legal, a)
					continue
				}
				lacks(t, v.Legal, a)
				before := f.raw(t)
				rejected := f.submit(t, v.PlayerID, a)
				if rejected.OK || rejected.Error == nil || rejected.Error.Code != proto.CodeInvalidOption || f.raw(t) != before {
					t.Fatalf("illegal declaration changed the game or was accepted: %+v", rejected.Error)
				}
			}
			a := botChoice(t, policy, v)
			if string(a.Value) != tc.want {
				t.Fatalf("bot chose %s, want %s", encodeAction(a), tc.want)
			}
			playBotChoice(t, f, v, a)
		})
	}
}

func TestYoumuBotAndPlayerShareRevealWindow(t *testing.T) {
	policy := core.NewBotPolicy()
	for damage := range 13 {
		t.Run(fmt.Sprintf("damage_%d", damage), func(t *testing.T) {
			f := newLegalFixture(t)
			f.patch(t, func(g *model.Game) {
				settle(g)
				g.Players[0].Role, g.Players[0].Damage = model.RoleYoumu, damage
				g.Players[1].Role, g.Players[2].Role = model.RoleRemilia, model.RoleKaguya
				g.Stack = []model.Frame{{Kind: model.FrameTurn, Player: g.Turn.Player}}
			})
			v := botView(t, f, f.submit(t, "", proto.ActionDTO{Type: proto.ActionState}), proto.RulesetDTO{Mode: "normal", Abilities: true})
			reveal := core.LegalAction{Type: proto.ActionReveal}
			if slices.Contains([]int{4, 5, 6, 8, 9}, damage) {
				has(t, v.Legal, reveal)
				r := f.submit(t, v.PlayerID, reveal)
				if !r.OK || !r.State.Players[0].Revealed {
					t.Fatalf("legal reveal failed: %+v", r.Error)
				}
			} else {
				lacks(t, v.Legal, reveal)
				f.rejectIllegal(t, v.PlayerID, reveal)
				choice := botChoice(t, policy, v)
				if choice.Type != proto.ActionMove || playBotChoice(t, f, v, choice).State.Players[0].Revealed {
					t.Fatalf("expected hidden move, got %s", encodeAction(choice))
				}
			}
		})
	}
}

func TestRemiliaBotAndPlayerShareRevealThreshold(t *testing.T) {
	policy := core.NewBotPolicy()
	for _, tc := range []struct {
		damage  int
		gungnir bool
		allowed bool
	}{
		{3, false, false}, {8, false, false}, {9, false, true}, {10, false, true}, {3, true, true},
	} {
		t.Run(fmt.Sprintf("damage_%d/gungnir_%t", tc.damage, tc.gungnir), func(t *testing.T) {
			f := newLegalFixture(t)
			f.patch(t, func(g *model.Game) {
				settle(g)
				g.Turn.Step = model.StepAttack
				g.Stack = []model.Frame{{Kind: model.FrameTurn, Player: g.Turn.Player}}
				me, target := g.Players[0], g.Players[1]
				me.Role, me.Damage = model.RoleRemilia, tc.damage
				if tc.gungnir {
					me.Equipment = []string{model.CardGungnir}
				}
				target.Role, target.Revealed, target.Slot = model.RoleMarisa, true, me.Slot
				g.Players[2].Role = model.RoleKaguya
			})
			v := botView(t, f, f.submit(t, "", proto.ActionDTO{Type: proto.ActionState}), proto.RulesetDTO{Mode: "normal", Abilities: true})
			reveal := core.LegalAction{Type: proto.ActionReveal}
			choice := botChoice(t, policy, v)
			if !tc.allowed {
				lacks(t, v.Legal, reveal)
				f.rejectIllegal(t, v.PlayerID, reveal)
				if choice.Type != proto.ActionAttack {
					t.Fatalf("expected a hidden attack, got %s", encodeAction(choice))
				}
			} else {
				has(t, v.Legal, reveal)
				if choice.Type != proto.ActionReveal {
					t.Fatalf("expected to reveal for healing, got %s", encodeAction(choice))
				}
			}
			result := playBotChoice(t, f, v, choice)
			if result.State.Players[0].Revealed != tc.allowed {
				t.Fatalf("incorrect public identity after %s", encodeAction(choice))
			}
		})
	}
}

func TestBotAttackTieUsesRelativeSeats(t *testing.T) {
	policy := core.NewBotPolicy()
	f := newLegalFixture(t)
	rules := proto.RulesetDTO{Mode: "normal", Abilities: true}
	var preferred int
	for actor := range 3 {
		for i, ids := range [][3]string{{"a", "b", "c"}, {"z", "y", "x"}} {
			// Each relative seat is the hidden boss once; knowledge must change one choice.
			boss, neutral := (actor+1+i)%3, (actor+2-i)%3
			f.patch(t, func(g *model.Game) {
				settle(g)
				for i, p := range g.Players {
					p.ID, p.Slot = ids[i], 0
				}
				me := g.Players[actor]
				me.Role, me.Revealed = model.RoleMarisa, true
				me.Equipment = []string{"moriya_phoenix"} // Must pick one of two indistinguishable targets.
				g.Players[boss].Role = model.RoleRemilia
				g.Players[neutral].Role = model.RoleKanako
				g.Turn = model.TurnState{Player: me.ID, Step: model.StepAttack}
			})
			v := botView(t, f, f.submit(t, "", proto.ActionDTO{Type: proto.ActionState}), rules)
			for range 2 {
				a := botChoice(t, policy, v)
				if a.Type != proto.ActionAttack || len(a.Targets) != 1 {
					t.Fatalf("expected single attack, got %s", encodeAction(a))
				}
				offset := (slices.Index(ids[:], a.Targets[0]) - actor + 3) % 3
				if preferred == 0 {
					preferred = offset
				} else if offset != preferred {
					t.Fatalf("actor %s, candidates %v: targeted seat +%d instead of +%d", v.PlayerID, actionList(v.Legal), offset, preferred)
				}
				slices.Reverse(v.Legal)
			}
			// Private knowledge should break the tie, unlike IDs or enumeration order.
			v.Memory = core.DecisionMemory{Roles: map[string]string{ids[boss]: model.RoleRemilia}}
			if a := botChoice(t, policy, v); !slices.Equal(a.Targets, []string{ids[boss]}) {
				t.Fatalf("ignored known boss %s: %s", ids[boss], encodeAction(a))
			}
		}
	}
}

func TestBotUtsuhoHiddenSwapAndRescue(t *testing.T) {
	policy := core.NewBotPolicy()
	rules := proto.RulesetDTO{Mode: "normal", Abilities: true}
	var baseline core.DecisionView
	var first core.LegalAction
	for _, swap := range []bool{false, true} {
		f := newLegalFixture(t)
		f.patch(t, func(g *model.Game) {
			settle(g)
			g.Stack = []model.Frame{{Kind: model.FrameTurn, Player: g.Turn.Player}}
			me, hurt, other := g.Players[0], g.Players[1], g.Players[2]
			me.Role, me.Revealed = model.RoleUtsuho, true
			me.AddUse(content.AbilityUtsuhoNuclearRampage)
			hurt.Role, hurt.Damage = model.RoleCirno, 8
			other.Role, other.Slot = model.RoleReimu, hurt.Slot
			deck := g.Decks[model.DeckKleinji]
			hurt.Hand, deck.Cards = deck.Cards[:1], deck.Cards[1:]
			if swap {
				hurt.Role, other.Role = other.Role, hurt.Role
				hurt.Hand[0], deck.Cards[0] = deck.Cards[0], hurt.Hand[0]
				g.RNG.Seed++
			}
		})
		v := botView(t, f, f.submit(t, "", proto.ActionDTO{Type: proto.ActionState}), rules)
		a := botChoice(t, policy, v)
		if !swap {
			baseline, first = v, a
			if a.Ability != content.AbilityUtsuhoMegaFlare || a.Params["slot"] != "1" {
				t.Fatalf("expected flare on both opponents, got %s", encodeAction(a))
			}
		} else if !reflect.DeepEqual(v, baseline) || !reflect.DeepEqual(a, first) {
			t.Fatalf("hidden rescue, hand or future draws changed view, candidates or choice: %s vs %s", encodeAction(first), encodeAction(a))
		}
		r := playBotChoice(t, f, v, a)
		if swap {
			if r.Pending != nil || r.State.Players[1].Damage != 9 {
				t.Fatalf("nonlethal hit should resolve directly: %+v, pending %+v", r.State.Players[1], r.Pending)
			}
			continue
		}
		if r.Pending == nil || r.Pending.Player != "p-2" || r.State.Turn.Player != "p-1" {
			t.Fatalf("missing off-turn rescue: %+v", r.Pending)
		}
		rescue := botView(t, f, r, rules)
		r = playBotChoice(t, f, rescue, botChoice(t, policy, rescue))
		if p := r.State.Players[1]; !p.Alive || !p.Revealed || p.Damage != 0 || r.Pending != nil {
			t.Fatalf("rescue did not resolve: %+v, pending %+v", p, r.Pending)
		}
		resume := botView(t, f, r, rules)
		if resume.PlayerID != v.PlayerID || resume.State.Players[2].Damage != 1 {
			t.Fatalf("flare did not finish on original turn: %+v", resume.State)
		}
		playBotChoice(t, f, resume, botChoice(t, policy, resume))
	}
}
