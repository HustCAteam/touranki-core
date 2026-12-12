package bot

import (
	"slices"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

// 五人通常局。只有座位 1、2 在射程内，身份和装备都按可见视图提供。
func combatView(me, first, second, fourth, fifth string) DecisionView {
	roles := content.Roles()
	v := DecisionView{
		PlayerID: "me",
		State: proto.State{Phase: string(model.PhaseRunning), Mode: string(model.ModeNormal),
			Turn: proto.TurnState{Player: "me", Step: string(model.StepAttack)}},
		Ruleset: proto.RulesetDTO{Mode: string(model.ModeNormal), Abilities: true},
		Private: proto.Private{RoleCard: &proto.RoleCard{ID: me, HP: roles[me].HP, Camp: string(roles[me].Camp), Revealed: true}},
		Legal: []proto.ActionDTO{
			{Type: proto.ActionAttack, Targets: []string{"b"}},
			{Type: proto.ActionPass},
			{Type: proto.ActionAttack, Targets: []string{"a"}},
		},
	}
	ids := [...]string{"me", "a", "b", "c", "d"}
	for i, id := range [...]string{me, first, second, fourth, fifth} {
		r := roles[id]
		v.State.Players = append(v.State.Players, proto.PlayerState{
			ID: ids[i], Seat: i, Slot: i / 3, Alive: true, Revealed: true, HP: new(r.HP),
			Role: &proto.RoleBrief{ID: id, Camp: string(r.Camp)},
		})
	}
	return v
}

func withSpark(v *DecisionView) {
	v.State.Players[0].Equipment = []string{model.CardMasterSpark}
	v.Legal = append(v.Legal, proto.ActionDTO{Type: proto.ActionAttack, AttackAll: true, Targets: []string{"b", "a"}})
}

func wantCombat(t *testing.T, v DecisionView, mode AutomationMode, want string) {
	t.Helper()
	order := NewPolicy().Rank(v, mode)
	if len(order) == 0 {
		t.Fatal("no ranked combat action")
	}
	a := v.Legal[order[0]]
	if want == "pass" && a.Type == proto.ActionPass || want == "all" && a.AttackAll ||
		a.Type == proto.ActionAttack && !a.AttackAll && len(a.Targets) == 1 && (want == "single" || a.Targets[0] == want) {
		return
	}
	t.Fatalf("wanted %s, got %+v", want, a)
}

func TestCombatFinishesEnemyButPassesOnFriendlyFire(t *testing.T) {
	v := combatView(model.RoleMarisa, model.RoleYuyuko, model.RoleYukari, model.RoleSakuya, model.RoleKaguya)
	v.State.Players[2].Damage = 11
	wantCombat(t, v, Competitive, "b")
	slices.Reverse(v.Legal)
	v.State.Players[1].ID, v.Legal[0].Targets[0] = "zzz", "zzz"
	wantCombat(t, v, Competitive, "b")
	v.State.Players[2].AttackImmune = true
	wantCombat(t, v, Competitive, "zzz")
	v.State.Players[1].AttackImmune = true
	wantCombat(t, v, Competitive, "pass")

	v = combatView(model.RoleMarisa, model.RoleSakuya, model.RoleYuyuko, model.RoleYukari, model.RoleKaguya)
	v.State.Players[1].Damage = 13
	v.State.Players[2].AttackImmune = true
	wantCombat(t, v, Competitive, "pass")
	// 火鸟强制宣言时选不造成伤害的目标，不击杀队友。
	v.State.Players[0].Equipment = []string{model.CardPhoenix}
	v.Legal = slices.Delete(v.Legal, 1, 2)
	for _, mode := range []AutomationMode{Competitive, Conservative} {
		wantCombat(t, v, mode, "b")
	}
}

func TestCombatForcedAttackMinimizesDamageAfterArmor(t *testing.T) {
	v := combatView(model.RoleMarisa, model.RoleReimu, model.RoleSakuya, model.RoleYuyuko, model.RoleKaguya)
	v.State.Mode, v.Ruleset.Mode = string(model.ModeLunatic), string(model.ModeLunatic)
	v.State.Players[0].Equipment = []string{model.CardPhoenix}
	v.Legal = slices.Delete(v.Legal, 1, 2)
	for _, mode := range []AutomationMode{Competitive, Conservative} {
		a, b := &v.State.Players[1], &v.State.Players[2]
		a.Equipment, b.Equipment = nil, []string{model.CardHakureiPad}
		wantCombat(t, v, mode, "b")
		a.Equipment, b.Equipment = b.Equipment, nil
		wantCombat(t, v, mode, "a")
	}
}

func TestCombatVampireCountsOnlyDamagedTargetsAndMustSurvive(t *testing.T) {
	v := combatView(model.RoleRemilia, model.RoleSakuya, model.RoleMarisa, model.RoleYuyuko, model.RoleKaguya)
	withSpark(&v)
	me := &v.State.Players[0]
	me.Equipment = append(me.Equipment, model.CardExpandedOnbashira)
	me.Damage = 5
	wantCombat(t, v, Competitive, "all")
	v.State.Players[2].AttackImmune = true
	wantCombat(t, v, Competitive, "a")
	v.State.Players[2].AttackImmune = false
	me.Damage = 12 // 同点也至少自伤 1；吸血不能复活。
	wantCombat(t, v, Competitive, "single")
	me.Damage = 5
	me.Revealed, v.Private.RoleCard.Revealed = false, false
	me.Role, me.HP = nil, nil
	wantCombat(t, v, Competitive, "single")
}

func TestCombatPhoenixRemovesLethalFifthPoint(t *testing.T) {
	v := combatView(model.RoleRemilia, model.RoleMarisa, model.RoleSakuya, model.RoleNue, model.RoleCirno)
	withSpark(&v)
	v.State.Players[0].Damage = 8
	wantCombat(t, v, Competitive, "single")
	v.State.Players[0].Equipment = append(v.State.Players[0].Equipment, model.CardPhoenix)
	v.Legal = slices.Delete(v.Legal, 1, 2)
	wantCombat(t, v, Competitive, "all")
}

func TestCombatAvoidsSurvivingYoumuCounter(t *testing.T) {
	v := combatView(model.RoleUtsuho, model.RoleYoumu, model.RoleYuyuko, model.RoleSakuya, model.RoleCirno)
	v.State.Players[0].Damage = 10
	v.State.Players[0].Equipment = []string{model.CardExpandedOnbashira}
	wantCombat(t, v, Competitive, "pass")
	v.Ruleset.Abilities = false
	wantCombat(t, v, Competitive, "a")
	v.Ruleset.Abilities = true
	v.State.Players[1].Damage = 12 // 有效伤害必定致死，不能反击。
	wantCombat(t, v, Competitive, "a")
}

func TestCombatDoesNotGiveSurvivingCirnoTheWin(t *testing.T) {
	v := combatView(model.RoleYuyuko, model.RoleMarisa, model.RoleSakuya, model.RoleNue, model.RoleCirno)
	withSpark(&v)
	v.State.Players[0].Equipment = append(v.State.Players[0].Equipment, model.CardExpandedOnbashira)
	v.State.Players[1].Damage, v.State.Players[2].Damage = 11, 13
	wantCombat(t, v, Competitive, "single")
	v.State.Players[2].Alive = false
	v.Legal = v.Legal[1:3] // 只剩击杀最后一名自机或放弃，击杀会让琪露诺独胜。
	wantCombat(t, v, Competitive, "pass")
	v.State.Players[4].Alive = false
	wantCombat(t, v, Competitive, "a")
}

func TestCombatJointWipeWinsEvenIfAttackerDies(t *testing.T) {
	v := combatView(model.RoleYuyuko, model.RoleMarisa, model.RoleSakuya, model.RoleNue, model.RoleKaguya)
	withSpark(&v)
	v.State.Players[0].Equipment = append(v.State.Players[0].Equipment, model.CardExpandedOnbashira)
	v.State.Players[0].Damage = 13
	v.State.Players[1].Damage = 11
	v.State.Players[2].Damage = 13
	wantCombat(t, v, Competitive, "all")
	v.Legal = slices.Delete(v.Legal, 1, 2)
	v.State.Players[0].Equipment = append(v.State.Players[0].Equipment, model.CardPhoenix)
	wantCombat(t, v, Conservative, "single")
	v.State.Players[2].Damage = 0
	wantCombat(t, v, Competitive, "a")
}
