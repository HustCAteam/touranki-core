package engine_test

import (
	"testing"

	"touranki-core/internal/engine"
	"touranki-core/internal/model"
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
