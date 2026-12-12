package content_test

import (
	"errors"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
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

func ownTurnRole(t *testing.T, e *engine.Engine, g *model.Game, roleID string, revealed bool) string {
	t.Helper()
	clearTurnStartPrompts(t, e, g, "")
	owner := turnPlayerID(g)
	forceRole(t, g, owner, roleID, revealed)
	return owner
}

// TestAbilityYuyukoBloom 验证幽幽子按已经死亡的人数追加回合，每个自己的回合可发动一次。
func TestAbilityYuyukoBloom(t *testing.T) {
	e, g := newAbilityGame(t, 301, 4)
	yuyuko := ownTurnRole(t, e, g, model.RoleYuyuko, true)
	dead := otherIDs(g, yuyuko)[0]
	playerIn(g, dead).Alive = false

	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionAbility, From: yuyuko, Ability: content.AbilityYuyukoBloom,
	})

	if got := g.Turn.ExtraTurns; got != 1 {
		t.Errorf("extra turns = %d, want 1", got)
	}
	requiredEvents(t, events, model.EventExtraTurn)
	if playerIn(g, yuyuko).Uses(content.AbilityYuyukoBloom) != 1 {
		t.Error("bloom use was not recorded")
	}
}

// TestAbilityUtsuhoMegaFlare 验证空在自己的回合指定场所，对其上全体造成 1 点伤害。
func TestAbilityUtsuhoMegaFlare(t *testing.T) {
	e, g := newAbilityGame(t, 302, 3)
	utsuho := ownTurnRole(t, e, g, model.RoleUtsuho, true)
	other := otherIDs(g, utsuho)[0]
	setSlot(t, g, utsuho, 1)
	setSlot(t, g, other, 1)

	doOK(t, e, g, engine.Action{
		Type: engine.ActionAbility, From: utsuho, Ability: content.AbilityUtsuhoMegaFlare,
	})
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

func TestAbilityUtsuhoNuclearRampage_RejectsForgedRoll(t *testing.T) {
	e, g := newAbilityGame(t, 303, 3)
	owner := ownTurnRole(t, e, g, model.RoleUtsuho, true)
	const ability = content.AbilityUtsuhoNuclearRampage
	seq, state, count := g.Seq, g.RNG, len(g.Events)
	for _, params := range []map[string]string{
		{"d4": "2"}, {"d6": "2"}, {"option": "prevent"},
		{"d4": "2", "d6": "2", "option": "apply"},
	} {
		_, err := e.Do(g, engine.Action{Type: engine.ActionAbility, From: owner, Ability: ability, Params: params})
		if !errors.Is(err, engine.ErrIllegalAction) || g.Seq != seq || g.RNG != state || len(g.Events) != count ||
			g.Pending != nil || playerIn(g, owner).Uses(ability) != 0 {
			t.Fatalf("forged params %v: expected rejection without effects, got %v", params, err)
		}
	}
}

func TestAbilityUtsuhoNuclearRampage(t *testing.T) {
	const ability = content.AbilityUtsuhoNuclearRampage
	for _, tc := range []struct {
		name, choice   string
		seed           int64
		d4, d6, damage int
	}{
		{"apply", "apply", 1, 2, 2, 3},
		{"prevent", "prevent", 1, 2, 2, 0},
		{"seven", "apply", 6, 1, 6, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, g := newAbilityGame(t, 303, 3)
			owner := ownTurnRole(t, e, g, model.RoleUtsuho, true)
			others := otherIDs(g, owner)
			slot := placeForSum(g, 4)
			setSlot(t, g, owner, slot)
			setSlot(t, g, others[0], slot)
			setSlot(t, g, others[1], areaPartner(t, slot))
			g.RNG = rng.New(tc.seed).State()

			rolled := doOK(t, e, g, engine.Action{Type: engine.ActionAbility, From: owner, Ability: ability})
			if len(rolled) != 1 || rolled[0].Type != model.EventDiceRolled || rolled[0].Visibility != model.VisibilityPublic ||
				rolled[0].Data.Player != owner || rolled[0].Data.Cause != model.CauseAbility || rolled[0].Data.Ability != ability ||
				rolled[0].Data.D4 != tc.d4 || rolled[0].Data.D6 != tc.d6 || rolled[0].Data.Sum != tc.d4+tc.d6 {
				t.Fatalf("want one public roll before choice, got %+v", rolled)
			}
			p := g.Pending
			if p == nil || p.Kind != model.PromptChooseMode || p.Player != owner || p.Context.Ability != ability ||
				p.Context.Reason != "post_roll" || p.Context.D4 != tc.d4 || p.Context.D6 != tc.d6 || len(p.Context.Params) != 0 {
				t.Fatalf("pending = %+v, want post-roll choice with original dice", p)
			}
			if playerIn(g, owner).Uses(ability) != 1 || g.RNG.Calls != 2 {
				t.Fatal("expected one use and one roll at activation")
			}
			afterRoll := g.RNG
			events := chooseAbilityOption(t, e, g, tc.choice)
			if g.RNG != afterRoll || g.Pending != nil || playerIn(g, owner).Uses(ability) != 1 {
				t.Fatal("choice must finish the original use without rerolling")
			}
			for _, event := range events {
				if event.Type == model.EventDiceRolled {
					t.Fatal("choice published a second roll")
				}
				if event.Type == model.EventDamage && (event.Data.D4 != tc.d4 || event.Data.D6 != tc.d6) {
					t.Fatalf("damage did not preserve the roll: %+v", event.Data)
				}
			}
			for _, id := range []string{owner, others[0]} {
				if got := playerIn(g, id).Damage; got != tc.damage {
					t.Errorf("occupant %q damage = %d, want %d", id, got, tc.damage)
				}
			}
			if got := playerIn(g, others[1]).Damage; got != 0 {
				t.Errorf("bystander damage = %d, want 0", got)
			}
		})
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

// TestAbilityNueRyuujiBow 验证鵺公开后可以逐步选择目标和伤害分支。
func TestAbilityNueRyuujiBow(t *testing.T) {
	e, g := newAbilityGame(t, 304, 3)
	nue := ownTurnRole(t, e, g, model.RoleNue, false)
	target := otherIDs(g, nue)[0]

	doOK(t, e, g, engine.Action{Type: engine.ActionReveal, From: nue})
	doOK(t, e, g, engine.Action{
		Type: engine.ActionAbility, From: nue, Ability: content.AbilityNueRyuujiBow,
	})
	respondAbilityTarget(t, e, g, target)
	events := chooseAbilityOption(t, e, g, "damage")

	if got := playerIn(g, target).Damage; got != 1 {
		t.Errorf("target damage = %d, want 1", got)
	}
	requiredEvents(t, events, model.EventDamage)
}

// TestAbilityNueRyuujiBow_Heal 验证赖政之弓仅在整局首次发动时提供回复分支。
func TestAbilityNueRyuujiBow_Heal(t *testing.T) {
	e, g := newAbilityGame(t, 305, 3)
	nue := ownTurnRole(t, e, g, model.RoleNue, true)
	target := otherIDs(g, nue)[0]
	setDamage(t, g, target, 2)

	doOK(t, e, g, engine.Action{
		Type: engine.ActionAbility, From: nue, Ability: content.AbilityNueRyuujiBow,
		Params: map[string]string{"target": target},
	})
	events := chooseAbilityOption(t, e, g, "heal")

	if got := playerIn(g, target).Damage; got != 1 {
		t.Errorf("target damage = %d, want 1", got)
	}
	requiredEvents(t, events, model.EventHeal)
	if playerIn(g, nue).Progress(content.AbilityNueRyuujiBow) != 1 {
		t.Error("first-use progress was not recorded")
	}
}

func TestAbilityNueUnknownSeed_KleinOnly(t *testing.T) {
	for _, tt := range []struct {
		name              string
		enabled, revealed bool
		wantDamage        int
	}{
		{name: "hidden", enabled: true},
		{name: "revealed", enabled: true, revealed: true},
		{name: "disabled", revealed: true, wantDamage: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, g := newAbilityGame(t, 304, 3)
			giver := ownTurnRole(t, e, g, model.RoleMarisa, false)
			nue := forceRole(t, g, otherIDs(g, giver)[0], model.RoleNue, tt.revealed)
			g.Ruleset.Abilities = tt.enabled
			// c2 对当前 HP 为 11 的 BOSS 造成 1 点伤害，不能靠未命中条件通过测试。
			playerIn(g, giver).Hand = []string{"kleinji_c2"}
			doOK(t, e, g, engine.Action{Type: engine.ActionPlayCard, From: giver, Card: "kleinji_c2"})
			respondAbilityTarget(t, e, g, nue.ID)
			if g.Pending == nil || g.Pending.Kind != model.PromptKleinResolve {
				t.Fatalf("expected Klein declaration, got %+v", g.Pending)
			}
			reply := engine.Action{Type: engine.ActionRespond, From: nue.ID, PromptID: g.Pending.ID, Value: model.OptionValue{Str: "nothing"}}
			if !tt.enabled {
				if _, err := e.Do(g, reply); !errors.Is(err, engine.ErrInvalidOption) {
					t.Fatalf("disabled ability accepted opt-out: %v", err)
				}
				reply.Value.Str = "obey"
			}
			doOK(t, e, g, reply)
			if nue.Damage != tt.wantDamage || nue.Revealed != tt.revealed {
				t.Fatalf("damage=%d revealed=%v, want %d/%v", nue.Damage, nue.Revealed, tt.wantDamage, tt.revealed)
			}
		})
	}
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

// TestEquipmentComboQ1 验证火鸟、死神之镰与 Master Spark 的全体模式，以及多人死亡逐具结算战利品。
func TestEquipmentComboQ1(t *testing.T) {
	e, g := newAbilityGame(t, 306, 4)
	attacker := ownTurnRole(t, e, g, model.RoleReimu, false)
	playerIn(g, attacker).Equipment = []string{
		model.CardPhoenix, "moriya_reaper_scythe", model.CardMasterSpark,
	}

	others := otherIDs(g, attacker)
	victimA, victimB, bystander := others[0], others[1], others[2]
	forceRole(t, g, victimA, model.RoleKaguya, false)
	forceRole(t, g, victimB, model.RoleKanako, false)
	forceRole(t, g, bystander, model.RoleRemilia, true)
	for _, id := range []string{victimA, victimB} {
		setDamage(t, g, id, 9)
		playerIn(g, id).Equipment = []string{"moriya_pocket_watch"}
	}
	setDamage(t, g, victimB, 11)

	enterAttackStep(t, e, g)
	for _, p := range g.Players {
		setSlot(t, g, p.ID, 0)
	}

	doOK(t, e, g, engine.Action{
		Type: engine.ActionAttack, From: attacker, AttackAll: true,
		Targets: []string{victimA, victimB, bystander},
	})

	for i := 0; i < 2; i++ {
		if g.Pending == nil || g.Pending.Kind != model.PromptChooseEquipment {
			t.Fatalf("round %d: pending = %+v, want choose_equipment", i, g.Pending)
		}
		respondOK(t, e, g, 0)
	}

	if got := len(playerIn(g, attacker).Equipment); got != 5 {
		t.Errorf("attacker equipment = %d, want 5", got)
	}
	for _, id := range []string{victimA, victimB} {
		if len(playerIn(g, id).Equipment) != 0 {
			t.Errorf("victim %q still holds equipment", id)
		}
	}
	if got := playerIn(g, bystander).Damage; got < 2 {
		t.Errorf("bystander damage = %d, want >= 2", got)
	}
	if !playerIn(g, bystander).Alive {
		t.Error("bystander must survive the combo")
	}
	if playerIn(g, attacker).Damage == 0 {
		t.Error("Master Spark all-target mode must damage its user")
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
