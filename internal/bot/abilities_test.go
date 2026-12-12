package bot

import (
	"slices"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

func abilityView(role string) DecisionView {
	return DecisionView{
		PlayerID: "me", Ruleset: proto.RulesetDTO{Mode: string(model.ModeNormal), Abilities: true},
		Private: proto.Private{RoleCard: &proto.RoleCard{ID: role}},
		State: proto.State{Turn: proto.TurnState{Player: "me", Step: string(model.StepArea)}, Players: []proto.PlayerState{
			{ID: "me", Alive: true, Slot: 1},
			{ID: "jiki", Seat: 1, Alive: true, Slot: 0, Revealed: true, Role: &proto.RoleBrief{ID: model.RoleMarisa}},
			{ID: "boss", Seat: 2, Alive: true, Slot: 2, Revealed: true, Role: &proto.RoleBrief{ID: model.RoleYukari}},
		}},
		Legal: []proto.ActionDTO{{Type: proto.ActionPass}, {Type: proto.ActionReveal}},
	}
}

func pickAbility(t *testing.T, v DecisionView, mode AutomationMode, want string) proto.ActionDTO {
	t.Helper()
	rank := NewPolicy().Rank(v, mode)
	if len(rank) == 0 {
		t.Fatal("missing ability decision")
	}
	a := v.Legal[rank[0]]
	if a.Type != want {
		t.Fatalf("wanted %s, got %+v", want, a)
	}
	return a
}

func TestNueUncoversThenTargetsFromNewLegalSet(t *testing.T) {
	v := abilityView(model.RoleNue)
	pickAbility(t, v, Competitive, proto.ActionReveal)
	pickAbility(t, v, Conservative, proto.ActionPass)
	v.Ruleset.Abilities = false
	pickAbility(t, v, Competitive, proto.ActionPass)
	v.Ruleset.Abilities = true
	v.Private.RoleCard.Revealed = true
	v.Legal = v.Legal[:1]
	for _, id := range []string{"boss", "jiki"} {
		for _, option := range []string{"heal", "damage"} {
			v.Legal = append(v.Legal, proto.ActionDTO{Type: proto.ActionAbility, Ability: content.AbilityNueRyuujiBow, Params: map[string]string{"target": id, "option": option}})
		}
	}
	v.State.Players[1].Damage = 11
	v.State.Players[2].Damage = 10
	a := pickAbility(t, v, Competitive, proto.ActionAbility)
	if a.Params["target"] != "jiki" || a.Params["option"] != "damage" {
		t.Fatalf("failed to finish enemy: %+v", a)
	}
	v.State.Players[1].Role.ID = model.RoleKaguya
	v.State.Players[1].Damage = 0
	slices.Reverse(v.Legal)
	a = pickAbility(t, v, Competitive, proto.ActionAbility)
	if a.Params["target"] != "boss" || a.Params["option"] != "heal" {
		t.Fatalf("failed to heal ally: %+v", a)
	}
}

func TestRemiliaRevealsForActualHealingBeforeAttack(t *testing.T) {
	v := abilityView(model.RoleRemilia)
	v.State.Turn.Step = string(model.StepAttack)
	v.State.Players[1].Slot = v.State.Players[0].Slot
	v.Legal = []proto.ActionDTO{{Type: proto.ActionPass}, {Type: proto.ActionAttack, Targets: []string{"jiki"}}}
	v.State.Players[0].Damage = 3
	pickAbility(t, v, Competitive, proto.ActionAttack)
	v.State.Players[0].Damage = 9
	v.Legal = append(v.Legal, proto.ActionDTO{Type: proto.ActionReveal})
	pickAbility(t, v, Competitive, proto.ActionReveal)
	v.State.Players[1].AttackImmune = true
	pickAbility(t, v, Competitive, proto.ActionPass)
}

func TestForcedAttackDoesNotSacrificeCirnoRescue(t *testing.T) {
	v := abilityView(model.RoleCirno)
	v.State.Turn.Step = string(model.StepAttack)
	v.State.Players[0].Equipment = []string{model.CardPhoenix}
	v.State.Players[0].Slot = v.State.Players[1].Slot
	v.State.Players[0].Damage = 8
	v.State.Players[1].Role.ID = model.RoleYoumu
	v.Legal[0] = proto.ActionDTO{Type: proto.ActionAttack, Targets: []string{"jiki"}}
	pickAbility(t, v, Competitive, proto.ActionAttack)
}

func TestBloomDoesNotChainItself(t *testing.T) {
	v := abilityView(model.RoleYuyuko)
	v.State.Players[2].Alive = false
	v.Memory.Deaths = 1
	pickAbility(t, v, Competitive, proto.ActionReveal)
	v.Private.RoleCard.Revealed = true
	v.Legal[1] = proto.ActionDTO{Type: proto.ActionAbility, Ability: content.AbilityYuyukoBloom}
	pickAbility(t, v, Competitive, proto.ActionAbility)
	pickAbility(t, v, Conservative, proto.ActionPass)
	v.Memory.ExtraTurn = true
	pickAbility(t, v, Competitive, proto.ActionPass)
}

func TestMegaFlareCountsEveryoneOnSlotZero(t *testing.T) {
	v := abilityView(model.RoleUtsuho)
	v.Private.RoleCard.Revealed = true
	v.Legal[1] = proto.ActionDTO{Type: proto.ActionAbility, Ability: content.AbilityUtsuhoMegaFlare, Params: map[string]string{"slot": "0"}}
	pickAbility(t, v, Competitive, proto.ActionAbility)
	v.State.Players[0].Slot = 0
	v.State.Players[0].Damage = 10
	pickAbility(t, v, Competitive, proto.ActionPass)
}

func TestEirinLifeGameProtectsFixedNeighborAfterSwitch(t *testing.T) {
	v := abilityView(model.RoleEirin)
	v.Private.RoleCard.Revealed = true
	v.Legal[1] = proto.ActionDTO{Type: proto.ActionAbility, Ability: content.AbilityEirinLifeGame, Params: map[string]string{"target": "jiki"}}
	v.Legal = append(v.Legal, proto.ActionDTO{Type: proto.ActionAbility, Ability: content.AbilityEirinLifeGame, Params: map[string]string{"target": "boss"}})
	if a := pickAbility(t, v, Competitive, proto.ActionAbility); a.Params["target"] != "jiki" {
		t.Fatalf("harmed right neighbor: %+v", a)
	}
	v.Private.Abilities = []proto.AbilityState{{ID: content.AbilityEirinChuutenNoTenchi, Used: true}}
	if a := pickAbility(t, v, Competitive, proto.ActionAbility); a.Params["target"] != "boss" {
		t.Fatalf("harmed left neighbor: %+v", a)
	}
}
