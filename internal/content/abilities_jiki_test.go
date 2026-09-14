package content_test

import (
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// TestAbilityReimuDreamSeal 验证灵梦「夢想封印」：攻击已公开的 BOSS 时改一颗骰子（歧义 5：掷后询问）。
func TestAbilityReimuDreamSeal(t *testing.T) {
	e, g := newAbilityGame(t, 201, 3)
	reimu := turnPlayerID(g)
	forceRole(t, g, reimu, model.RoleReimu, true)
	target := otherIDs(g, reimu)[0]
	forceRole(t, g, target, model.RoleRemilia, true) // 已公开的 BOSS

	enterAttackStep(t, e, g)
	setSlot(t, g, reimu, 0)
	setSlot(t, g, target, 0)

	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: reimu, Targets: []string{target}})

	if g.Pending == nil || g.Pending.Kind != model.PromptChooseDice {
		t.Fatalf("pending = %+v, want choose_dice", g.Pending)
	}
	if g.Pending.Context.Ability != content.AbilityReimuDreamSeal {
		t.Fatalf("prompt ability = %q, want %q", g.Pending.Context.Ability, content.AbilityReimuDreamSeal)
	}
	d4 := g.Pending.Context.D4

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

// TestAbilityMarisaMasterSpark 验证魔理沙「マスタースパーク」：指定 1 人，受到 d6 点伤害（1 次）。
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

// TestAbilitySakuyaEternalMeek 验证咲夜「エターナルミーク」：造成 d4 伤害或夺取 1 件装备。
func TestAbilitySakuyaEternalMeek(t *testing.T) {
	t.Run("damage", func(t *testing.T) {
		e, g := newAbilityGame(t, 203, 3)
		sakuya := startTurnWithAbility(t, e, g, model.RoleSakuya, content.AbilitySakuyaEternalMeek)
		target := otherIDs(g, sakuya)[0]

		respondOK(t, e, g, 0)
		events := respondAbilityTarget(t, e, g, target)

		if got := damageOf(events); got < 1 || got > 4 {
			t.Errorf("damage = %d, want 1..4 (d4)", got)
		}
	})

	t.Run("steal_equipment", func(t *testing.T) {
		e, g := newAbilityGame(t, 204, 3)
		sakuya := startTurnWithAbility(t, e, g, model.RoleSakuya, content.AbilitySakuyaEternalMeek)
		target := otherIDs(g, sakuya)[0]
		playerIn(g, target).Equipment = []string{"moriya_reaper_scythe"}

		// 先放弃回合开始的询问，再用带参的 ability 动作夺取装备。
		respondOK(t, e, g, 1)
		doOK(t, e, g, engine.Action{
			Type: engine.ActionAbility, From: sakuya, Ability: content.AbilitySakuyaEternalMeek,
			Params: map[string]string{"target": target, "mode": "equipment"},
		})

		if !playerIn(g, sakuya).HasEquipment("moriya_reaper_scythe") {
			t.Error("sakuya did not gain the equipment")
		}
		if playerIn(g, target).HasEquipment("moriya_reaper_scythe") {
			t.Error("target still holds the equipment")
		}
	})
}

// TestAbilityYoumuSatelliteSlash 验证妖梦「待宵反射卫星斩」：受击后反击（可越射程）。
func TestAbilityYoumuSatelliteSlash(t *testing.T) {
	e, g := newAbilityGame(t, 205, 3)
	attacker := turnPlayerID(g)
	forceRole(t, g, attacker, model.RoleReimu, true)
	clearTurnStartPrompts(t, e, g, "") // 清掉 start 时按随机角色弹出的能力询问
	youmu := otherIDs(g, attacker)[0]
	forceRole(t, g, youmu, model.RoleYoumu, true)
	playerIn(g, attacker).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}

	enterAttackStep(t, e, g)
	setSlot(t, g, attacker, 0)
	setSlot(t, g, youmu, 1) // 射程内（反击本身不校验射程）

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

// TestAbilitySanaeMiracleFruit 验证早苗「ミラクルフルーツ」：攻击失败 / 0 伤害时重掷并回复。
func TestAbilitySanaeMiracleFruit(t *testing.T) {
	// 骰目随机：找一个「攻击造成 0 伤害」的种子来触发重掷。
	for seed := int64(200); seed <= 400; seed++ {
		e, g := newAbilityGame(t, seed, 3)
		for _, p := range g.Players {
			forceRole(t, g, p.ID, model.RoleReimu, false) // 先全部换成无回合开始能力的角色
		}
		sanae := turnPlayerID(g)
		forceRole(t, g, sanae, model.RoleSanae, true)
		clearTurnStartPrompts(t, e, g, "") // 清掉 start 时按随机角色弹出的能力询问
		target := otherIDs(g, sanae)[0]
		forceRole(t, g, target, model.RoleReimu, false)
		setDamage(t, g, sanae, 4)

		enterAttackStep(t, e, g)
		setSlot(t, g, sanae, 0)
		setSlot(t, g, target, 0)

		doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: sanae, Targets: []string{target}})
		if g.Pending == nil || g.Pending.Context.Ability != content.AbilitySanaeMiracleFruit {
			continue // 本次攻击没有失败，换种子
		}

		events := respondOK(t, e, g, 0)
		requiredEvents(t, events, model.EventDamage)
		if playerIn(g, sanae).Uses(content.AbilitySanaeMiracleFruit) == 0 {
			t.Error("miracle fruit use was not recorded")
		}
		if got := playerIn(g, sanae).Damage; got > 4 {
			t.Errorf("sanae damage = %d, want <= 4（重掷只回复不回伤）", got)
		}
		return
	}
	t.Skip("no seed produced a failed attack within the searched range")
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
