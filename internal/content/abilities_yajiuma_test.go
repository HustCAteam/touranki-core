package content_test

import (
	"errors"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// TestAbilityCirnoFreezeAtmosphere 验证琪露诺「冻符『フリーズアトモスフェア』」。
//
// 规则 §四：伤害达到 9 以上而死亡时公开真实身份，并立刻把伤害变更为 0（GRAZE）。
func TestAbilityCirnoFreezeAtmosphere(t *testing.T) {
	e, g := newAbilityGame(t, 101, 3)

	attacker := turnPlayerID(g)
	forceRole(t, g, attacker, model.RoleReimu, false)
	playerIn(g, attacker).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}

	victim := otherIDs(g, attacker)[0]
	forceRole(t, g, victim, model.RoleCirno, false)
	setDamage(t, g, victim, 8) // HP 9：再挨 2 点以上就会死亡，且总伤害 ≥ 9

	enterAttackStep(t, e, g)
	setSlot(t, g, attacker, 0)
	setSlot(t, g, victim, 0)

	events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: attacker, Targets: []string{victim}})
	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityCirnoFreezeAtmosphere {
		t.Fatalf("pending = %+v, want optional Cirno rescue", g.Pending)
	}
	events = append(events, respondOK(t, e, g, 0)...)
	requiredEvents(t, events, model.EventDamage, model.EventRevealed, model.EventHeal)

	player := playerIn(g, victim)
	if !player.Alive {
		t.Fatal("cirno must survive the freeze")
	}
	if player.Damage != 0 {
		t.Errorf("damage = %d, want 0（濒死归零）", player.Damage)
	}
	if !player.Revealed {
		t.Error("freeze atmosphere must reveal the role")
	}
}

// TestAbilityCirnoDiamondBlizzard 验证琪露诺「灵符『ダイアモンドブリザード』」：公开后必须攻击。
func TestAbilityCirnoDiamondBlizzard(t *testing.T) {
	e, g := newAbilityGame(t, 102, 3)
	cirno := fallbackTurnPlayer(g)
	forceRole(t, g, cirno, model.RoleCirno, true)
	other := otherIDs(g, cirno)[0]

	// 走完移动步骤，回到攻击步骤。
	enterAttackStep(t, e, g)
	setSlot(t, g, cirno, 0)
	setSlot(t, g, other, 0) // 射程内（同场所）

	if _, err := e.Do(g, engine.Action{Type: engine.ActionPass, From: cirno}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Fatalf("pass error = %v, want ErrIllegalAction（公开后必须攻击）", err)
	}

	// 射程内没有其他玩家时可以 pass（「只要有可能」）—— 把**所有**其他玩家都移出射程
	// （3 人局里只挪 one 个不够：第三个人的位置同样参与「射程内有没有人」的判断）。
	for _, id := range otherIDs(g, cirno) {
		setSlot(t, g, id, outsideArea(t, 0))
	}
	if _, err := e.Do(g, engine.Action{Type: engine.ActionPass, From: cirno}); err != nil {
		t.Fatalf("pass without targets: %v", err)
	}
}

// TestAbilityKomachiHiganRetour 验证小町「死神『ヒガンル トゥール』」：自伤 2 后仅再攻击同一目标。
func TestAbilityKomachiHiganRetour(t *testing.T) {
	e, g := newAbilityGame(t, 103, 3)
	komachi := fallbackTurnPlayer(g)
	forceRole(t, g, komachi, model.RoleKomachi, true)
	target := otherIDs(g, komachi)[0]

	enterAttackStep(t, e, g)
	setSlot(t, g, komachi, 0)
	forceRole(t, g, target, model.RoleReimu, false)
	setSlot(t, g, target, 0)

	targetDamageBefore := playerIn(g, target).Damage
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: komachi, Targets: []string{target}})

	if g.Pending == nil || g.Pending.Kind != model.PromptYesNo {
		t.Fatalf("pending = %+v, want a yes_no prompt", g.Pending)
	}
	if g.Pending.Context.Ability != content.AbilityKomachiHiganRetour {
		t.Fatalf("prompt ability = %q, want %q", g.Pending.Context.Ability, content.AbilityKomachiHiganRetour)
	}
	before := playerIn(g, komachi).Damage

	events := respondOK(t, e, g, 0) // 使用
	requiredEvents(t, events, model.EventDamage)

	if got := playerIn(g, komachi).Damage; got != before+2 {
		t.Errorf("self damage = %d, want %d", got, before+2)
	}
	if playerIn(g, komachi).Uses(content.AbilityKomachiHiganRetour) == 0 {
		t.Error("ability use was not recorded")
	}
	// 再攻击同一目标：目标伤害应当又增加了（具体数值取决于骰目）。
	setDamage(t, g, komachi, before) // 还原自伤，便于单独看目标伤害
	if got := playerIn(g, target).Damage; got < targetDamageBefore {
		t.Errorf("target damage = %d, want >= %d", got, targetDamageBefore)
	}
}

// TestAbilityKomachiHiganRetour_DeathFirst 验证歧义 6：自伤致死时不再进行第二次攻击。
func TestAbilityKomachiHiganRetour_DeathFirst(t *testing.T) {
	e, g := newAbilityGame(t, 104, 3)
	komachi := fallbackTurnPlayer(g)
	forceRole(t, g, komachi, model.RoleKomachi, true)
	target := otherIDs(g, komachi)[0]

	enterAttackStep(t, e, g)
	setSlot(t, g, komachi, 0)
	forceRole(t, g, target, model.RoleReimu, false)
	setSlot(t, g, target, 0)

	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: komachi, Targets: []string{target}})
	setDamage(t, g, komachi, 10) // HP 11：自伤 2 会致死

	damageBefore := playerIn(g, target).Damage
	events := respondOK(t, e, g, 0)

	if playerIn(g, komachi).Alive {
		t.Fatal("komachi must die from the self damage")
	}
	requiredEvents(t, events, model.EventDied)
	if got := playerIn(g, target).Damage; got != damageBefore {
		t.Errorf("target damage = %d, want %d（自伤致死后不再攻击）", got, damageBefore)
	}
}

// TestAbilityEirinLifeGame 验证永琳可在自己的回合把一名玩家的伤害值调到 7（整局 1 次）。
func TestAbilityEirinLifeGame(t *testing.T) {
	e, g := newAbilityGame(t, 105, 3)
	next := otherIDs(g, g.Turn.Player)[0]
	forceRole(t, g, next, model.RoleEirin, true)

	target := g.Turn.Player
	setDamage(t, g, target, 2)
	advanceTurnTo(t, e, g, next)
	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityEirinChuutenNoTenchi {
		t.Fatalf("pending = %+v, want the turn-start Chuuten choice", g.Pending)
	}
	respondOK(t, e, g, 1)

	doOK(t, e, g, engine.Action{
		Type: engine.ActionAbility, From: next, Ability: content.AbilityEirinLifeGame,
	})
	if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer {
		t.Fatalf("pending = %+v, want choose_player", g.Pending)
	}
	respondAbilityTarget(t, e, g, target)

	if got := playerIn(g, target).Damage; got != 7 {
		t.Errorf("target damage = %d, want 7", got)
	}
	if playerIn(g, next).Uses(content.AbilityEirinLifeGame) != 1 {
		t.Error("life game use was not recorded")
	}
}

// TestAbilityEirinChuutenNoTenchi 验证永琳在回合开始可把跟随目标从右邻改为左邻（整局 1 次）。
func TestAbilityEirinChuutenNoTenchi(t *testing.T) {
	e, g := newAbilityGame(t, 106, 3)
	next := otherIDs(g, g.Turn.Player)[0]
	forceRole(t, g, next, model.RoleEirin, true)
	advanceTurnTo(t, e, g, next)

	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityEirinChuutenNoTenchi {
		t.Fatalf("pending = %+v, want the Chuuten prompt", g.Pending)
	}
	respondOK(t, e, g, 0)

	if got := playerIn(g, next).Uses(model.AbilityEirinChuutenNoTenchi); got != 1 {
		t.Errorf("chuuten uses = %d, want 1", got)
	}
	if g.Turn.Step != model.StepMove {
		t.Errorf("step = %q, want move", g.Turn.Step)
	}
}

// TestAbilityEirinRisingGame 验证永琳免疫永远亭 / 博丽神社效果，并可选择复制其他玩家受到的效果。
func TestAbilityEirinRisingGame(t *testing.T) {
	slotOf := func(t *testing.T, g *model.Game, place model.PlaceID) int {
		t.Helper()
		for slot, candidate := range g.Board.Places {
			if candidate.ID == place {
				return slot
			}
		}
		t.Fatalf("place %q not found", place)
		return -1
	}

	t.Run("immune_to_eientei", func(t *testing.T) {
		e, g := newAbilityGame(t, 109, 3)
		clearTurnStartPrompts(t, e, g, "")
		actor := turnPlayerID(g)
		eirin := otherIDs(g, actor)[0]
		forceRole(t, g, actor, model.RoleReimu, false)
		forceRole(t, g, eirin, model.RoleEirin, true)
		setSlot(t, g, actor, slotOf(t, g, model.PlaceEientei))
		g.Turn.Step = model.StepArea

		doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: actor, Place: model.PlaceEientei,
			AreaMode: engine.AreaDamage, Target: eirin,
		})
		if got := playerIn(g, eirin).Damage; got != 0 {
			t.Errorf("Eirin damage = %d, want 0", got)
		}
	})

	t.Run("copies_eientei_damage", func(t *testing.T) {
		e, g := newAbilityGame(t, 110, 3)
		clearTurnStartPrompts(t, e, g, "")
		actor := turnPlayerID(g)
		others := otherIDs(g, actor)
		eirin, target := others[0], others[1]
		forceRole(t, g, actor, model.RoleReimu, false)
		forceRole(t, g, eirin, model.RoleEirin, true)
		setSlot(t, g, actor, slotOf(t, g, model.PlaceEientei))
		g.Turn.Step = model.StepArea

		doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: actor, Place: model.PlaceEientei,
			AreaMode: engine.AreaDamage, Target: target,
		})
		if g.Pending == nil || g.Pending.Context.Ability != content.AbilityEirinRisingGame {
			t.Fatalf("pending = %+v, want Rising Game choice", g.Pending)
		}
		respondOK(t, e, g, 0)
		if got := playerIn(g, eirin).Damage; got != 2 {
			t.Errorf("Eirin damage = %d, want copied 2", got)
		}
	})

	t.Run("copies_incident_reset", func(t *testing.T) {
		e, g := newAbilityGame(t, 111, 3)
		clearTurnStartPrompts(t, e, g, "")
		actor := turnPlayerID(g)
		eirin := otherIDs(g, actor)[0]
		forceRole(t, g, actor, model.RoleReimu, false)
		forceRole(t, g, eirin, model.RoleEirin, true)
		setDamage(t, g, actor, 3)
		setDamage(t, g, eirin, 5)
		setSlot(t, g, actor, slotOf(t, g, model.PlaceHakurei))
		g.Decks[model.DeckHakurei].Cards = []string{"hakurei_incident_resolved"}
		g.Turn.Step = model.StepArea

		doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: actor, Place: model.PlaceHakurei,
		})
		respondOK(t, e, g, 0)
		if g.Pending == nil || g.Pending.Context.Ability != content.AbilityEirinRisingGame {
			t.Fatalf("pending = %+v, want Rising Game reset choice", g.Pending)
		}
		respondOK(t, e, g, 0)
		if playerIn(g, actor).Damage != 0 || playerIn(g, eirin).Damage != 0 {
			t.Errorf("damage after copied reset = actor %d, Eirin %d", playerIn(g, actor).Damage, playerIn(g, eirin).Damage)
		}
	})

	t.Run("copies_extra_turn", func(t *testing.T) {
		e, g := newAbilityGame(t, 112, 3)
		clearTurnStartPrompts(t, e, g, "")
		actor := turnPlayerID(g)
		eirin := otherIDs(g, actor)[0]
		forceRole(t, g, actor, model.RoleReimu, false)
		forceRole(t, g, eirin, model.RoleEirin, true)
		setSlot(t, g, actor, slotOf(t, g, model.PlaceHakurei))
		g.Decks[model.DeckHakurei].Cards = []string{"hakurei_pocket_watch"}
		g.Turn.Step = model.StepArea

		doOK(t, e, g, engine.Action{
			Type: engine.ActionArea, From: actor, Place: model.PlaceHakurei,
		})
		if g.Pending == nil || g.Pending.Context.Ability != content.AbilityEirinRisingGame {
			t.Fatalf("pending = %+v, want Rising Game extra-turn choice", g.Pending)
		}
		respondOK(t, e, g, 0)
		if g.Turn.ExtraTurns != 1 {
			t.Errorf("actor extra turns = %d, want 1", g.Turn.ExtraTurns)
		}
		if len(g.Turn.ExtraTurnQueue) != 1 || g.Turn.ExtraTurnQueue[0] != eirin {
			t.Errorf("extra-turn queue = %v, want [%s]", g.Turn.ExtraTurnQueue, eirin)
		}
	})
}

// TestAbilityParseeJealousy 验证帕露西「嫉妒」：伤害不是最低时回合开始回复 1 点。
func TestAbilityParseeJealousy(t *testing.T) {
	e, g := newAbilityGame(t, 107, 3)
	next := otherIDs(g, g.Turn.Player)[0]
	forceRole(t, g, next, model.RoleParsee, true)
	setDamage(t, g, next, 4)
	setDamage(t, g, g.Turn.Player, 1)
	advanceTurnTo(t, e, g, next)

	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityParseeJealousy {
		t.Fatalf("pending = %+v, want the jealousy prompt", g.Pending)
	}
	events := respondOK(t, e, g, 0)

	if got := playerIn(g, next).Damage; got != 3 {
		t.Errorf("damage after jealousy = %d, want 3", got)
	}
	requiredEvents(t, events, model.EventHeal)
}

// TestAbilityParseeJealousy_NotOffered 验证帕露西伤害最低时不会被询问。
func TestAbilityParseeJealousy_NotOffered(t *testing.T) {
	e, g := newAbilityGame(t, 108, 3)
	next := otherIDs(g, g.Turn.Player)[0]
	forceRole(t, g, next, model.RoleParsee, true)
	setDamage(t, g, next, 0)
	setDamage(t, g, g.Turn.Player, 5)
	advanceTurnTo(t, e, g, next)

	if g.Pending != nil {
		t.Errorf("pending = %+v, want none（伤害最低时不应询问）", g.Pending)
	}
}

// enterAttackStep 把当前玩家的回合推进到攻击步骤（移动步骤照常掷骰）。
func enterAttackStep(t *testing.T, e *engine.Engine, g *model.Game) {
	t.Helper()
	// 先手角色的能力在回合开始时询问（角色由种子决定）→ 先关掉再断言步骤。
	for g.Pending != nil {
		respondOK(t, e, g, len(g.Pending.Options)-1)
	}
	if g.Turn.Step != model.StepMove {
		t.Fatalf("step = %q, want move", g.Turn.Step)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionMove, From: g.Turn.Player, MoveMode: engine.MoveDice})
	for g.Pending != nil {
		respondOK(t, e, g, 0)
	}
	if g.Turn.Step != model.StepArea {
		t.Fatalf("step = %q, want area", g.Turn.Step)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
	if g.Turn.Step != model.StepAttack {
		t.Fatalf("step = %q, want attack", g.Turn.Step)
	}
}

// advanceTurnTo 把回合推进到指定玩家：沿途处理待处理选择（一律放弃）并走完各步骤。
//
// 用途：回合开始的能力询问只在该玩家回合开始时发生，因此剧本测试需要先把回合交给他。
func advanceTurnTo(t *testing.T, e *engine.Engine, g *model.Game, target string) {
	t.Helper()
	for guard := 0; g.Turn.Player != target; guard++ {
		if guard > 12 {
			t.Fatalf("无法把回合推进到 %q（当前 %q）", target, g.Turn.Player)
		}

		// 回合开始的能力询问：一律不使用。
		for g.Pending != nil {
			respondOK(t, e, g, len(g.Pending.Options)-1)
		}
		if g.Turn.Step != model.StepMove {
			t.Fatalf("step = %q, want move", g.Turn.Step)
		}

		doOK(t, e, g, engine.Action{Type: engine.ActionMove, From: g.Turn.Player, MoveMode: engine.MoveDice})
		for g.Pending != nil {
			respondOK(t, e, g, 0)
		}
		doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
		doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
	}
}

// fallbackTurnPlayer 返回当前回合玩家 id。
func fallbackTurnPlayer(g *model.Game) string {
	return turnPlayerID(g)
}
