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

// fixedAttack 在攻击步骤才指定骰流，与开局、移动的随机消费无关。
// 第一组 (2,2)，第二组 (3,6)；两名目标按座位顺序返回。
func fixedAttack(t *testing.T, role string) (*engine.Engine, *model.Game, *model.Player, *model.Player, *model.Player) {
	t.Helper()
	e := newEngine()
	g := prepareAttack(t, e, 7, 3, 0, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	a := playerByID(g, g.Turn.Player)
	others := otherPlayers(g, a.ID)
	first, second := playerByID(g, others[0]), playerByID(g, others[1])
	a.Role, a.Revealed = role, true
	first.Role, first.Slot = model.RoleYuyuko, 0
	second.Role, second.Slot = model.RoleKaguya, 0
	g.RNG = rng.New(1).State()
	return e, g, a, first, second
}

func assertVampireHeal(t *testing.T, events []model.Event, a *model.Player, amount, after int) {
	t.Helper()
	if a.Damage != after {
		t.Errorf("Remilia damage = %d, want %d", a.Damage, after)
	}
	if amount == 0 {
		assertEventCount(t, events, model.EventHeal, 0)
		return
	}
	assertEventCount(t, events, model.EventHeal, 1)
	heal, ok := findEvent(events, model.EventHeal)
	if !ok || heal.Data.Player != a.ID || heal.Data.By != a.ID || heal.Data.Cause != model.CauseAbility ||
		heal.Data.Amount == nil || *heal.Data.Amount != amount || heal.Data.After == nil || *heal.Data.After != after {
		t.Errorf("Vampire Fantasy = %+v, want amount=%d after=%d", heal.Data, amount, after)
	}
}

func TestAttack_VampireCountsDamagedOpponents(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		initial, immune            int
		hidden, disabled           bool
		first, second, heal, after int
	}{
		{name: "two_hits", initial: 5, first: 1, second: 1, heal: 4, after: 2},
		{name: "one_immune", initial: 5, immune: 1, second: 1, heal: 2, after: 4},
		{name: "only_self_damaged", initial: 5, immune: 2, after: 6},
		{name: "clamped", initial: 1, first: 1, second: 1, heal: 4, after: 0},
		{name: "hidden", initial: 5, hidden: true, first: 1, second: 1, after: 6},
		{name: "disabled", initial: 5, disabled: true, first: 1, second: 1, after: 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, g, a, first, second := fixedAttack(t, model.RoleRemilia)
			a.Damage, a.Revealed, g.Ruleset.Abilities = tc.initial, !tc.hidden, !tc.disabled
			a.Equipment = []string{model.CardMasterSpark, model.CardExpandedOnbashira}
			first.AttackImmuneUntilMove, second.AttackImmuneUntilMove = tc.immune >= 1, tc.immune == 2
			targets := []string{first.ID, second.ID}
			if !slices.ContainsFunc(e.LegalActions(g, a.ID), func(action engine.Action) bool {
				return action.Type == engine.ActionAttack && action.AttackAll && slices.Equal(action.Targets, targets)
			}) {
				t.Fatal("missing equipment attack_all")
			}
			events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, AttackAll: true, Targets: targets})
			assertEventCount(t, events, model.EventDiceRolled, 1)
			roll, ok := findEvent(events, model.EventDiceRolled)
			if !ok || roll.Data.D4 != 2 || roll.Data.D6 != 2 || g.RNG.Calls != 2 {
				t.Fatalf("roll = %+v, calls = %d, want one (2,2)", roll.Data, g.RNG.Calls)
			}
			if first.Damage != tc.first || second.Damage != tc.second || !slices.Equal(damageAmounts(events), []int{tc.first, tc.second, 1}) {
				t.Errorf("damages = %v, want %d, %d, 1", damageAmounts(events), tc.first, tc.second)
			}
			assertVampireHeal(t, events, a, tc.heal, tc.after)
			if a.Revealed == tc.hidden {
				t.Error("equipment attack changed identity visibility")
			}
		})
	}
}

func TestAttack_VampireCountsPlayersNotDamage(t *testing.T) {
	e, g, a, first, second := fixedAttack(t, model.RoleRemilia)
	a.Damage = 5
	a.Equipment = []string{model.CardMasterSpark, model.CardExpandedOnbashira, "moriya_hisou_sword"}
	first.Equipment = []string{model.CardHakureiPad}
	events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, AttackAll: true, Targets: []string{first.ID, second.ID}})
	if got := damageAmounts(events); !slices.Equal(got, []int{1, 2, 2}) {
		t.Fatalf("damages = %v, want 1, 2, 2", got)
	}
	assertVampireHeal(t, events, a, 4, 3)
}

func TestAttack_VampireAfterBareCounterAndLoot(t *testing.T) {
	e, g, a, youmu, victim := fixedAttack(t, model.RoleRemilia)
	a.Damage = 5
	a.Equipment = []string{model.CardMasterSpark, model.CardExpandedOnbashira}
	youmu.Role, youmu.Revealed = model.RoleYoumu, true
	youmu.Equipment = []string{model.CardPhoenix, "moriya_reaper_scythe"}
	victim.Role, victim.Damage = model.RoleReimu, 10
	victim.Equipment = []string{"moriya_hisou_sword"}
	start := len(g.Events)
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, AttackAll: true, Targets: []string{youmu.ID, victim.ID}})
	if g.Pending == nil || g.Pending.Player != youmu.ID || g.Pending.Context.Ability != content.AbilityYoumuSatelliteSlash ||
		youmu.Damage != 1 || victim.Damage != 10 || a.Damage != 5 {
		t.Fatalf("expected counter before the second hit: pending=%+v damage=%v", g.Pending, damageAmounts(g.Events[start:]))
	}
	// 每次回答都从存档恢复，外层攻击的命中人数不能丢失，也不能计入妖梦的反击。
	g, err := g.Clone()
	if err != nil {
		t.Fatal(err)
	}
	events := doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: youmu.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: new(true)}})
	counter, ok := findEvent(events, model.EventDamage)
	if !ok || counter.Data.Player != a.ID || counter.Data.By != youmu.ID || counter.Data.D4 != 3 || counter.Data.D6 != 6 ||
		counter.Data.Amount == nil || *counter.Data.Amount != 3 {
		t.Fatalf("bare counter = %+v, want (3,6) without Phoenix or +1", counter.Data)
	}
	if g.Pending == nil || g.Pending.Kind != model.PromptChooseEquipment || g.Pending.Player != a.ID || g.Pending.Context.Player != victim.ID {
		t.Fatalf("expected loot after counter, got %+v", g.Pending)
	}
	assertEventCount(t, g.Events[start:], model.EventHeal, 0)
	g, err = g.Clone()
	if err != nil {
		t.Fatal(err)
	}
	respondChoice(t, e, g, "moriya_hisou_sword")
	a = playerByID(g, a.ID)
	if !a.HasEquipment("moriya_hisou_sword") || !slices.Equal(damageAmounts(g.Events[start:]), []int{1, 3, 1, 1}) {
		t.Fatalf("loot = %v, damage = %v", a.Equipment, damageAmounts(g.Events[start:]))
	}
	assertEventCount(t, g.Events[start:], model.EventDiceRolled, 2)
	assertVampireHeal(t, g.Events[start:], a, 4, 5)
}

func TestAttack_CounterKillsGroupAttackerBeforeSelfHit(t *testing.T) {
	e, g, attacker, youmu, next := fixedAttack(t, model.RoleRemilia)
	attacker.Equipment = []string{model.CardMasterSpark, model.CardExpandedOnbashira}
	attacker.Damage = 10
	youmu.Role, youmu.Revealed = model.RoleYoumu, true
	next.Role = model.RoleReimu
	start := len(g.Events)
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: attacker.ID, AttackAll: true, Targets: []string{youmu.ID, next.ID}})
	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityYoumuSatelliteSlash {
		t.Fatalf("missing counter: %+v", g.Pending)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: youmu.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: new(true)}})
	if g.Pending == nil || g.Pending.Kind != model.PromptChooseEquipment || g.Pending.Player != youmu.ID {
		t.Fatalf("missing loot after counter: %+v", g.Pending)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: youmu.ID, PromptID: g.Pending.ID, Value: g.Pending.Options[0].Value})
	if attacker.Alive || attacker.Damage != 13 || next.Damage != 1 || !slices.Equal(damageAmounts(g.Events[start:]), []int{1, 3, 1}) {
		t.Fatalf("attacker=%+v, later target damage=%d, hits=%v", attacker, next.Damage, damageAmounts(g.Events[start:]))
	}
}

func TestAttack_AllDeathsSettleBeforeGameOver(t *testing.T) {
	for _, tc := range []struct {
		name                string
		reverse, lethalSelf bool
	}{
		{name: "seat_order"},
		{name: "reversed", reverse: true},
		{name: "both_camps_eliminated", reverse: true, lethalSelf: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, g, a, first, second := fixedAttack(t, model.RoleRemilia)
			a.Equipment = []string{model.CardMasterSpark, model.CardExpandedOnbashira}
			a.Damage = 5
			if tc.lethalSelf {
				a.Damage = 12
			}
			// 第一名死者已是最后一名自机；若按来包顺序处理，帕露西还能抢到首死。
			first.Role, first.Damage, first.Equipment = model.RoleReimu, 10, []string{model.CardOfferingBox}
			second.Role, second.Damage, second.Equipment = model.RoleParsee, 10, []string{model.CardPendulum}
			targets := []string{first.ID, second.ID}
			if tc.reverse {
				slices.Reverse(targets)
			}
			start := len(g.Events)
			doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: a.ID, AttackAll: true, Targets: targets})
			for _, victim := range []*model.Player{first, second} {
				p := g.Pending
				if p == nil || p.Kind != model.PromptChooseEquipment || p.Player != a.ID || p.Context.Player != victim.ID || victim.Alive || g.Result != nil {
					t.Fatalf("want loot from %s before game over, got %+v, result=%+v", victim.ID, p, g.Result)
				}
				card := victim.Equipment[0]
				doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: a.ID, PromptID: p.ID, Value: model.OptionValue{Str: card}})
			}
			events := g.Events[start:]
			assertEventCount(t, events, model.EventDiceRolled, 1)
			assertEventCount(t, events, model.EventGameOver, 1)
			if g.Phase != model.PhaseFinished || g.Result == nil || g.Result.Reason != model.ReasonJikiAllDead || g.Pending != nil || len(g.Stack) != 0 {
				t.Fatalf("incomplete settlement: result=%+v events=%v", g.Result, eventTypes(events))
			}
			if len(a.Kills) != 2 || a.Kills[0].Player != first.ID || a.Kills[0].PriorDeaths != 0 || a.Kills[1].Player != second.ID || a.Kills[1].PriorDeaths != 1 {
				t.Fatalf("kills = %+v, want both opponents in seat order, not self", a.Kills)
			}
			if events[len(events)-1].Type != model.EventGameOver || a.Alive == tc.lethalSelf {
				t.Fatalf("alive=%t, events=%v", a.Alive, eventTypes(events))
			}
			winners := g.Result.Winners
			if tc.lethalSelf {
				assertEventCount(t, events, model.EventDied, 3)
				assertVampireHeal(t, events, a, 0, 13)
				if len(winners) != 1 || winners[0].Player != a.ID || winners[0].Camp != model.CampBoss {
					t.Errorf("winners = %+v, want only BOSS after both camps fall", winners)
				}
			} else {
				assertEventCount(t, events, model.EventDied, 2)
				assertVampireHeal(t, events, a, 4, 2)
				if len(winners) != 1 || winners[0].Player != a.ID || !a.HasEquipment(model.CardOfferingBox) || !a.HasEquipment(model.CardPendulum) {
					t.Errorf("winners=%+v loot=%v, want Remilia alone with both items", winners, a.Equipment)
				}
			}
		})
	}
}

func TestAttack_AllRejectsDuplicateTargets(t *testing.T) {
	e, g, a, first, _ := fixedAttack(t, model.RoleRemilia)
	a.Equipment = []string{model.CardMasterSpark}
	seq, state, start := g.Seq, g.RNG, len(g.Events)
	_, err := e.Do(g, engine.Action{Type: engine.ActionAttack, From: a.ID, AttackAll: true, Targets: []string{first.ID, first.ID}})
	if !errors.Is(err, engine.ErrIllegalAction) || g.Seq != seq || g.RNG != state || len(g.Events) != start {
		t.Fatalf("duplicate targets: err=%v seq=%d events=%v", err, g.Seq, eventTypes(g.Events[start:]))
	}
}
