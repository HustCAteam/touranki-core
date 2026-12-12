package bot

import (
	"encoding/json"
	"slices"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

func promptView(role, kind, ability string, choices ...string) DecisionView {
	v := DecisionView{
		PlayerID: "me", Ruleset: proto.RulesetDTO{Mode: string(model.ModeNormal), Abilities: true},
		Private: proto.Private{RoleCard: &proto.RoleCard{ID: role, Revealed: true}},
		State: proto.State{Players: []proto.PlayerState{
			{ID: "me", Alive: true, Slot: 1},
			{ID: "a", Alive: true, Seat: 1, Slot: 0, Revealed: true, Role: &proto.RoleBrief{ID: model.RoleYukari}},
			{ID: "b", Alive: true, Seat: 2, Slot: 2, Revealed: true, Role: &proto.RoleBrief{ID: model.RoleMarisa}},
			{ID: "c", Alive: true, Seat: 3, Slot: 3, Revealed: true, Role: &proto.RoleBrief{ID: model.RoleYuyuko}},
			{ID: "d", Alive: true, Seat: 4, Slot: 4, Revealed: true, Role: &proto.RoleBrief{ID: model.RoleKaguya}},
		}},
		Pending: &proto.Pending{Player: "me", PromptID: "pr-1", Kind: kind, Context: &proto.PendingContext{Ability: ability}},
	}
	for _, choice := range choices {
		a := proto.ActionDTO{Type: proto.ActionRespond, PromptID: v.Pending.PromptID}
		if choice == proto.ActionPass {
			a.Type = proto.ActionPass
			v.Pending.AllowPass = true
		} else {
			a.Value = json.RawMessage(choice)
		}
		v.Legal = append(v.Legal, a)
	}
	return v
}

func wantReply(t *testing.T, v DecisionView, mode AutomationMode, want string) {
	t.Helper()
	order := NewPolicy().Rank(v, mode)
	if len(order) == 0 {
		t.Fatal("missing decision")
	}
	a := v.Legal[order[0]]
	if a.Type == proto.ActionPass && want == proto.ActionPass || a.Type == proto.ActionRespond && string(a.Value) == want {
		return
	}
	t.Fatalf("%s %+v: want %s, got %s %s", v.Pending.Kind, v.Pending.Context, want, a.Type, a.Value)
}

func TestRescueOverridesTimeoutButVoluntaryExposureDoesNot(t *testing.T) {
	v := promptView(model.RoleCirno, proto.PromptYesNo, content.AbilityCirnoFreezeAtmosphere, `false`, proto.ActionPass, `true`)
	v.Private.RoleCard.Revealed = false
	v.State.Players[0].Damage = 9
	wantReply(t, v, Competitive, `true`)
	wantReply(t, v, Conservative, `true`)
	v = promptView(model.RoleKanako, proto.PromptYesNo, "", `true`, `false`)
	v.Private.RoleCard.Revealed = false
	v.Ruleset.RevealCondition = true
	v.State.Players[0].Equipment = []string{model.CardExpandedOnbashira}
	v.Pending.Context.Reason = "kanako_reveal"
	wantReply(t, v, Competitive, `true`)
	wantReply(t, v, Conservative, `false`)
}

func TestReimuSpendsOnceOnlyToImproveKnownRoll(t *testing.T) {
	const high = `{"die":"d6","face":6}`
	v := promptView(model.RoleReimu, proto.PromptChooseDice, content.AbilityReimuDreamSeal, `{"die":"d4","face":4}`, proto.ActionPass, high)
	ctx := v.Pending.Context
	ctx.Targets = []string{"a"}
	ctx.D4, ctx.D6 = 1, 1
	wantReply(t, v, Competitive, high)
	wantReply(t, v, Conservative, proto.ActionPass)
	ctx.D6 = 6
	slices.Reverse(v.Legal)
	wantReply(t, v, Competitive, proto.ActionPass)
	ctx.AttackAll = true
	v.State.Players[0].Equipment = []string{model.CardMasterSpark}
	v.State.Players[0].Damage = 8
	// 群攻伤害 5 会致死，改成 2 才能活下来。
	wantReply(t, v, Competitive, `{"die":"d4","face":4}`)
}

func TestSanaeChoosesHealingUnlessAttackCanFinish(t *testing.T) {
	v := promptView(model.RoleSanae, proto.PromptYesNo, content.AbilitySanaeMiracleFruit, `true`, `false`)
	ctx := v.Pending.Context
	ctx.Targets = []string{"a"}
	ctx.D4, ctx.D6, ctx.Amount = 1, 4, 3
	v.State.Players[0].Damage = 8
	wantReply(t, v, Competitive, `true`)
	v.State.Players[1].Damage = 11
	wantReply(t, v, Competitive, `false`)
}

func TestCounterAndKomachiSelfCost(t *testing.T) {
	v := promptView(model.RoleYoumu, proto.PromptYesNo, content.AbilityYoumuSatelliteSlash, `false`, `true`)
	v.Pending.Context.Player = "a"
	wantReply(t, v, Competitive, `true`)
	v.Pending.Context.Player = "b"
	wantReply(t, v, Competitive, `false`)
	v = promptView(model.RoleKomachi, proto.PromptYesNo, content.AbilityKomachiHiganRetour, `true`, `false`)
	v.Pending.Context.Player = "a"
	v.State.Players[1].Damage = 11
	wantReply(t, v, Competitive, `false`)
	v.State.Players[4].Alive = false
	v.Memory.Deaths = 1
	wantReply(t, v, Competitive, `true`)
	wantReply(t, v, Conservative, `false`)
	v.Ruleset.HimeKomeAdjust = true
	v.Memory.Kills = map[string]int{"me": 1}
	wantReply(t, v, Competitive, `true`)
	v.State.Players[0].Damage = 9
	wantReply(t, v, Competitive, `false`)
}

func TestEirinFollowsFixedSeatsAndMirrorsBenefits(t *testing.T) {
	v := promptView(model.RoleEirin, proto.PromptYesNo, content.AbilityEirinChuutenNoTenchi, `true`, `false`)
	v.State.Players[4].Alive = false
	wantReply(t, v, Competitive, `true`)
	v.State.Players[4].Alive = true
	v.State.Players[1].Damage = 11
	wantReply(t, v, Competitive, `false`)
	ctx := v.Pending.Context
	ctx.Reason, ctx.Ability, ctx.Amount = "eirin_mirror", content.AbilityEirinRisingGame, 2
	v.State.Players[0].Damage = 6
	ctx.Effect = "damage"
	wantReply(t, v, Competitive, `false`)
	ctx.Effect = "heal"
	wantReply(t, v, Competitive, `true`)
	ctx.Effect = "set_damage"
	ctx.Amount = 7
	wantReply(t, v, Competitive, `false`)
	ctx.Effect = "extra_turn"
	ctx.Amount = 1
	wantReply(t, v, Competitive, `true`)
}

func TestNuclearUsesRolledPlaceAndCanPrevent(t *testing.T) {
	v := promptView(model.RoleUtsuho, proto.PromptChooseMode, content.AbilityUtsuhoNuclearRampage, `"prevent"`, `"apply"`)
	v.State.Board.Places = []proto.PlaceState{{Slot: 1, Numbers: []int{2, 3}}, {Slot: 2, Numbers: []int{4}}}
	ctx := v.Pending.Context
	ctx.Reason, ctx.D4, ctx.D6 = "post_roll", 2, 2
	wantReply(t, v, Competitive, `"apply"`)
	ctx.D4 = 1
	wantReply(t, v, Competitive, `"prevent"`)
}

func TestNuclearJudgesWholeSlotBeforeChoosing(t *testing.T) {
	v := combatView(model.RoleUtsuho, model.RoleMarisa, model.RoleSakuya, model.RoleNue, model.RoleCirno)
	v.State.Board.Places = []proto.PlaceState{{Slot: 0, Numbers: []int{4}}}
	v.State.Players[0].Slot = 2
	v.State.Players[1].Damage, v.State.Players[2].Damage = 9, 11
	boardPrompt(&v, proto.PromptChooseMode, "", `"prevent"`, `"apply"`)
	v.Pending.Context = &proto.PendingContext{Ability: content.AbilityUtsuhoNuclearRampage, D4: 2, D6: 2}
	wantReply(t, v, Competitive, `"prevent"`) // 自机全灭反会让琪露诺胜出。
	v.State.Players[4].Alive = false
	wantReply(t, v, Competitive, `"apply"`)
}

func TestPatchouliSelfDamageRespectsFirstDeath(t *testing.T) {
	v := boardView(model.RoleParsee, model.RoleYuyuko, model.RoleMarisa)
	v.State.Players[0].Damage = 9
	v.State.Players[1].Damage = 12
	boardPrompt(&v, proto.PromptChoosePlayer, "moriya_patchouli_magic", `"next"`, `"third"`)
	wantReply(t, v, Competitive, `"third"`) // 指定的目标若也致死，会先于自己退场。
	v.State.Players[1].Damage, v.State.Players[2].Damage = 0, 10
	wantReply(t, v, Competitive, `"next"`)
}

func TestGivingEquipmentCanWinWithFollowedKaguya(t *testing.T) {
	v := boardView(model.RoleEirin, model.RoleMarisa, model.RoleYuyuko, model.RoleKaguya)
	v.Ruleset.Mode = string(model.ModeLunatic)
	v.State.Players[0].Equipment = []string{model.CardGungnir}
	v.State.Players[3].Equipment = []string{model.CardPhoenix, model.CardMasterSpark, model.CardOfferingBox}
	boardPrompt(&v, proto.PromptChoosePlayer, "moriya_little_devil", `"fourth"`, `"next"`, `"third"`)
	wantReply(t, v, Competitive, `"fourth"`)
	v.Private.Abilities = []proto.AbilityState{{ID: content.AbilityEirinChuutenNoTenchi, Used: true}}
	wantReply(t, v, Competitive, `"next"`)
}

func TestShavedIceReservesOnlyAvailableCirnoRescue(t *testing.T) {
	v := boardView(model.RoleCirno, model.RoleMarisa, model.RoleYuyuko)
	v.State.Players[0].Damage = 8
	boardPrompt(&v, proto.PromptYesNo, "hakurei_shaved_ice", `false`, `true`)
	v.Pending.Context = &proto.PendingContext{Reason: "card_effect"}
	wantReply(t, v, Competitive, `true`)
	v.State.Players[0].Revealed, v.Private.RoleCard.Revealed = false, false
	v.State.Players[0].Role = nil
	wantReply(t, v, Competitive, `false`)
	v.Ruleset.Abilities = false
	wantReply(t, v, Competitive, `true`)
	wantReply(t, v, Conservative, `false`)
}

func TestNueKleinOptOutUsesPrivateCard(t *testing.T) {
	v := promptView(model.RoleNue, proto.PromptKleinResolve, "", `"obey"`, `"nothing"`)
	v.Private.RoleCard.Revealed = false
	v.State.Players[0].Damage = 3
	v.Pending.Context.Player = "b"
	v.Pending.PrivateInfo = &proto.PrivateInfo{Card: &proto.CardBrief{ID: "kleinji_a1"}}
	wantReply(t, v, Competitive, `"nothing"`)
	v.Pending.PrivateInfo.Card.ID = "kleinji_b2"
	wantReply(t, v, Competitive, `"obey"`)
}

func TestEquipmentGainAndSurrenderHaveOppositePreferences(t *testing.T) {
	v := promptView(model.RoleReimu, proto.PromptChooseEquipment, "", `"hakurei_offering_box"`, `"hakurei_gungnir"`)
	v.Pending.Context.Player = "a"
	v.State.Players[1].Alive = false
	v.State.Players[1].Equipment = []string{model.CardGungnir, model.CardOfferingBox}
	wantReply(t, v, Competitive, `"hakurei_gungnir"`)
	v.State.Players[0].Equipment = v.State.Players[1].Equipment
	v.State.Players[1].Equipment = nil
	v.Pending.PrivateInfo = &proto.PrivateInfo{Card: &proto.CardBrief{ID: "kleinji_e1"}}
	wantReply(t, v, Competitive, `"hakurei_offering_box"`)
}

func TestSakuyaUsesChosenModeForTarget(t *testing.T) {
	v := promptView(model.RoleSakuya, proto.PromptChoosePlayer, content.AbilitySakuyaEternalMeek, `"a"`, `"c"`)
	v.State.Players[1].Damage = 11
	v.State.Players[1].Equipment = []string{model.CardFrogSnakeOrnament}
	v.State.Players[3].Equipment = []string{model.CardExpandedOnbashira}
	v.Pending.Context.Effect = "damage"
	wantReply(t, v, Competitive, `"a"`)
	v.Pending.Context.Effect = "equipment"
	wantReply(t, v, Competitive, `"c"`)
}
