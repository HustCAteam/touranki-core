package engine_test

import (
	"errors"
	"slices"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
)

func TestAttack_EquipmentOnMatchingDice(t *testing.T) {
	for _, tc := range []struct {
		name, role         string
		equipment          []string
		revealed, defended bool
		want               int
	}{
		{name: "no_bonus"},
		{name: "onbashira", equipment: []string{model.CardExpandedOnbashira}, want: 1},
		{name: "scythe", equipment: []string{"moriya_reaper_scythe"}, want: 1},
		{name: "sword", equipment: []string{"moriya_hisou_sword"}, want: 1},
		{name: "stacked", equipment: []string{model.CardExpandedOnbashira, "moriya_reaper_scythe", "moriya_hisou_sword"}, want: 3},
		{name: "negative_bonus", equipment: []string{model.CardHakureiPad}},
		{name: "bonus_cancelled", equipment: []string{model.CardExpandedOnbashira, model.CardHakureiPad}},
		{name: "defended", equipment: []string{model.CardExpandedOnbashira}, defended: true},
		{name: "gungnir_hidden", equipment: []string{model.CardGungnir}},
		{name: "gungnir_remilia", equipment: []string{model.CardGungnir}, revealed: true, want: 2},
		{name: "gungnir_jiki", role: model.RoleReimu, equipment: []string{model.CardGungnir}, revealed: true, want: 2},
		{name: "gungnir_other_boss", role: model.RoleYukari, equipment: []string{model.CardGungnir}, revealed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, g, a, target, _ := fixedAttack(t, model.RoleRemilia)
			g.Ruleset.Abilities = false
			if tc.role != "" {
				a.Role = tc.role
			}
			a.Equipment, a.Revealed = tc.equipment, tc.revealed
			if tc.defended {
				target.Equipment = []string{model.CardHakureiPad}
			}
			events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, Targets: []string{target.ID}})
			damage, ok := findEvent(events, model.EventDamage)
			if !ok || damage.Data.D4 != 2 || damage.Data.D6 != 2 || damage.Data.Amount == nil || *damage.Data.Amount != tc.want || target.Damage != tc.want {
				t.Errorf("damage = %+v, target = %d, want (2,2) for %d", damage.Data, target.Damage, tc.want)
			}
		})
	}
}

func TestAttack_PhoenixUsesOnlyD4(t *testing.T) {
	e, g, a, target, _ := fixedAttack(t, model.RoleReimu)
	a.Revealed = false
	a.Equipment = []string{model.CardPhoenix, model.CardExpandedOnbashira}
	events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, Targets: []string{target.ID}})
	roll, ok := findEvent(events, model.EventDiceRolled)
	if !ok || roll.Data.D4 != 2 || roll.Data.D6 != 0 || g.RNG.Calls != 1 || target.Damage != 3 || g.Pending != nil {
		t.Fatalf("Phoenix roll=%+v, calls=%d, damage=%d, pending=%+v", roll.Data, g.RNG.Calls, target.Damage, g.Pending)
	}
}

func TestAttack_ReimuPassOrMatchDice(t *testing.T) {
	for _, tc := range []struct {
		name             string
		pass             bool
		d6, damage, uses int
	}{
		{name: "pass", pass: true, d6: 4, damage: 3},
		{name: "match_d4", d6: 2, damage: 1, uses: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, g, a, target, _ := fixedAttack(t, model.RoleReimu)
			a.Equipment = []string{model.CardExpandedOnbashira}
			g.RNG = rng.New(3).State() // (2,4)
			doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, Targets: []string{target.ID}})
			p := g.Pending
			if p == nil || p.Kind != model.PromptChooseDice || p.Context.Ability != content.AbilityReimuDreamSeal || !p.AllowPass || p.Context.D4 != 2 || p.Context.D6 != 4 {
				t.Fatalf("expected optional dice edit, got %+v", p)
			}
			choices := e.LegalActions(g, a.ID)
			i := slices.IndexFunc(choices, func(c engine.Action) bool {
				if tc.pass {
					return c.Type == engine.ActionPass && c.PromptID == p.ID
				}
				return c.Type == engine.ActionRespond && c.Value.Dice != nil && c.Value.Dice.Die == model.DieD6 && c.Value.Dice.Face == tc.d6
			})
			if i < 0 {
				t.Fatalf("missing dice action in %+v", choices)
			}
			before := g.RNG
			events := doOK(t, e, g, choices[i])
			damage, ok := findEvent(events, model.EventDamage)
			if !ok || damage.Data.D4 != 2 || damage.Data.D6 != tc.d6 || target.Damage != tc.damage || a.Uses(content.AbilityReimuDreamSeal) != tc.uses || g.RNG != before {
				t.Fatalf("damage=%+v target=%d uses=%v, want (2,%d) for %d and %d uses without reroll", damage.Data, target.Damage, a.AbilityUses, tc.d6, tc.damage, tc.uses)
			}
		})
	}
}

func TestAttack_ReactionsRequireEnabledRevealedRole(t *testing.T) {
	for _, role := range []string{model.RoleReimu, model.RoleSanae, model.RoleKomachi} {
		for _, mode := range []string{"hidden", "disabled"} {
			t.Run(role+"/"+mode, func(t *testing.T) {
				e, g, a, youmu, _ := fixedAttack(t, role)
				g.Ruleset.Abilities = mode != "disabled"
				a.Revealed = mode != "hidden"
				a.Equipment = []string{model.CardExpandedOnbashira}
				youmu.Role, youmu.Revealed = model.RoleYoumu, a.Revealed
				doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, Targets: []string{youmu.ID}})
				if g.Pending != nil || g.Turn.Player == a.ID || youmu.Damage != 1 || a.Damage != 0 {
					t.Fatalf("expected one ordinary hit, pending=%+v turn=%s damage=%d/%d", g.Pending, g.Turn.Player, a.Damage, youmu.Damage)
				}
			})
		}
	}
}

func TestAttack_SanaeReplacementRechecksPermission(t *testing.T) {
	e, g, a, first, second := fixedAttack(t, model.RoleSanae)
	a.Equipment = []string{model.CardMasterSpark, model.CardExpandedOnbashira}
	second.Damage = 5
	start := len(g.Events)
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, AttackAll: true, Targets: []string{first.ID, second.ID}})
	if g.Pending == nil || g.Pending.Kind != model.PromptYesNo || g.Pending.Context.Ability != content.AbilitySanaeMiracleFruit {
		t.Fatalf("missing Sanae prompt: %+v", g.Pending)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: a.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: new(true)}})
	p := g.Pending
	if p == nil || p.Kind != model.PromptChoosePlayer || p.Context.Ability != content.AbilitySanaeMiracleFruit {
		t.Fatalf("missing heal target prompt: %+v", p)
	}
	answer := engine.Action{Type: engine.ActionRespond, From: a.ID, PromptID: p.ID, Value: model.OptionValue{Str: second.ID}}
	seq, state, count := g.Seq, g.RNG, len(g.Events)
	for _, disabled := range []bool{false, true} {
		a.Revealed, g.Ruleset.Abilities = disabled, !disabled
		if slices.ContainsFunc(e.LegalActions(g, a.ID), func(c engine.Action) bool { return c.Type == engine.ActionRespond }) {
			t.Fatalf("unauthorized heal listed (disabled=%t)", disabled)
		}
		if _, err := e.Do(g, answer); err == nil || g.Seq != seq || g.RNG != state || g.Pending != p || len(g.Events) != count || a.Uses(content.AbilitySanaeMiracleFruit) != 0 || second.Damage != 5 {
			t.Fatalf("unauthorized heal changed state (disabled=%t): err=%v pending=%+v", disabled, err, g.Pending)
		}
	}
	a.Revealed, g.Ruleset.Abilities = true, true
	doOK(t, e, g, answer)
	assertEventCount(t, g.Events[start:], model.EventDamage, 0)
	assertEventCount(t, g.Events[start:], model.EventHeal, 1)
	if second.Damage != 4 || a.Damage != 0 || first.Damage != 0 || a.Uses(content.AbilitySanaeMiracleFruit) != 1 || g.RNG != state {
		t.Fatalf("Sanae replacement: damage=%d/%d/%d uses=%v", a.Damage, first.Damage, second.Damage, a.AbilityUses)
	}
}

func TestAttack_YoumuCannotCounterSelf(t *testing.T) {
	e, g, a, first, second := fixedAttack(t, model.RoleYoumu)
	a.Equipment = []string{model.CardMasterSpark, model.CardExpandedOnbashira}
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, AttackAll: true, Targets: []string{first.ID, second.ID}})
	if a.Damage != 1 || g.Pending != nil || g.Turn.Player == a.ID {
		t.Fatalf("self-hit should end turn without counter, damage=%d pending=%+v", a.Damage, g.Pending)
	}
}

func TestAttack_KomachiSecondStrikeKeepsEquipment(t *testing.T) {
	e, g, a, target, other := fixedAttack(t, model.RoleKomachi)
	a.Equipment = []string{model.CardExpandedOnbashira}
	start := len(g.Events)
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, Targets: []string{target.ID}})
	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityKomachiHiganRetour || g.Pending.Context.Player != target.ID || target.Damage != 1 {
		t.Fatalf("expected second strike against %s after first hit, got %+v", target.ID, g.Pending)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: a.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: new(true)}})
	assertEventCount(t, g.Events[start:], model.EventDiceRolled, 2)
	if a.Damage != 2 || target.Damage != 5 || other.Damage != 0 || g.Pending != nil || g.Turn.Player == a.ID || a.Uses(content.AbilityKomachiHiganRetour) != 1 {
		t.Fatalf("expected cost 2 and one follow-up for |3-6|+1, damage=%v pending=%+v", damageAmounts(g.Events[start:]), g.Pending)
	}
}

func TestAttack_YukariRangeRequiresEnabledRevealedRole(t *testing.T) {
	for _, mode := range []string{"hidden", "disabled", "active"} {
		t.Run(mode, func(t *testing.T) {
			e, g, a, target, _ := fixedAttack(t, model.RoleYukari)
			a.Revealed, g.Ruleset.Abilities = mode != "hidden", mode != "disabled"
			a.Equipment = []string{model.CardExpandedOnbashira}
			target.Slot = outsideArea(t, a.Slot)
			listed := slices.ContainsFunc(e.LegalActions(g, a.ID), func(c engine.Action) bool {
				return c.Type == engine.ActionAttack && slices.Contains(c.Targets, target.ID)
			})
			_, err := e.Do(g, engine.Action{Type: engine.ActionAttack, From: a.ID, Targets: []string{target.ID}})
			if mode == "active" {
				if !listed || err != nil || target.Damage != 1 {
					t.Fatalf("range extension: listed=%v err=%v damage=%d", listed, err, target.Damage)
				}
			} else if listed || !errors.Is(err, engine.ErrIllegalAction) || target.Damage != 0 {
				t.Fatalf("unauthorized range extension: listed=%v err=%v damage=%d", listed, err, target.Damage)
			}
		})
	}
}

func TestAttack_MarisaSkillIsNotMasterSparkEquipment(t *testing.T) {
	for _, mode := range []string{"hidden", "disabled", "active"} {
		t.Run(mode, func(t *testing.T) {
			e, g, prev, _, _ := fixedAttack(t, model.RoleRemilia)
			a := g.Players[(prev.Seat+1)%len(g.Players)]
			a.Role, a.Revealed, g.Ruleset.Abilities = model.RoleMarisa, mode != "hidden", mode != "disabled"
			a.Equipment = []string{model.CardMasterSpark, model.CardExpandedOnbashira}
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: prev.ID})
			if mode == "active" {
				if g.Pending == nil || g.Pending.Player != a.ID || g.Pending.Context.Ability != content.AbilityMarisaMasterSpark {
					t.Fatalf("missing Marisa skill window: %+v", g.Pending)
				}
				doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: a.ID, PromptID: g.Pending.ID})
			}
			if g.Pending != nil || g.Turn.Step != model.StepMove {
				t.Fatalf("unexpected turn-start prompt: %+v", g.Pending)
			}
			playMove(t, e, g)
			a.Slot = 0
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: a.ID})
			g.RNG = rng.New(1).State()
			doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, AttackAll: true, Targets: otherPlayers(g, a.ID)})
			if a.Damage != 1 || prev.Damage != 1 || a.Uses(content.AbilityMarisaMasterSpark) != 0 || a.Progress(content.AbilityMarisaMasterSpark) != 0 {
				t.Fatalf("equipment attack used role skill: damage=%d/%d uses=%v progress=%v", a.Damage, prev.Damage, a.AbilityUses, a.AbilityProgress)
			}
		})
	}
}
