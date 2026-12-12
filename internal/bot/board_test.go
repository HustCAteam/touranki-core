package bot

import (
	"encoding/json"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

func boardView(roles ...string) DecisionView {
	v := DecisionView{PlayerID: "me", Ruleset: proto.RulesetDTO{Mode: string(model.ModeNormal), Abilities: true}}
	v.Private.RoleCard = &proto.RoleCard{ID: roles[0], Revealed: true}
	ids := [...]string{"me", "next", "third", "fourth", "last"}
	for i, id := range roles {
		p := proto.PlayerState{ID: ids[i], Seat: i, Slot: 1, Alive: true}
		if id != "" {
			p.Role, p.Revealed = &proto.RoleBrief{ID: id}, true
		}
		v.State.Players = append(v.State.Players, p)
	}
	board := content.DefaultBoard()
	v.State.Board.Ranges = board.Ranges[:]
	for i, p := range board.Places {
		v.State.Board.Places = append(v.State.Board.Places, proto.PlaceState{Slot: i, Place: string(p.ID), Numbers: p.Numbers})
	}
	v.State.Decks = map[string]proto.DeckState{"hakurei": {}, "moriya": {}, "kleinji": {}}
	return v
}

func boardChoice(t *testing.T, v DecisionView, mode AutomationMode) proto.ActionDTO {
	t.Helper()
	order := NewPolicy().Rank(v, mode)
	if len(order) == 0 {
		t.Fatal("no action")
	}
	return v.Legal[order[0]]
}

func boardPrompt(v *DecisionView, kind, card string, values ...string) {
	v.Pending = &proto.Pending{Player: v.PlayerID, PromptID: "choice", Kind: kind}
	if card != "" {
		v.Pending.PrivateInfo = &proto.PrivateInfo{Card: &proto.CardBrief{ID: card}}
	}
	v.Legal = nil
	for _, value := range values {
		v.Legal = append(v.Legal, proto.ActionDTO{Type: proto.ActionRespond, PromptID: "choice", Value: json.RawMessage(value)})
	}
}

func TestLandingBalancesReachAndExposure(t *testing.T) {
	v := boardView(model.RoleMarisa, model.RoleYuyuko, model.RoleKaguya)
	v.State.Players[1].Slot = 5 // 0 与 5 一组，3 与 2 一组；可选的两处牌堆均空。
	boardPrompt(&v, proto.PromptChoosePlace, "", "3", "0")
	for _, tc := range []struct {
		name   string
		gear   []string
		damage int
		mode   AutomationMode
		want   string
	}{
		{"reach", nil, 0, Competitive, "0"},
		{"inverted", []string{model.CardPoetAndAnimal}, 0, Competitive, "3"},
		{"critical", nil, 11, Competitive, "3"},
		{"timeout", nil, 0, Conservative, "3"},
	} {
		v.State.Players[0].Equipment, v.State.Players[0].Damage = tc.gear, tc.damage
		if got := boardChoice(t, v, tc.mode); string(got.Value) != tc.want {
			t.Errorf("%s: landed at %s, want %s", tc.name, got.Value, tc.want)
		}
	}
}

func TestKanakoSeeksMoriyaAndItsExtendedArea(t *testing.T) {
	v := boardView(model.RoleKanako, model.RoleYuyuko, model.RoleMarisa)
	v.State.Players[1].Slot = 0
	boardPrompt(&v, proto.PromptChoosePlace, "", "0", "3")
	if got := boardChoice(t, v, Competitive); string(got.Value) != "3" {
		t.Fatalf("ignored shrine: %s", got.Value)
	}
	boardPrompt(&v, proto.PromptChoosePlace, "", "0", "2")
	if got := boardChoice(t, v, Competitive); string(got.Value) != "0" {
		t.Fatalf("extended shrine without Onbashira: %s", got.Value)
	}
	v.State.Players[0].Equipment = []string{model.CardExpandedOnbashira}
	if got := boardChoice(t, v, Competitive); string(got.Value) != "2" {
		t.Fatalf("ignored extended shrine: %s", got.Value)
	}
}

func TestReimuReservesAdjacentMoveUnlessItSecuresKill(t *testing.T) {
	v := boardView(model.RoleReimu, model.RoleYuyuko, model.RoleKaguya)
	v.State.Players[1].Slot, v.State.Players[1].Damage = 0, 12
	v.Legal = []proto.ActionDTO{{Type: proto.ActionMove, Mode: proto.MoveDice}, {Type: proto.ActionMove, Mode: proto.MoveAdjacent, Slot: new(4)}}
	if got := boardChoice(t, v, Competitive); got.Mode != proto.MoveAdjacent {
		t.Fatalf("missed Eientei kill: %s", got.Mode)
	}
	if got := boardChoice(t, v, Conservative); got.Mode != proto.MoveDice {
		t.Fatalf("spent one-shot move on timeout: %s", got.Mode)
	}
	v.State.Players[1].Equipment = []string{model.CardFrogSnakeOrnament}
	if got := boardChoice(t, v, Competitive); got.Mode != proto.MoveDice {
		t.Fatalf("spent one-shot move for immune target: %s", got.Mode)
	}
}

func TestEienteiUsesActualBenefit(t *testing.T) {
	v := boardView(model.RoleMarisa, model.RoleYuyuko, model.RoleKaguya)
	v.State.Players[0].Slot, v.State.Players[0].Damage = 4, 3
	v.State.Players[1].Damage = 12
	v.Legal = []proto.ActionDTO{
		{Type: proto.ActionPass},
		{Type: proto.ActionArea, Place: "eientei", Mode: proto.AreaHeal, Target: "me"},
		{Type: proto.ActionArea, Place: "eientei", Mode: proto.AreaDamage, Target: "next"},
	}
	if got := boardChoice(t, v, Competitive); got.Target != "next" {
		t.Fatalf("missed lethal area damage: %+v", got)
	}
	v.State.Players[1].Equipment = []string{model.CardFrogSnakeOrnament}
	if got := boardChoice(t, v, Competitive); got.Target != "me" {
		t.Fatalf("did not heal against protected enemy: %+v", got)
	}
	v.State.Players[0].Damage = 0
	if got := boardChoice(t, v, Competitive); got.Type != proto.ActionPass {
		t.Fatalf("used ineffective action: %+v", got)
	}
}

func TestForestWeighsEquipmentAndCurrentHolder(t *testing.T) {
	v := boardView(model.RoleMarisa, model.RoleYuyuko, model.RoleSanae, model.RoleKaguya, model.RoleRemilia)
	v.State.Players[0].Slot = 5
	v.Legal = []proto.ActionDTO{{Type: proto.ActionPass}, {Type: proto.ActionArea, Place: "magic_forest", Card: model.CardFrogSnakeOrnament}, {Type: proto.ActionArea, Place: "magic_forest", Card: model.CardExpandedOnbashira}}
	v.State.Players[1].Equipment = []string{model.CardFrogSnakeOrnament, model.CardExpandedOnbashira}
	if got := boardChoice(t, v, Competitive); got.Card != model.CardExpandedOnbashira {
		t.Fatalf("ignored damage bonus: %+v", got)
	}
	v.State.Players[1].Equipment = []string{model.CardFrogSnakeOrnament}
	v.State.Players[2].Equipment = []string{model.CardExpandedOnbashira}
	if got := boardChoice(t, v, Competitive); got.Card != model.CardFrogSnakeOrnament {
		t.Fatalf("took ally's bonus: %+v", got)
	}
}

func TestVillageDrawRiskProtectionAndRefill(t *testing.T) {
	v := boardView(model.RoleMarisa, model.RoleYuyuko, model.RoleKaguya)
	v.State.Players[0].Slot, v.State.Players[0].Damage = 0, 11
	v.State.Players[1].Damage = 11
	v.State.Decks["hakurei"] = proto.DeckState{Remaining: 5}
	v.State.Decks["moriya"] = proto.DeckState{Discard: 8}
	v.Legal = []proto.ActionDTO{{Type: proto.ActionArea, Place: "human_village", Deck: "moriya"}, {Type: proto.ActionArea, Place: "human_village", Deck: "hakurei"}, {Type: proto.ActionPass}}
	if got := boardChoice(t, v, Competitive); got.Deck != "hakurei" {
		t.Fatalf("risked lethal backlash: %+v", got)
	}
	v.State.Players[0].Equipment = []string{model.CardOfferingBox}
	if got := boardChoice(t, v, Competitive); got.Deck != "moriya" {
		t.Fatalf("ignored protection and three-damage kill chance: %+v", got)
	}
	v.Ruleset.NoDeckRefill = true
	if got := boardChoice(t, v, Competitive); got.Deck != "hakurei" {
		t.Fatalf("drew from exhausted deck: %+v", got)
	}
}

func TestPublicDiscardsAndRevealPermissionDetermineDraw(t *testing.T) {
	for _, tc := range []struct {
		role, deck, card string
		blocked, allowed int
	}{
		{model.RoleYoumu, "hakurei", "hakurei_incident_resolved", 7, 8},
		{model.RoleRemilia, "moriya", "moriya_incident_occurs", 8, 9},
	} {
		v := boardView(tc.role, model.RoleMarisa, model.RoleYuyuko, model.RoleKaguya)
		v.Ruleset.Mode = string(model.ModeLunatic)
		me := &v.State.Players[0]
		me.Role, me.Revealed, v.Private.RoleCard.Revealed = nil, false, false
		me.Damage = tc.blocked
		deck := proto.DeckState{Remaining: 1, DiscardVisible: true}
		for id, card := range content.Cards() {
			if string(card.Deck) == tc.deck && id != tc.card && card.Dealable() {
				for range card.Copies {
					deck.DiscardCards = append(deck.DiscardCards, id)
				}
			}
		}
		deck.Discard = len(deck.DiscardCards)
		v.State.Decks[tc.deck] = deck
		v.Legal = []proto.ActionDTO{{Type: proto.ActionPass}, {Type: proto.ActionArea, Place: "human_village", Deck: tc.deck}}
		pickAbility(t, v, Competitive, proto.ActionPass)
		me.Damage = tc.allowed
		v.Legal = append(v.Legal, proto.ActionDTO{Type: proto.ActionReveal})
		pickAbility(t, v, Competitive, proto.ActionArea)
		me.Damage = tc.blocked
		me.Equipment = []string{model.CardGungnir}
		if tc.deck == "hakurei" {
			for i, id := range deck.DiscardCards {
				if id == model.CardGungnir {
					deck.DiscardCards = append(deck.DiscardCards[:i], deck.DiscardCards[i+1:]...)
					deck.Discard--
					break
				}
			}
			v.State.Decks[tc.deck] = deck
		}
		pickAbility(t, v, Competitive, proto.ActionArea) // 卡面特许，不能在策略中再套一层伤害阈值。
	}
}

func TestKleinHandUsesConditionalDamageAndPrivateKnowledge(t *testing.T) {
	v := boardView(model.RoleMarisa, "", model.RoleKaguya)
	v.Legal = []proto.ActionDTO{{Type: proto.ActionPass}, {Type: proto.ActionPlayCard, Card: "kleinji_c2"}}
	v.Private.Hand = []proto.CardBrief{{ID: "kleinji_c2"}}
	if got := boardChoice(t, v, Competitive); got.Type != proto.ActionPlayCard {
		t.Fatalf("did not infer remaining BOSS: %+v", got)
	}
	v.Memory.Roles = map[string]string{"next": model.RoleNue}
	if got := boardChoice(t, v, Competitive); got.Type != proto.ActionPass {
		t.Fatalf("ignored privately known Nue exemption: %+v", got)
	}
	v.Ruleset.Abilities = false
	v.Legal[1].Card, v.Private.Hand[0].ID = "kleinji_d4", "kleinji_d4"
	if got := boardChoice(t, v, Competitive); got.Type != proto.ActionPlayCard {
		t.Fatalf("missed full-health damage clause: %+v", got)
	}
	v.State.Players[1].Damage = 1
	if got := boardChoice(t, v, Competitive); got.Type != proto.ActionPass {
		t.Fatalf("healed the enemy: %+v", got)
	}
}

func TestKleinTransferChoosesMatchingRecipient(t *testing.T) {
	v := boardView(model.RoleMarisa, model.RoleYuyuko, model.RoleKaguya)
	v.State.Players[0].Equipment = []string{model.CardGungnir}
	v.State.Players[1].Equipment = []string{model.CardExpandedOnbashira}
	v.State.Players[2].Equipment = []string{model.CardPendulum}
	for card, want := range map[string]string{"kleinji_e2": `"next"`, "kleinji_e3": `"third"`} {
		boardPrompt(&v, proto.PromptChoosePlayer, card, `"third"`, `"next"`)
		v.Pending.Context = &proto.PendingContext{Reason: "klein_target"}
		if got := boardChoice(t, v, Competitive); string(got.Value) != want {
			t.Errorf("%s: chose %s, want %s", card, got.Value, want)
		}
	}
}

func TestHiddenNueObeysOnlyBeneficialInstruction(t *testing.T) {
	v := boardView(model.RoleNue, model.RoleMarisa, model.RoleKaguya)
	v.Private.RoleCard.Revealed = false
	v.State.Players[0].Role, v.State.Players[0].Revealed = nil, false
	boardPrompt(&v, proto.PromptKleinResolve, "kleinji_d3", `"obey"`, `"nothing"`)
	v.Pending.Context = &proto.PendingContext{Player: "next"}
	if got := boardChoice(t, v, Competitive); string(got.Value) != `"nothing"` {
		t.Fatalf("accepted avoidable damage: %s", got.Value)
	}
	v.State.Players[0].Damage = 2
	if got := boardChoice(t, v, Competitive); string(got.Value) != `"obey"` {
		t.Fatalf("refused healing: %s", got.Value)
	}
}
