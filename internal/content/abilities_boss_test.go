package content_test

import (
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// startTurnWithAbility 把回合交给拥有指定能力的玩家，并要求其回合开始出现该能力的询问。
//
// 用途：回合开始的能力只在拥有者回合开始时询问，所以剧本测试先把回合轮给他。
func startTurnWithAbility(t *testing.T, e *engine.Engine, g *model.Game, roleID, abilityID string) string {
	t.Helper()
	next := otherIDs(g, g.Turn.Player)[0]
	forceRole(t, g, next, roleID, true)
	advanceTurnTo(t, e, g, next)

	if g.Pending == nil || g.Pending.Context.Ability != abilityID {
		t.Fatalf("pending = %+v, want the %q prompt", g.Pending, abilityID)
	}
	return next
}

// TestAbilityYuyukoBloom 验证幽幽子「開花」：按死亡人数追加回合（1 次）。
func TestAbilityYuyukoBloom(t *testing.T) {
	e, g := newAbilityGame(t, 301, 4)
	others := otherIDs(g, g.Turn.Player)
	forceRole(t, g, g.Turn.Player, model.RoleRemilia, false)
	forceRole(t, g, others[0], model.RoleReimu, false)
	forceRole(t, g, others[1], model.RoleMarisa, false)
	playerIn(g, others[1]).Alive = false // 已死亡 1 人（不触发任何阵营条件）

	yuyuko := startTurnWithAbility(t, e, g, model.RoleYuyuko, content.AbilityYuyukoBloom)
	events := respondOK(t, e, g, 0)

	if got := g.Turn.ExtraTurns; got != 1 {
		t.Errorf("extra turns = %d, want 1", got)
	}
	requiredEvents(t, events, model.EventExtraTurn)
	if playerIn(g, yuyuko).Uses(content.AbilityYuyukoBloom) == 0 {
		t.Error("bloom use was not recorded")
	}
}

// TestAbilityUtsuhoMegaFlare 验证空「メガフレア」：指定场所，对其上全体造成 1 点伤害。
func TestAbilityUtsuhoMegaFlare(t *testing.T) {
	e, g := newAbilityGame(t, 302, 3)
	utsuho := startTurnWithAbility(t, e, g, model.RoleUtsuho, content.AbilityUtsuhoMegaFlare)
	other := otherIDs(g, utsuho)[0]
	setSlot(t, g, utsuho, 1)
	setSlot(t, g, other, 1)

	respondOK(t, e, g, 0) // 使用

	if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlaceCard {
		t.Fatalf("pending = %+v, want choose_place_card", g.Pending)
	}
	var events []model.Event
	for i, option := range g.Pending.Options {
		if option.Value.Int != nil && *option.Value.Int == 1 {
			events = respondOK(t, e, g, i)
			break
		}
	}

	for _, id := range []string{utsuho, other} {
		if got := playerIn(g, id).Damage; got != 1 {
			t.Errorf("player %q damage = %d, want 1", id, got)
		}
	}
	requiredEvents(t, events, model.EventDamage)
}

// TestAbilityUtsuhoNuclearRampage 验证空「核反应失控」：骰目对应场所全体 3 点伤害，合计 7 无伤。
func TestAbilityUtsuhoNuclearRampage(t *testing.T) {
	e, g := newAbilityGame(t, 303, 3)
	startTurnWithAbility(t, e, g, model.RoleUtsuho, content.AbilityUtsuhoMegaFlare)

	respondOK(t, e, g, 1) // 放弃「メガフレア」
	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityUtsuhoNuclearRampage {
		t.Fatalf("pending = %+v, want the nuclear rampage prompt", g.Pending)
	}
	events := respondOK(t, e, g, 0)

	// 效果：骰目对应的场所上全体各受 3 点伤害；没有场所匹配该骰目（例如合计 7）时无伤。
	//
	// 注意事项：命中哪些人取决于盘面落位与骰目，两者都由 seed 决定；因此这里按「骰目 →
	// 场所 → 该场所上的玩家」推导期望值，而不是假定一定有或一定没有受害者。
	sum := diceSumOf(events)
	target := placeForSum(g, sum)
	damaged := map[string]int{}
	for _, event := range events {
		if event.Type != model.EventDamage {
			continue
		}
		if event.Data.Amount == nil || *event.Data.Amount != 3 {
			t.Errorf("damage = %v, want 3", event.Data.Amount)
		}
		damaged[event.Data.Player]++
	}

	want := 0
	for _, p := range g.Players {
		hit := target >= 0 && p.Slot == target
		if hit {
			want++
		}
		if got := damaged[p.ID]; got > 0 != hit {
			t.Errorf("player %q 在场所 %d（骰目合计 %d，目标场所 %d）：伤害事件 %d 次，期望命中=%v",
				p.ID, p.Slot, sum, target, got, hit)
		}
		if hit && p.Damage != 3 {
			t.Errorf("player %q damage = %d, want 3", p.ID, p.Damage)
		}
		if !hit && p.Damage != 0 {
			t.Errorf("player %q damage = %d, want 0", p.ID, p.Damage)
		}
	}
	if len(damaged) != want {
		t.Errorf("受到伤害的玩家数 = %d, want %d（骰目合计 %d，目标场所 %d）", len(damaged), want, sum, target)
	}
}

// placeForSum 返回骰目合计对应场所的槽位号；没有场所匹配时返回 -1。
func placeForSum(g *model.Game, sum int) int {
	for slot, place := range g.Board.Places {
		for _, number := range place.Numbers {
			if number == sum {
				return slot
			}
		}
	}
	return -1
}

// TestAbilityNueRyuujiBow 验证鵺「源三位赖政之弓」：造成 1 点伤害；未公开也可使用。
func TestAbilityNueRyuujiBow(t *testing.T) {
	e, g := newAbilityGame(t, 304, 3)
	next := otherIDs(g, g.Turn.Player)[0]
	forceRole(t, g, next, model.RoleNue, false) // 未公开：靠「正体不明之种」使用能力
	advanceTurnTo(t, e, g, next)

	if g.Pending == nil || g.Pending.Context.Ability != content.AbilityNueRyuujiBow {
		t.Fatalf("pending = %+v, want the ryuuji bow prompt（鵺未公开也能用）", g.Pending)
	}
	respondOK(t, e, g, 0) // 使用能力
	target := otherIDs(g, next)[0]
	respondAbilityTarget(t, e, g, target)
	events := chooseAbilityOption(t, e, g, "damage")

	if got := playerIn(g, target).Damage; got != 1 {
		t.Errorf("target damage = %d, want 1", got)
	}
	requiredEvents(t, events, model.EventDamage)
}

// TestAbilityNueRyuujiBow_Heal 验证「赖政之弓」的回复分支（回合开始询问 → 选目标 → 效果选择）。
func TestAbilityNueRyuujiBow_Heal(t *testing.T) {
	e, g := newAbilityGame(t, 305, 3)
	next := otherIDs(g, g.Turn.Player)[0]
	forceRole(t, g, next, model.RoleNue, true)
	advanceTurnTo(t, e, g, next)

	target := otherIDs(g, next)[0]
	setDamage(t, g, target, 2)

	respondOK(t, e, g, 0) // 使用能力
	respondAbilityTarget(t, e, g, target)
	events := chooseAbilityOption(t, e, g, "heal")

	if got := playerIn(g, target).Damage; got != 1 {
		t.Errorf("target damage = %d, want 1（回复 1 点）", got)
	}
	requiredEvents(t, events, model.EventHeal)
}

// chooseAbilityOption 在能力自己的选项询问（choose_mode）里选择给定取值，并返回该次响应的事件。
func chooseAbilityOption(t *testing.T, e *engine.Engine, g *model.Game, value string) []model.Event {
	t.Helper()
	if g.Pending == nil || g.Pending.Kind != model.PromptChooseMode {
		t.Fatalf("pending = %+v, want choose_mode", g.Pending)
	}
	for i, option := range g.Pending.Options {
		if option.Value.Str == value {
			return respondOK(t, e, g, i)
		}
	}
	t.Fatalf("option %q not offered: %+v", value, g.Pending.Options)
	return nil
}

// TestEquipmentComboQ1 验证 Q1 组合：火鸟（强制攻击 + d4 伤害）+ 死神之镰（+1）+ 歌仙与动物（射程内全体），
// 以及 Q4：多人同时死亡时，击杀者对每具尸体各挑 1 件装备。
func TestEquipmentComboQ1(t *testing.T) {
	e, g := newAbilityGame(t, 306, 4)
	attacker := turnPlayerID(g)
	forceRole(t, g, attacker, model.RoleSanae, true) // 无回合开始 / 无掷后钩子，避免额外询问
	playerIn(g, attacker).Equipment = []string{
		"moriya_phoenix", "moriya_reaper_scythe", "moriya_poet_and_animal",
	}

	others := otherIDs(g, attacker)
	victimA, victimB, bystander := others[0], others[1], others[2]
	// 两位死者都选「不会因死亡触发任何条件」的野次马角色（辉夜 / 神奈子）：
	// 野次马死亡 2 人 < 3，不会满足 BOSS 的阵营条件。
	forceRole(t, g, victimA, model.RoleKaguya, false)
	forceRole(t, g, victimB, model.RoleKanako, false)
	forceRole(t, g, bystander, model.RoleRemilia, true)
	for _, id := range []string{victimA, victimB} {
		setDamage(t, g, id, 9) // 任意伤害即致死（辉夜 HP 10 / 神奈子 HP 12 → 神奈子用 11）
		playerIn(g, id).Equipment = []string{"moriya_pocket_watch"}
	}
	setDamage(t, g, victimB, 11)

	enterAttackStep(t, e, g)
	for _, p := range g.Players {
		setSlot(t, g, p.ID, 0) // 同一场所：射程内
	}

	doOK(t, e, g, engine.Action{
		Type: engine.ActionAttack, From: attacker,
		Targets: []string{victimA, victimB, bystander},
	})

	// 两名死者各给击杀者一次战利品选择（Q4）。
	for i := 0; i < 2; i++ {
		if g.Pending == nil || g.Pending.Kind != model.PromptChooseEquipment {
			t.Fatalf("round %d: pending = %+v, want choose_equipment", i, g.Pending)
		}
		respondOK(t, e, g, 0)
	}

	if got := len(playerIn(g, attacker).Equipment); got != 5 {
		t.Errorf("attacker equipment = %d, want 5（3 件自备 + 2 件战利品）", got)
	}
	for _, id := range []string{victimA, victimB} {
		if len(playerIn(g, id).Equipment) != 0 {
			t.Errorf("victim %q still holds equipment", id)
		}
	}
	if got := playerIn(g, bystander).Damage; got < 2 {
		t.Errorf("bystander damage = %d, want >= 2（歌仙与动物要求命中射程内全体）", got)
	}
	if !playerIn(g, bystander).Alive {
		t.Error("bystander must survive the combo")
	}
}

// clearTurnStartPrompts 依次放弃回合开始的能力询问，直到轮到该能力的询问或队列清空。
func clearTurnStartPrompts(t *testing.T, e *engine.Engine, g *model.Game, ability string) {
	t.Helper()
	for guard := 0; g.Pending != nil && g.Pending.Context.Ability != ability; guard++ {
		if guard > 4 {
			t.Fatalf("turn start prompts do not settle: %+v", g.Pending)
		}
		respondOK(t, e, g, len(g.Pending.Options)-1)
	}
}

// diceSumOf 返回事件列表中第一条带骰目合计的事件值。
func diceSumOf(events []model.Event) int {
	for _, event := range events {
		if event.Data.Sum > 0 {
			return event.Data.Sum
		}
	}
	return 0
}
