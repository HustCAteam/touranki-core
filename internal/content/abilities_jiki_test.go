package content_test

import (
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// TestAbilityReimuDreamSeal 验证灵梦攻击任意目标时都可把一颗骰子改成任意点数。
func TestAbilityReimuDreamSeal(t *testing.T) {
	e, g := newAbilityGame(t, 201, 3)
	reimu := turnPlayerID(g)
	forceRole(t, g, reimu, model.RoleReimu, true)
	target := otherIDs(g, reimu)[0]
	forceRole(t, g, target, model.RoleMarisa, false)

	enterAttackStep(t, e, g)
	setSlot(t, g, reimu, 0)
	setSlot(t, g, target, 0)

	rolled := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: reimu, Targets: []string{target}})

	if g.Pending == nil || g.Pending.Kind != model.PromptChooseDice {
		t.Fatalf("pending = %+v, want choose_dice", g.Pending)
	}
	if g.Pending.Context.Ability != content.AbilityReimuDreamSeal {
		t.Fatalf("prompt ability = %q, want %q", g.Pending.Context.Ability, content.AbilityReimuDreamSeal)
	}
	d4 := g.Pending.Context.D4
	if len(rolled) != 1 || rolled[0].Type != model.EventDiceRolled ||
		rolled[0].Visibility != model.VisibilityPublic || rolled[0].Data.Player != reimu ||
		rolled[0].Data.Cause != model.CauseAttack || rolled[0].Data.D4 != d4 ||
		rolled[0].Data.D6 != g.Pending.Context.D6 {
		t.Fatalf("attack roll must be public before the reaction: %+v", rolled)
	}
	rngBeforeChoice := g.RNG

	// 把六面骰改成 6，伤害应当等于 |6 − d4|（攻击者没有装备加成）。
	index := -1
	for i, option := range g.Pending.Options {
		if option.Value.Dice != nil && option.Value.Dice.Die == model.DieD6 && option.Value.Dice.Face == 6 {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatal("no d6=6 option")
	}
	events := respondOK(t, e, g, index)
	if g.RNG != rngBeforeChoice {
		t.Fatal("modifying a die must not roll again")
	}
	for _, event := range events {
		if event.Type == model.EventDiceRolled {
			t.Fatal("modifying a die must not republish the roll")
		}
	}

	want := 6 - d4
	if want < 0 {
		want = -want
	}
	if got := damageOf(events); got != want {
		t.Errorf("damage = %d, want |6−%d| = %d", got, d4, want)
	}
	if playerIn(g, reimu).Uses(content.AbilityReimuDreamSeal) == 0 {
		t.Error("dream seal use was not recorded")
	}
}

// TestAbilityMarisaMasterSpark 验证魔理沙回合开始对另一名玩家造成 1d6 伤害并累计进度。
func TestAbilityMarisaMasterSpark(t *testing.T) {
	e, g := newAbilityGame(t, 202, 3)
	marisa := startTurnWithAbility(t, e, g, model.RoleMarisa, content.AbilityMarisaMasterSpark)
	target := otherIDs(g, marisa)[0]

	respondOK(t, e, g, 0) // 使用

	if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer {
		t.Fatalf("pending = %+v, want choose_player", g.Pending)
	}
	events := respondAbilityTarget(t, e, g, target)

	got := damageOf(events)
	if got < 1 || got > 6 {
		t.Errorf("damage = %d, want 1..6 (d6)", got)
	}
	if playerIn(g, target).Damage != got {
		t.Errorf("target damage = %d, want %d", playerIn(g, target).Damage, got)
	}
	if playerIn(g, marisa).Uses(content.AbilityMarisaMasterSpark) != 1 {
		t.Error("master spark must be usable once")
	}
}

// TestAbilitySakuyaEternalMeek 验证咲夜先选择造成 1d4 伤害或获得场上的一件装备。
func TestAbilitySakuyaEternalMeek(t *testing.T) {
	t.Run("damage", func(t *testing.T) {
		e, g := newAbilityGame(t, 203, 3)
		sakuya := startTurnWithAbility(t, e, g, model.RoleSakuya, content.AbilitySakuyaEternalMeek)
		target := otherIDs(g, sakuya)[0]

		respondOK(t, e, g, 0)
		chooseAbilityOption(t, e, g, "damage")
		events := respondAbilityTarget(t, e, g, target)

		if got := damageOf(events); got < 1 || got > 4 {
			t.Errorf("damage = %d, want 1..4", got)
		}
	})

	t.Run("gain_equipment", func(t *testing.T) {
		e, g := newAbilityGame(t, 204, 3)
		sakuya := startTurnWithAbility(t, e, g, model.RoleSakuya, content.AbilitySakuyaEternalMeek)
		holder := otherIDs(g, sakuya)[0]
		playerIn(g, holder).Equipment = []string{"moriya_reaper_scythe"}

		respondOK(t, e, g, 0)
		chooseAbilityOption(t, e, g, "equipment")
		if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer {
			t.Fatalf("pending = %+v, want equipment holder choice", g.Pending)
		}
		respondAbilityTarget(t, e, g, holder)
		if g.Pending == nil || g.Pending.Kind != model.PromptChooseEquipment {
			t.Fatalf("pending = %+v, want choose_equipment", g.Pending)
		}
		respondOK(t, e, g, 0)

		if !playerIn(g, sakuya).HasEquipment("moriya_reaper_scythe") {
			t.Error("sakuya did not gain the equipment")
		}
		if playerIn(g, holder).HasEquipment("moriya_reaper_scythe") {
			t.Error("holder still has the equipment")
		}
	})
}

// TestAbilityYoumuSatelliteSlash 验证妖梦「待宵反射卫星斩」：受击后反击（可越射程）。
func TestAbilityYoumuSatelliteSlash(t *testing.T) {
	e, g := newAbilityGame(t, 205, 3)
	attacker := turnPlayerID(g)
	clearTurnStartPrompts(t, e, g, "")
	forceRole(t, g, attacker, model.RoleSakuya, false)
	youmu := otherIDs(g, attacker)[0]
	forceRole(t, g, youmu, model.RoleYoumu, true)
	playerIn(g, youmu).Equipment = []string{model.CardPhoenix, "moriya_reaper_scythe"}

	enterAttackStep(t, e, g)
	setSlot(t, g, attacker, 0)
	setSlot(t, g, youmu, areaPartner(t, 0)) // 同区域（反击本身不校验射程，但攻击宣言要求同区域）

	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: attacker, Targets: []string{youmu}})

	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityYoumuSatelliteSlash {
		t.Fatalf("pending = %+v, want the counter prompt", g.Pending)
	}
	if g.Pending.Player != youmu {
		t.Fatalf("prompt player = %q, want the victim %q", g.Pending.Player, youmu)
	}

	events := respondOK(t, e, g, 0)
	requiredEvents(t, events, model.EventDamage)
	if playerIn(g, youmu).Uses(content.AbilityYoumuSatelliteSlash) == 0 {
		t.Error("counter use was not recorded")
	}
	// 反击造成伤害的目标是攻击者。
	found := false
	for _, event := range events {
		if event.Type == model.EventDamage && event.Data.Player == attacker {
			found = true
		}
	}
	if !found {
		t.Errorf("no damage to the attacker in %v", eventTypes(events))
	}
}

// TestAbilitySanaeMiracleFruit 验证早苗可放弃本次普通攻击，改为回复任意玩家等同攻击伤害的数值。
func TestAbilitySanaeMiracleFruit(t *testing.T) {
	e, g := newAbilityGame(t, 206, 3)
	sanae := turnPlayerID(g)
	clearTurnStartPrompts(t, e, g, "")
	forceRole(t, g, sanae, model.RoleSanae, true)
	target := otherIDs(g, sanae)[0]
	forceRole(t, g, target, model.RoleReimu, false)
	playerIn(g, sanae).Equipment = []string{model.CardPhoenix}
	setDamage(t, g, sanae, 5)

	enterAttackStep(t, e, g)
	setSlot(t, g, sanae, 0)
	setSlot(t, g, target, 0)
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: sanae, Targets: []string{target}})

	if g.Pending == nil || g.Pending.Context.Ability != content.AbilitySanaeMiracleFruit {
		t.Fatalf("pending = %+v, want Sanae replacement choice", g.Pending)
	}
	respondOK(t, e, g, 0)
	events := respondAbilityTarget(t, e, g, sanae)

	if got := playerIn(g, target).Damage; got != 0 {
		t.Errorf("attack target damage = %d, want 0", got)
	}
	healed := 0
	for _, event := range events {
		if event.Type == model.EventHeal && event.Data.Amount != nil {
			healed += *event.Data.Amount
		}
	}
	if healed < 1 || healed > 4 {
		t.Errorf("heal = %d, want Phoenix attack damage 1..4", healed)
	}
	if got := playerIn(g, sanae).Damage; got != 5-healed {
		t.Errorf("sanae damage = %d, want %d", got, 5-healed)
	}
}

// respondAbilityTarget 在「选择一名玩家」的询问里选中 target，并返回该次响应的事件。
func respondAbilityTarget(t *testing.T, e *engine.Engine, g *model.Game, target string) []model.Event {
	t.Helper()
	for i, option := range g.Pending.Options {
		if option.Value.Str == target {
			return respondOK(t, e, g, i)
		}
	}
	t.Fatalf("target %q not among prompt options", target)
	return nil
}
