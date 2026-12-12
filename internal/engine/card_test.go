package engine_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
)

// 本文件验收「需要目标选择的卡牌效果」：引擎挂起 choose_player / choose_equipment，
// 玩家回应后把选择交回同一张卡的 handler（见 engine 的 askCard / applyCardChoice）。

// drawCard 把某卡组的牌序钉成一张已知卡，然后由当前回合玩家在该场所抽牌。
//
// 返回值：本次区域动作产生的事件。
func drawCard(t *testing.T, e *engine.Engine, g *model.Game, deck model.DeckID, cardID string) []model.Event {
	t.Helper()
	for i := range g.Decks {
		if g.Decks[i].ID == deck {
			g.Decks[i].Cards = []string{cardID}
		}
	}
	place := model.PlaceHakurei
	if deck == model.DeckMoriya {
		place = model.PlaceMoriya
	}
	return doOK(t, e, g, engine.Action{
		Type: engine.ActionArea, From: g.Turn.Player, Place: place,
	})
}

// respondChoice 回应当前待处理选择；want 非空时选该候选，否则取第一个选项。
func respondChoice(t *testing.T, e *engine.Engine, g *model.Game, want ...string) {
	t.Helper()
	if g.Pending == nil {
		t.Fatalf("expected a pending choice, got none")
	}
	if g.Pending.Player != g.Turn.Player {
		t.Errorf("pending player = %q, want the drawer %q", g.Pending.Player, g.Turn.Player)
	}
	value := g.Pending.Options[0].Value
	if len(want) > 0 && want[0] != "" {
		found := false
		for _, option := range g.Pending.Options {
			if option.Value.Str == want[0] {
				value = option.Value
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("候选 %q 不在 %+v 中", want[0], g.Pending.Options)
		}
	}
	doOK(t, e, g, engine.Action{
		Type: engine.ActionRespond, From: g.Pending.Player, PromptID: g.Pending.ID, Value: value,
	})
	if g.Pending != nil {
		t.Fatalf("pending = %+v, want nil after responding", g.Pending)
	}
}

// TestCards_TargetChoices 逐张验收需要目标选择的卡面效果。
func TestCards_TargetChoices(t *testing.T) {
	ruleset := model.Ruleset{Mode: model.ModeNormal, Abilities: false}

	t.Run("永远亭的治疗：回复 1d6", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 11, 3, model.PlaceHakurei, ruleset)
		drawer := g.Turn.Player
		others := otherPlayers(g, drawer)
		setDamage(t, g, others[0], 4)

		events := drawCard(t, e, g, model.DeckHakurei, "hakurei_eientei_heal")
		if _, ok := findEvent(events, model.EventCardDrawn); !ok {
			t.Fatalf("missing card_drawn in %v", eventTypes(events))
		}
		if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer {
			t.Fatalf("pending = %+v, want choose_player", g.Pending)
		}
		respondChoice(t, e, g, others[0])

		if got := playerByID(g, others[0]).Damage; got >= 4 {
			t.Errorf("target damage = %d, want < 4（回复 1d6）", got)
		}
		if got := playerByID(g, drawer).Damage; got != 0 {
			t.Errorf("drawer damage = %d, want 0（对自己无效果）", got)
		}
	})

	t.Run("永远亭的医疗事故：把伤害值调到 7", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 12, 3, model.PlaceHakurei, ruleset)
		drawer := g.Turn.Player
		target := otherPlayers(g, drawer)[0]
		setDamage(t, g, target, 2)

		drawCard(t, e, g, model.DeckHakurei, "hakurei_eientei_malpractice")
		respondChoice(t, e, g, target)

		if got := playerByID(g, target).Damage; got != 7 {
			t.Errorf("target damage = %d, want 7", got)
		}
	})

	t.Run("Servant flier：2 点伤害 + 自己回复 1 点", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 13, 3, model.PlaceMoriya, ruleset)
		drawer := g.Turn.Player
		target := otherPlayers(g, drawer)[0]
		setDamage(t, g, drawer, 3)
		setDamage(t, g, target, 0)

		drawCard(t, e, g, model.DeckMoriya, "moriya_servant_flier")
		respondChoice(t, e, g, target)

		if got := playerByID(g, target).Damage; got != 2 {
			t.Errorf("target damage = %d, want 2", got)
		}
		if got := playerByID(g, drawer).Damage; got != 2 {
			t.Errorf("drawer damage = %d, want 2（3 点被回复 1 点）", got)
		}
	})

	t.Run("Servant flier：溢出伤害仍完成回复与场所结算", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 131, 4, model.PlaceMoriya, ruleset)
		drawer := g.Turn.Player
		others := otherPlayers(g, drawer)
		target := others[0]
		// 固定为三阵营都仍有人存活，避免目标死亡恰好触发阵营全灭而提前结束对局。
		playerByID(g, drawer).Role = model.RoleReimu
		playerByID(g, target).Role = model.RoleCirno
		playerByID(g, others[1]).Role = model.RoleRemilia
		playerByID(g, others[2]).Role = model.RoleYoumu
		targetPlayer := playerByID(g, target)
		role, ok := content.Roles()[targetPlayer.Role]
		if !ok {
			t.Fatalf("unknown target role %q", targetPlayer.Role)
		}
		setDamage(t, g, drawer, 3)
		setDamage(t, g, target, role.HP-1)

		drawCard(t, e, g, model.DeckMoriya, "moriya_servant_flier")
		respondChoice(t, e, g, target)

		if targetPlayer.Alive {
			t.Error("target survived lethal overflow damage")
		}
		if got := playerByID(g, drawer).Damage; got != 2 {
			t.Errorf("drawer damage = %d, want 2（致死伤害后仍应回复 1 点）", got)
		}
		deck := g.Decks[model.DeckMoriya]
		if len(deck.Discard) != 1 || deck.Discard[0] != "moriya_servant_flier" {
			t.Errorf("discard = %v, want resolved Servant flier", deck.Discard)
		}
		if g.Phase == model.PhaseRunning && g.Turn.Step != model.StepAttack {
			t.Errorf("step = %q, want attack after lethal card resolution", g.Turn.Step)
		}
	})

	t.Run("Servant flier：致死触发终局前仍完成弃牌", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 132, 3, model.PlaceMoriya, ruleset)
		drawer := g.Turn.Player
		others := otherPlayers(g, drawer)
		target := others[0]
		playerByID(g, drawer).Role = model.RoleReimu
		playerByID(g, target).Role = model.RoleRemilia
		playerByID(g, others[1]).Role = model.RoleCirno
		targetPlayer := playerByID(g, target)
		role := content.Roles()[targetPlayer.Role]
		setDamage(t, g, drawer, 3)
		setDamage(t, g, target, role.HP-1)

		drawCard(t, e, g, model.DeckMoriya, "moriya_servant_flier")
		pending := g.Pending
		if pending == nil {
			t.Fatal("expected target choice")
		}
		events := doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: pending.Player,
			PromptID: pending.ID, Value: model.OptionValue{Str: target},
		})
		confirm := g.Pending
		if confirm == nil || confirm.Kind != model.PromptYesNo || confirm.Player != target {
			t.Fatalf("pending = %+v, want lethal Remilia reveal choice", confirm)
		}
		events = append(events, doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: confirm.Player,
			PromptID: confirm.ID, Value: model.OptionValue{Bool: new(false)},
		})...)

		if g.Phase != model.PhaseFinished {
			t.Errorf("phase = %q, want finished after sole boss camp member dies", g.Phase)
		}
		if got := playerByID(g, drawer).Damage; got != 2 {
			t.Errorf("drawer damage = %d, want 2（终局前仍应回复 1 点）", got)
		}
		deck := g.Decks[model.DeckMoriya]
		if len(deck.Discard) != 1 || deck.Discard[0] != "moriya_servant_flier" {
			t.Errorf("discard = %v, want resolved Servant flier before game over", deck.Discard)
		}
		if _, ok := findEvent(events, model.EventCardResolved); !ok {
			t.Errorf("missing card_resolved before game over in %v", eventTypes(events))
		}
	})

	t.Run("出现失误的小恶魔：交出一件装备", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 14, 3, model.PlaceMoriya, ruleset)
		drawer := g.Turn.Player
		target := otherPlayers(g, drawer)[0]
		playerByID(g, drawer).Equipment = []string{"moriya_reaper_scythe"}

		drawCard(t, e, g, model.DeckMoriya, "moriya_little_devil")
		respondChoice(t, e, g, target)

		if got := playerByID(g, drawer).HasEquipment("moriya_reaper_scythe"); got {
			t.Error("drawer still holds the equipment")
		}
		if !playerByID(g, target).HasEquipment("moriya_reaper_scythe") {
			t.Error("target did not receive the equipment")
		}
	})

	t.Run("帕秋莉的大魔法：自己与目标各受 2 点", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 15, 3, model.PlaceMoriya, ruleset)
		drawer := g.Turn.Player
		target := otherPlayers(g, drawer)[0]

		drawCard(t, e, g, model.DeckMoriya, "moriya_patchouli_magic")
		respondChoice(t, e, g, target)

		if got := playerByID(g, drawer).Damage; got != 2 {
			t.Errorf("drawer damage = %d, want 2", got)
		}
		if got := playerByID(g, target).Damage; got != 2 {
			t.Errorf("target damage = %d, want 2", got)
		}
	})

	t.Run("诅咒的毒人偶：骰子决定谁受 3 点", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 16, 3, model.PlaceMoriya, ruleset)
		drawer := g.Turn.Player
		target := otherPlayers(g, drawer)[0]

		drawCard(t, e, g, model.DeckMoriya, "moriya_cursed_doll")
		respondChoice(t, e, g, target)

		drawerDamage := playerByID(g, drawer).Damage
		targetDamage := playerByID(g, target).Damage
		if drawerDamage+targetDamage != 3 {
			t.Errorf("damage = drawer %d + target %d, want exactly 3", drawerDamage, targetDamage)
		}
		if drawerDamage != 0 && targetDamage != 0 {
			t.Errorf("both took damage: drawer %d, target %d", drawerDamage, targetDamage)
		}
	})

	t.Run("辉夜的宝物收集：夺取场上的一件装备", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 17, 3, model.PlaceMoriya, ruleset)
		drawer := g.Turn.Player
		others := otherPlayers(g, drawer)
		playerByID(g, others[0]).Equipment = []string{"moriya_reaper_scythe"}
		playerByID(g, others[1]).Equipment = []string{"moriya_hisou_sword"}

		drawCard(t, e, g, model.DeckMoriya, "moriya_kaguya_treasure")
		if g.Pending == nil || g.Pending.Kind != model.PromptYesNo {
			t.Fatalf("pending = %+v, want optional yes_no", g.Pending)
		}
		pending := g.Pending
		doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: pending.Player,
			PromptID: pending.ID, Value: pending.Options[0].Value,
		})
		if g.Pending == nil || g.Pending.Kind != model.PromptChooseEquipment {
			t.Fatalf("pending = %+v, want choose_equipment", g.Pending)
		}
		taken := g.Pending.Options[0].Value.Str
		respondChoice(t, e, g)
		if !playerByID(g, drawer).HasEquipment(taken) {
			t.Errorf("drawer did not gain %q", taken)
		}
		if got := len(playerByID(g, drawer).Equipment); got != 1 {
			t.Errorf("drawer equipment = %d, want 1", got)
		}
		for _, other := range others {
			if playerByID(g, other).HasEquipment(taken) {
				t.Errorf("holder %s kept %q", other, taken)
			}
		}
	})
}

func TestCardRevealConditions(t *testing.T) {
	for _, tc := range []struct {
		role   string
		card   string
		deck   model.DeckID
		place  model.PlaceID
		damage int
		offer  bool
	}{
		{model.RoleYoumu, "hakurei_shaved_ice", model.DeckHakurei, model.PlaceHakurei, 3, false},
		{model.RoleYoumu, "hakurei_incident_resolved", model.DeckHakurei, model.PlaceHakurei, 7, false},
		{model.RoleYoumu, "hakurei_incident_resolved", model.DeckHakurei, model.PlaceHakurei, 8, true},
		{model.RoleRemilia, "hakurei_shaved_ice", model.DeckHakurei, model.PlaceHakurei, 3, false},
		{model.RoleRemilia, "moriya_incident_occurs", model.DeckMoriya, model.PlaceMoriya, 8, false},
		{model.RoleRemilia, "moriya_incident_occurs", model.DeckMoriya, model.PlaceMoriya, 9, true},
		{model.RoleRemilia, "hakurei_satori_third_eye", model.DeckHakurei, model.PlaceHakurei, 3, false},
	} {
		t.Run(tc.card, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 18, 3, tc.place, model.Ruleset{Mode: model.ModeNormal})
			me := playerByID(g, g.Turn.Player)
			me.Role, me.Damage, me.Revealed = tc.role, tc.damage, false
			drawCard(t, e, g, tc.deck, tc.card)
			if tc.offer {
				if g.Pending == nil || g.Pending.Kind != model.PromptYesNo {
					t.Fatalf("damage=%d pending=%+v, want reveal choice", tc.damage, g.Pending)
				}
				doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: me.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: new(true)}})
				if !me.Revealed || me.Damage != 0 {
					t.Fatalf("reveal and reset: revealed=%t damage=%d", me.Revealed, me.Damage)
				}
			} else if tc.card == "hakurei_satori_third_eye" {
				if g.Pending != nil || !me.Revealed || me.Damage != tc.damage {
					t.Fatalf("forced reveal: pending=%+v revealed=%t damage=%d", g.Pending, me.Revealed, me.Damage)
				}
			} else {
				discardIneffective(t, e, g, tc.deck, tc.card, "公开身份")
				if me.Revealed || me.Damage != tc.damage {
					t.Fatalf("unexpected card outcome: revealed=%t damage=%d", me.Revealed, me.Damage)
				}
			}
		})
	}
}

func TestRemiliaMustStillHaveNineDamageWhenRevealing(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 18, 3, model.PlaceHakurei, model.Ruleset{Mode: model.ModeNormal})
	me := playerByID(g, g.Turn.Player)
	me.Role, me.Damage, me.Revealed = model.RoleRemilia, 10, false
	drawCard(t, e, g, model.DeckHakurei, "hakurei_sake")
	if me.Damage != 8 {
		t.Fatalf("damage after healing = %d", me.Damage)
	}
	if _, err := e.Do(g, engine.Action{Type: engine.ActionReveal, From: me.ID}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Fatalf("earlier damage should not unlock reveal after healing: %v", err)
	}
}

func TestServantFlierSelfDamageAllowsCirnoRescueBeforeHeal(t *testing.T) {
	for _, rescue := range []bool{true, false} {
		e := newEngine()
		g := prepareTurn(t, e, 21, 3, model.PlaceMoriya, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
		me := playerByID(g, g.Turn.Player)
		others := otherPlayers(g, me.ID)
		me.Role, me.Revealed, me.Damage = model.RoleCirno, false, 7
		forceRole(g, others[0], model.RoleReimu)
		forceRole(g, others[1], model.RoleRemilia)
		drawCard(t, e, g, model.DeckMoriya, "moriya_servant_flier")
		events := doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: me.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Str: me.ID}})
		assertEventCount(t, events, model.EventHeal, 0)
		if g.Pending == nil || g.Pending.Context.Ability != content.AbilityCirnoFreezeAtmosphere || !me.Alive || me.Damage != 9 {
			t.Fatalf("missed rescue: pending=%+v damage=%d alive=%t", g.Pending, me.Damage, me.Alive)
		}
		doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: me.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: &rescue}})
		if me.Alive != rescue || (rescue && (!me.Revealed || me.Damage != 0)) || (!rescue && me.Damage != 9) {
			t.Fatalf("rescue=%t, Cirno=%+v", rescue, me)
		}
	}
}

func TestHealChecksYukariReveal(t *testing.T) {
	for _, tc := range []struct {
		name            string
		place           model.PlaceID
		initial, want   int
		enabled, reveal bool
	}{
		{"eientei_to_9", model.PlaceEientei, 10, 9, true, true},
		{"sake_to_8", model.PlaceHakurei, 10, 8, true, true},
		{"below_window", model.PlaceHakurei, 9, 7, true, false},
		{"disabled", model.PlaceHakurei, 10, 8, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 21, 3, tc.place, model.Ruleset{Mode: model.ModeNormal, Abilities: true, RevealCondition: tc.enabled})
			p := playerByID(g, g.Turn.Player)
			p.Role, p.Revealed, p.Damage = model.RoleYukari, false, tc.initial
			if tc.place == model.PlaceEientei {
				doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: p.ID, Place: tc.place, Target: p.ID, AreaMode: engine.AreaHeal})
			} else {
				drawCard(t, e, g, model.DeckHakurei, "hakurei_sake")
			}
			if p.Damage != tc.want || p.Revealed != tc.reveal || p.ForcedReveal != tc.reveal {
				t.Fatalf("Yukari after heal: %+v", p)
			}
		})
	}
}

func TestLastJudgementResolvedBeforeGameOverAfterEirinMirror(t *testing.T) {
	const card = "hakurei_last_judgement"
	for _, place := range []model.PlaceID{model.PlaceHakurei, model.PlaceHumanVillage} {
		for _, accept := range []bool{false, true} {
			e := newEngine()
			g := prepareTurn(t, e, 21, 3, place, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
			owner := g.Turn.Player
			others := otherPlayers(g, owner)
			forceRole(g, owner, model.RoleReimu)
			boss, eirin := playerByID(g, others[0]), playerByID(g, others[1])
			boss.Role, boss.Damage = model.RoleRemilia, 12
			eirin.Role, eirin.Revealed = model.RoleEirin, true
			deck := g.Decks[model.DeckHakurei]
			deck.Cards = []string{card}
			start := len(g.Events)
			doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: owner, Place: place, Deck: deck.ID})
			if g.Pending == nil || g.Pending.Player != eirin.ID || g.Pending.Context.Reason != "eirin_mirror" || len(deck.Discard) != 0 {
				t.Fatalf("missing mirror before discard: %+v", g.Pending)
			}
			doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: eirin.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: &accept}})
			events := g.Events[start:]
			assertEventCount(t, events, model.EventCardResolved, 1)
			ev, ok := findEvent(events, model.EventCardResolved)
			if !ok || ev.Data.Player != owner || ev.Data.Card.ID != card || !slices.Equal(deck.Discard, []string{card}) ||
				g.Phase != model.PhaseFinished || events[len(events)-1].Type != model.EventGameOver || (eirin.Damage == 2) != accept {
				t.Fatalf("place=%s accept=%t discard=%v events=%v", place, accept, deck.Discard, eventTypes(events))
			}
		}
	}
}

func TestHiddenRevealEligibilityDoesNotLeakInPublicResolution(t *testing.T) {
	for _, tc := range []struct{ card, eligible, ineligible string }{
		{"hakurei_shaved_ice", model.RoleCirno, model.RoleRemilia},
		{"hakurei_incident_resolved", model.RoleReimu, model.RoleKaguya},
		{"moriya_incident_occurs", model.RoleYukari, model.RoleReimu},
	} {
		t.Run(tc.card, func(t *testing.T) {
			e := newEngine()
			card := content.Cards()[tc.card]
			resolve := func(role string, kind model.PromptKind) []model.Event {
				g := prepareTurn(t, e, 21, 3, model.PlaceID(card.Deck), model.Ruleset{Mode: model.ModeNormal})
				me := playerByID(g, g.Turn.Player)
				me.Role, me.Revealed = role, false
				drawCard(t, e, g, card.Deck, tc.card)
				p := g.Pending
				if p == nil || p.Kind != kind {
					t.Fatalf("%s: pending=%+v want %s", role, p, kind)
				}
				value := p.Options[0].Value
				if kind == model.PromptYesNo {
					value = model.OptionValue{Bool: new(false)}
				}
				events := doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: me.ID, PromptID: p.ID, Value: value})
				if me.Revealed || len(events) != 1 || events[0].Type != model.EventCardResolved || events[0].Visibility != model.VisibilityPublic {
					t.Fatalf("unexpected public resolution: %+v", events)
				}
				return events
			}
			declined := resolve(tc.eligible, model.PromptYesNo)
			discarded := resolve(tc.ineligible, model.PromptDiscardCard)
			if !reflect.DeepEqual(declined, discarded) {
				t.Fatalf("identity exposed: declined=%+v, discarded=%+v", declined, discarded)
			}
		})
	}
}

func TestEienteiHealSinglePublicRoll(t *testing.T) {
	for _, state := range []string{"healthy", "immune", "injured"} {
		t.Run(state, func(t *testing.T) {
			const card = "hakurei_eientei_heal"
			e := newEngine()
			g := prepareTurn(t, e, 21, 3, model.PlaceHakurei, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
			owner := g.Turn.Player
			others := otherPlayers(g, owner)
			forceRole(g, owner, model.RoleReimu)
			target := playerByID(g, others[0])
			target.Role, target.Revealed = model.RoleRemilia, false
			forceRole(g, others[1], model.RoleKaguya)
			if state == "immune" {
				target.Role, target.Revealed = model.RoleEirin, true
				setDamage(t, g, others[1], 4)
			} else if state == "injured" {
				target.Damage = 8
			}
			start := len(g.Events)
			drawCard(t, e, g, model.DeckHakurei, card)
			if state != "healthy" {
				doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: owner, PromptID: g.Pending.ID, Value: model.OptionValue{Str: target.ID}})
			}
			roll, ok := findEvent(g.Events[start:], model.EventDiceRolled)
			if !ok || roll.Visibility != model.VisibilityPublic || roll.Data.Player != owner || roll.Data.CardID != card ||
				roll.Data.D6 < 1 || roll.Data.D6 > 6 || roll.Data.Sum != roll.Data.D6 {
				t.Fatalf("missing public D6: %+v", roll)
			}
			if state == "injured" {
				if target.Damage != 8-roll.Data.D6 || g.Pending != nil {
					t.Fatalf("incorrect heal: damage=%d, roll=%+v", target.Damage, roll)
				}
			} else {
				discardIneffective(t, e, g, model.DeckHakurei, card, "治疗")
			}
			assertEventCount(t, g.Events[start:], model.EventDiceRolled, 1)
		})
	}
}

func TestServantFlierPermissionEndsWithDrawersTurn(t *testing.T) {
	for _, accept := range []bool{false, true} {
		e := newEngine()
		g := prepareTurn(t, e, 13, 3, model.PlaceMoriya, model.Ruleset{Mode: model.ModeNormal})
		drawer := playerByID(g, g.Turn.Player)
		remilia := g.Players[(drawer.Seat+1)%len(g.Players)]
		remilia.Role, remilia.Damage, remilia.Revealed = model.RoleRemilia, 1, false
		drawCard(t, e, g, model.DeckMoriya, "moriya_servant_flier")
		doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: drawer.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Str: remilia.ID}})
		if g.Pending == nil || g.Pending.Player != remilia.ID || !remilia.RevealPermission || remilia.Damage != 3 {
			t.Fatalf("expected immediate exception at damage 3: %+v", g.Pending)
		}
		if _, err := e.Do(g, engine.Action{Type: engine.ActionReveal, From: remilia.ID}); !errors.Is(err, engine.ErrIllegalAction) {
			t.Fatalf("standalone reveal bypassed the choice: %v", err)
		}
		doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: remilia.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Bool: &accept}})
		doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: drawer.ID})
		if g.Turn.Player != remilia.ID || remilia.Revealed != accept || remilia.RevealPermission {
			t.Fatalf("next turn: player=%s revealed=%t permission=%t", g.Turn.Player, remilia.Revealed, remilia.RevealPermission)
		}
		if !accept {
			if _, err := e.Do(g, engine.Action{Type: engine.ActionReveal, From: remilia.ID}); !errors.Is(err, engine.ErrIllegalAction) {
				t.Fatalf("expired permission allowed early reveal: %v", err)
			}
		}
	}
}

// TestHakureiIncidentResolved 验收人工复核后的卡面规则：只允许自机公开并清空伤害。
func TestHakureiIncidentResolved(t *testing.T) {
	ruleset := model.Ruleset{Mode: model.ModeNormal, Abilities: false}

	t.Run("自机公开并清空伤害", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 18, 3, model.PlaceHakurei, ruleset)
		drawer := g.Turn.Player
		player := playerByID(g, drawer)
		player.Role = model.RoleReimu
		setDamage(t, g, drawer, 3)

		drawCard(t, e, g, model.DeckHakurei, "hakurei_incident_resolved")
		if g.Pending == nil || g.Pending.Kind != model.PromptYesNo {
			t.Fatalf("pending = %+v, want optional yes_no", g.Pending)
		}
		pending := g.Pending
		doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: pending.Player,
			PromptID: pending.ID, Value: pending.Options[0].Value,
		})

		if !player.Revealed {
			t.Error("自机抽到异变解决后没有公开身份")
		}
		if player.Damage != 0 {
			t.Errorf("damage = %d, want 0", player.Damage)
		}
	})

	t.Run("非自机不生效", func(t *testing.T) {
		e := newEngine()
		g := prepareTurn(t, e, 19, 3, model.PlaceHakurei, ruleset)
		drawer := g.Turn.Player
		player := playerByID(g, drawer)
		player.Role = model.RoleRemilia
		setDamage(t, g, drawer, 3)

		drawCard(t, e, g, model.DeckHakurei, "hakurei_incident_resolved")
		discardIneffective(t, e, g, model.DeckHakurei, "hakurei_incident_resolved", "阵营")

		if player.Revealed {
			t.Error("非自机不应因异变解决公开身份")
		}
		if player.Damage != 3 {
			t.Errorf("damage = %d, want 3", player.Damage)
		}
	})
}

// TestCards_TargetChoiceSkippedWhenUnique 只有一个候选时不提问，直接结算。
func TestCards_TargetChoiceSkippedWhenUnique(t *testing.T) {
	e := newEngine()
	g := prepareTurn(t, e, 21, 3, model.PlaceHakurei, model.Ruleset{Mode: model.ModeNormal})
	drawer := g.Turn.Player
	others := otherPlayers(g, drawer)
	target := others[0]
	// 让另一名其他玩家出局，使候选只剩一个（唯一候选不提问）。
	out := playerByID(g, others[1])
	out.Alive, out.Damage = false, 99 // 直接出局（角色 HP 不超过 14，任意伤害都致死）
	setDamage(t, g, target, 5)

	drawCard(t, e, g, model.DeckHakurei, "hakurei_eientei_heal")
	if g.Pending != nil {
		t.Fatalf("pending = %+v, want none（唯一候选不必询问）", g.Pending)
	}
	if got := playerByID(g, target).Damage; got >= 5 {
		t.Errorf("target damage = %d, want < 5", got)
	}
}

func discardIneffective(t *testing.T, e *engine.Engine, g *model.Game, deck model.DeckID, card, reason string) {
	t.Helper()
	p := g.Pending
	if p == nil || p.Kind != model.PromptDiscardCard || p.Player != g.Turn.Player ||
		!strings.Contains(p.Text, reason) || strings.Contains(p.Text, "弃牌") || p.AllowPass ||
		p.Context.Card == nil || p.Context.Card.ID != card || p.Context.Card.Text == "" ||
		len(p.Options) != 1 || p.Options[0].Value.Str != "discard" || p.Options[0].Label != "弃牌" {
		t.Fatalf("%s: expected discard explaining %q, got %+v", card, reason, p)
	}
	if g.Turn.Step != model.StepArea || len(g.Decks[deck].Discard) != 0 {
		t.Fatalf("advanced before confirmation: step=%s discard=%v", g.Turn.Step, g.Decks[deck].Discard)
	}
	before := g.RNG
	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionRespond, From: p.Player, PromptID: p.ID, Value: p.Options[0].Value,
	})
	if len(events) != 1 || events[0].Type != model.EventCardResolved ||
		events[0].Data.Card == nil || events[0].Data.Card.ID != card || events[0].Data.Deck != deck ||
		events[0].Data.Player != p.Player || events[0].Visibility != model.VisibilityPublic || events[0].Data.Reason != "ineffective" {
		t.Fatalf("expected only the original card resolution, got %+v", events)
	}
	if g.RNG != before || g.Pending != nil || g.Turn.Step != model.StepAttack ||
		len(g.Decks[deck].Discard) != 1 || g.Decks[deck].Discard[0] != card {
		t.Fatalf("discard did not finish once: step=%s pending=%+v discard=%v", g.Turn.Step, g.Pending, g.Decks[deck].Discard)
	}
}

func TestDiscardCard_Conditions(t *testing.T) {
	for _, tc := range []struct {
		card, role, reason string
		revealed           bool
	}{
		{"hakurei_shaved_ice", model.RoleRemilia, "HP", false},
		{"hakurei_satori_third_eye", model.RoleNue, "范围", false},
		{"hakurei_satori_third_eye", model.RoleRemilia, "已经公开", true},
		{"hakurei_incident_resolved", model.RoleReimu, "已是 0", true},
		{"hakurei_eientei_heal", model.RoleReimu, "无伤", false},
		{"hakurei_sake", model.RoleReimu, "已是 0", false},
		{"hakurei_sake", model.RoleEirin, "免疫", true},
		{"hakurei_pocket_watch", model.RoleEirin, "免疫", true},
		{"hakurei_sangetsu_hideout", model.RoleEirin, "免疫", true},
		{"moriya_incident_occurs", model.RoleReimu, "阵营", false},
		{"moriya_kaguya_treasure", model.RoleReimu, "装备", false},
	} {
		t.Run(tc.card+"/"+tc.role, func(t *testing.T) {
			e := newEngine()
			card := content.Cards()[tc.card]
			g := prepareTurn(t, e, 21, 3, model.PlaceID(card.Deck), model.Ruleset{Mode: model.ModeNormal, Abilities: true})
			me := playerByID(g, g.Turn.Player)
			me.Role, me.Revealed = tc.role, tc.revealed
			me.Equipment = []string{model.CardPendulum}
			events := drawCard(t, e, g, card.Deck, card.ID)
			assertEventCount(t, events, model.EventCardDrawn, 1)
			assertEventCount(t, events, model.EventCardResolved, 0)
			discardIneffective(t, e, g, card.Deck, card.ID, tc.reason)
			if me.Revealed != tc.revealed || me.AttackImmuneUntilMove || g.Turn.ExtraTurns != 0 {
				t.Fatal("ineffective card changed reveal, immunity or extra turns")
			}
		})
	}
}

func TestDiscardCard_NoOtherSurvivor(t *testing.T) {
	for _, id := range []string{"hakurei_last_judgement", "hakurei_eientei_heal", "moriya_patchouli_magic", "moriya_cursed_doll", "moriya_little_devil"} {
		t.Run(id, func(t *testing.T) {
			e := newEngine()
			card := content.Cards()[id]
			g := prepareTurn(t, e, 21, 3, model.PlaceID(card.Deck), model.Ruleset{Mode: model.ModeNormal})
			for _, other := range otherPlayers(g, g.Turn.Player) {
				playerByID(g, other).Alive = false
			}
			me := playerByID(g, g.Turn.Player)
			me.Equipment = []string{model.CardPendulum, model.CardGungnir}
			before := g.RNG
			drawCard(t, e, g, card.Deck, id)
			discardIneffective(t, e, g, card.Deck, id, "其他存活玩家")
			if g.RNG != before || me.Damage != 0 || len(me.Equipment) != 2 {
				t.Fatal("card with no target consumed dice, caused damage or took equipment")
			}
		})
	}
}

func TestDiscardCard_AfterTarget(t *testing.T) {
	for _, tc := range []struct {
		card, reason string
		damage       int
	}{
		{"hakurei_eientei_heal", "免疫", 1},
		{"hakurei_eientei_malpractice", "已是 7", 7},
		{"moriya_servant_flier", "免疫", 1},
		{"moriya_cursed_doll", "免疫", 1},
	} {
		t.Run(tc.card, func(t *testing.T) {
			e := newEngine()
			card := content.Cards()[tc.card]
			g := prepareTurn(t, e, 21, 3, model.PlaceID(card.Deck), model.Ruleset{Mode: model.ModeNormal, Abilities: true})
			others := otherPlayers(g, g.Turn.Player)
			target := playerByID(g, others[0])
			target.Role, target.Revealed, target.Damage = model.RoleReimu, true, tc.damage
			if tc.card == "hakurei_eientei_heal" {
				target.Role = model.RoleEirin
			}
			expected, err := rng.FromState(g.RNG)
			if err != nil {
				t.Fatal(err)
			}
			switch card.ID {
			case "hakurei_eientei_heal":
				expected.Dice6()
			case "moriya_servant_flier":
				target.Equipment = []string{model.CardOfferingBox}
			case "moriya_cursed_doll":
				victim := target
				if expected.Dice6() > 4 {
					victim = playerByID(g, g.Turn.Player)
				}
				victim.Equipment = []string{model.CardOfferingBox}
			}
			setDamage(t, g, others[1], 3)
			drawCard(t, e, g, card.Deck, card.ID)
			p := g.Pending
			if p == nil || p.Kind != model.PromptChoosePlayer {
				t.Fatalf("missing target choice: %+v", p)
			}
			events := doOK(t, e, g, engine.Action{
				Type: engine.ActionRespond, From: p.Player, PromptID: p.ID, Value: model.OptionValue{Str: target.ID},
			})
			assertEventCount(t, events, model.EventCardResolved, 0)
			discardIneffective(t, e, g, card.Deck, card.ID, tc.reason)
			if target.Damage != tc.damage || g.RNG != expected.State() {
				t.Fatalf("unexpected damage or dice consumption: damage=%d rng=%+v", target.Damage, g.RNG)
			}
		})
	}
}

func TestDiscardCard_PartialAndOptionalEffects(t *testing.T) {
	e := newEngine()
	for _, card := range []string{"moriya_servant_flier", "moriya_patchouli_magic", "moriya_kaguya_treasure"} {
		t.Run(card, func(t *testing.T) {
			g := prepareTurn(t, e, 21, 3, model.PlaceMoriya, model.Ruleset{Mode: model.ModeNormal})
			me := playerByID(g, g.Turn.Player)
			me.Damage = 2
			target := playerByID(g, otherPlayers(g, me.ID)[0])
			target.Equipment = []string{model.CardOfferingBox}
			drawCard(t, e, g, model.DeckMoriya, card)
			want := 2
			switch card {
			case "moriya_servant_flier":
				respondChoice(t, e, g, target.ID)
				want--
			case "moriya_patchouli_magic":
				respondChoice(t, e, g, target.ID)
				want += 2
			default:
				p := g.Pending
				if p == nil || p.Kind != model.PromptYesNo {
					t.Fatalf("missing optional choice: %+v", p)
				}
				doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: p.Player, PromptID: p.ID, Value: model.OptionValue{Bool: new(false)}})
			}
			if g.Pending != nil || me.Damage != want || target.Damage != 0 || !target.HasEquipment(model.CardOfferingBox) ||
				len(g.Decks[model.DeckMoriya].Discard) != 1 {
				t.Fatalf("unexpected result: pending=%+v damage=%d/%d", g.Pending, me.Damage, target.Damage)
			}
		})
	}
}

func TestUndergroundRose_OwnerRoll(t *testing.T) {
	for _, outcome := range []string{"occupied", "empty", "seven", "immune"} {
		t.Run(outcome, func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 21, 3, model.PlaceMoriya, model.Ruleset{Mode: model.ModeNormal})
			owner := g.Turn.Player
			ownerSlot := playerByID(g, owner).Slot
			var d4, d6 int
			var afterRoll rng.State
			for seed := int64(1); ; seed++ {
				source := rng.New(seed)
				d4, d6 = source.Dice4(), source.Dice6()
				if outcome == "seven" {
					if d4+d6 != 7 {
						continue
					}
				} else if d4+d6 == 7 || g.Board.DiceMap[d4+d6] == ownerSlot {
					continue
				}
				g.RNG = rng.New(seed).State()
				afterRoll = source.State()
				break
			}
			targetSlot := g.Board.DiceMap[d4+d6]
			for _, player := range g.Players {
				player.Damage = 0
				player.Slot = ownerSlot
				if outcome == "occupied" && player.ID != owner {
					player.Slot = targetSlot
				}
			}
			if outcome == "immune" {
				target := playerByID(g, otherPlayers(g, owner)[0])
				target.Slot = targetSlot
				target.Equipment = []string{model.CardOfferingBox}
			}
			beforeRoll := g.RNG
			discardBefore := len(g.Decks[model.DeckMoriya].Discard)
			drawn := drawCard(t, e, g, model.DeckMoriya, "moriya_underground_rose")
			pending := g.Pending
			if pending == nil || pending.Kind != model.PromptRollDice || pending.Player != owner ||
				pending.AllowPass || len(pending.Options) != 1 ||
				pending.Options[0].Value.Bool == nil || !*pending.Options[0].Value.Bool {
				t.Fatalf("expected mandatory owner roll, got %+v", pending)
			}
			if g.RNG != beforeRoll {
				t.Fatalf("drawing Rose consumed RNG: before=%+v after=%+v", beforeRoll, g.RNG)
			}
			assertEventCount(t, drawn, model.EventDiceRolled, 0)
			assertEventCount(t, drawn, model.EventDamage, 0)
			assertEventCount(t, drawn, model.EventCardResolved, 0)
			if len(g.Decks[model.DeckMoriya].Discard) != discardBefore {
				t.Fatal("Rose was discarded before its owner rolled")
			}
			for _, player := range g.Players {
				if player.Damage != 0 {
					t.Fatalf("damage before owner rolled: %+v", player)
				}
			}
			if outcome == "occupied" {
				responses := 0
				for _, action := range e.LegalActions(g, owner) {
					if action.Type == engine.ActionRespond {
						responses++
						if action.Value.Bool == nil || !*action.Value.Bool {
							t.Fatalf("invalid legal roll response: %+v", action)
						}
					}
					if action.Type == engine.ActionPass {
						t.Fatal("mandatory roll exposed a legal pass")
					}
				}
				if responses != 1 || len(e.LegalActions(g, otherPlayers(g, owner)[0])) != 0 {
					t.Fatal("only the owner may confirm the roll once")
				}
				seq, eventCount := g.Seq, len(g.Events)
				for _, invalid := range []struct {
					action engine.Action
					want   error
				}{
					{engine.Action{Type: engine.ActionRespond, From: otherPlayers(g, owner)[0], PromptID: pending.ID, Value: pending.Options[0].Value}, engine.ErrNotYourTurn},
					{engine.Action{Type: engine.ActionRespond, From: owner, PromptID: pending.ID, Value: model.OptionValue{Bool: new(false)}}, engine.ErrInvalidOption},
					{engine.Action{Type: engine.ActionRespond, From: owner, PromptID: "stale", Value: pending.Options[0].Value}, engine.ErrWrongPrompt},
					{engine.Action{Type: engine.ActionPass, From: owner, PromptID: pending.ID}, engine.ErrIllegalAction},
				} {
					if _, err := e.Do(g, invalid.action); !errors.Is(err, invalid.want) {
						t.Fatalf("rejected roll action error = %v, want %v", err, invalid.want)
					}
					if g.RNG != beforeRoll || g.Seq != seq || len(g.Events) != eventCount || g.Pending == nil || g.Pending.ID != pending.ID {
						t.Fatal("rejected response changed pending game")
					}
				}
			}
			events := doOK(t, e, g, engine.Action{
				Type: engine.ActionRespond, From: owner, PromptID: pending.ID, Value: pending.Options[0].Value,
			})
			assertEventCount(t, events, model.EventDiceRolled, 1)
			if outcome == "occupied" {
				assertEventCount(t, events, model.EventCardResolved, 1)
			} else {
				assertEventCount(t, events, model.EventCardResolved, 0)
				if g.RNG != afterRoll || g.Pending == nil || g.Pending.ID == pending.ID {
					t.Fatalf("expected fresh prompt after one roll: %+v", g.Pending)
				}
				if _, err := e.Do(g, engine.Action{
					Type: engine.ActionRespond, From: owner, PromptID: pending.ID, Value: pending.Options[0].Value,
				}); !errors.Is(err, engine.ErrWrongPrompt) {
					t.Fatalf("stale roll accepted: %v", err)
				}
				reason := map[string]string{"seven": "7", "empty": "没有存活玩家", "immune": "免疫"}[outcome]
				discardIneffective(t, e, g, model.DeckMoriya, "moriya_underground_rose", reason)
			}
			if len(g.Decks[model.DeckMoriya].Discard) != discardBefore+1 {
				t.Fatal("resolved Rose must be discarded exactly once")
			}
			if g.RNG != afterRoll || g.Pending != nil {
				t.Fatalf("expected exactly one roll and completion: rng=%+v pending=%+v", g.RNG, g.Pending)
			}
			rolled := events[0]
			if rolled.Type != model.EventDiceRolled || rolled.Visibility != model.VisibilityPublic ||
				rolled.Data.Player != owner || rolled.Data.Cause != model.CauseCard ||
				rolled.Data.CardID != "moriya_underground_rose" ||
				rolled.Data.D4 != d4 || rolled.Data.D6 != d6 || rolled.Data.Sum != d4+d6 ||
				rolled.Data.Role != "" || rolled.Data.Card != nil || len(rolled.Data.Cards) != 0 {
				t.Fatalf("expected public roll before effects without hidden information: %+v", rolled)
			}
			for _, player := range g.Players {
				want := 0
				if outcome == "occupied" && player.Slot == targetSlot {
					want = 3
				}
				if player.Damage != want {
					t.Errorf("%s damage=%d, want %d", player.ID, player.Damage, want)
				}
			}
			if outcome == "empty" || outcome == "seven" {
				assertEventCount(t, events, model.EventDamage, 0)
			}
			_, err := e.Do(g, engine.Action{
				Type: engine.ActionRespond, From: owner, PromptID: pending.ID, Value: pending.Options[0].Value,
			})
			if !errors.Is(err, engine.ErrNoPending) || g.RNG != afterRoll {
				t.Fatalf("replayed roll must be rejected without RNG consumption: %v", err)
			}
		})
	}
}
