package content_test

import (
	"testing"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
)

// newAbilityGame 建立一局 3 人普通对局并开始，返回引擎与对局。
//
// 注意事项：本文件是 Phase 7 的能力剧本测试（T-3：固定种子 + 断言 Prompt 序列与最终状态）。
func newAbilityGame(t *testing.T, seed int64, players int) (*engine.Engine, *model.Game) {
	t.Helper()
	set := content.Default()
	e := engine.New(engine.Options{Content: set, Logger: zap.NewNop()})

	specs := make([]engine.PlayerSpec, 0, players)
	for i := 0; i < players; i++ {
		specs = append(specs, engine.PlayerSpec{
			ID:   playerID(i),
			Name: playerID(i),
			Seat: i,
		})
	}
	g, err := e.Create(engine.CreateSpec{
		GameID:  "g-1",
		Players: specs,
		Ruleset: model.Ruleset{Mode: model.ModeNormal, Abilities: true},
		RNG:     rng.New(seed).State(),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := e.Do(g, engine.Action{Type: engine.ActionStart}); err != nil {
		t.Fatalf("start: %v", err)
	}
	// 开局落位帧：掷出 7 的玩家需要自己选起始场所，测试里一律选第一个选项。
	for guard := 0; guard < 32 && g.Pending != nil && g.Pending.Kind == model.PromptChoosePlace; guard++ {
		if _, err := e.Do(g, engine.Action{
			Type: engine.ActionRespond, From: g.Pending.Player,
			PromptID: g.Pending.ID, Value: g.Pending.Options[0].Value,
		}); err != nil {
			t.Fatalf("settle placement: %v", err)
		}
	}
	return e, g
}

// TestAbilityUsableNow 表驱动验证 usable 求值：规则开关、公开要求、
// 次数窗口与时机窗口（docs/engine.md 的语义与引擎询问队列同源）。
func TestAbilityUsableNow(t *testing.T) {
	set := content.Default()
	build := func(rs model.Ruleset, revealed bool, step model.Step, turnOf string, uses int, role string, ability string) bool {
		g := &model.Game{
			Phase:   model.PhaseRunning,
			Ruleset: rs,
			Players: []*model.Player{
				{ID: "p-1", Name: "A", Seat: 0, Alive: true, Role: role, Revealed: revealed},
				{ID: "p-2", Name: "B", Seat: 1, Alive: true},
			},
			Turn: model.TurnState{Player: turnOf, Step: step},
		}
		if uses > 0 {
			g.Players[0].AddUse(ability)
		}
		return content.AbilityUsableNow(g, set, "p-1", ability)
	}

	turnStart := model.Ruleset{Mode: model.ModeNormal, Abilities: true}
	tests := []struct {
		name    string
		rs      model.Ruleset
		reveal  bool
		step    model.Step
		turn    string
		uses    int
		role    string
		ability string
		want    bool
	}{
		{name: "marisa_ok_at_turn_start", rs: turnStart, reveal: true, step: model.StepTurnStart, turn: "p-1", role: model.RoleMarisa, ability: content.AbilityMarisaMasterSpark, want: true},
		{name: "marisa_not_after_turn_start", rs: turnStart, reveal: true, step: model.StepMove, turn: "p-1", role: model.RoleMarisa, ability: content.AbilityMarisaMasterSpark, want: false},
		{name: "not_own_turn", rs: turnStart, reveal: true, step: model.StepTurnStart, turn: "p-2", role: model.RoleMarisa, ability: content.AbilityMarisaMasterSpark, want: false},
		{name: "hidden_role", rs: turnStart, reveal: false, step: model.StepTurnStart, turn: "p-1", role: model.RoleMarisa, ability: content.AbilityMarisaMasterSpark, want: false},
		{name: "abilities_disabled", rs: model.Ruleset{Mode: model.ModeBasic}, reveal: true, step: model.StepTurnStart, turn: "p-1", role: model.RoleMarisa, ability: content.AbilityMarisaMasterSpark, want: false},
		{name: "per_turn_use_consumed", rs: turnStart, reveal: true, step: model.StepTurnStart, turn: "p-1", uses: 1, role: model.RoleMarisa, ability: content.AbilityMarisaMasterSpark, want: false},
		{name: "nue_hidden_during_own_turn", rs: turnStart, reveal: false, step: model.StepMove, turn: "p-1", role: model.RoleNue, ability: content.AbilityNueRyuujiBow, want: false},
		{name: "nue_revealed_during_own_turn", rs: turnStart, reveal: true, step: model.StepMove, turn: "p-1", role: model.RoleNue, ability: content.AbilityNueRyuujiBow, want: true},
		{name: "nue_disabled", rs: model.Ruleset{Mode: model.ModeNormal}, reveal: true, step: model.StepMove, turn: "p-1", role: model.RoleNue, ability: content.AbilityNueRyuujiBow, want: false},
		{name: "nue_not_at_turn_start", rs: turnStart, reveal: true, step: model.StepTurnStart, turn: "p-1", role: model.RoleNue, ability: content.AbilityNueRyuujiBow, want: false},
		{name: "passive_never_usable", rs: turnStart, reveal: true, step: model.StepTurnStart, turn: "p-1", role: model.RoleYukari, ability: content.AbilityYukariShinobi, want: false},
		{name: "hook_ability_never_usable", rs: turnStart, reveal: true, step: model.StepTurnStart, turn: "p-1", role: model.RoleYoumu, ability: content.AbilityYoumuSatelliteSlash, want: false},
		{name: "not_owned", rs: turnStart, reveal: true, step: model.StepTurnStart, turn: "p-1", role: model.RoleMarisa, ability: content.AbilityNueRyuujiBow, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := build(tt.rs, tt.reveal, tt.step, tt.turn, tt.uses, tt.role, tt.ability); got != tt.want {
				t.Errorf("AbilityUsableNow = %v, want %v", got, tt.want)
			}
		})
	}
}

// doOK 执行一次操作并要求成功。
func doOK(t *testing.T, e *engine.Engine, g *model.Game, action engine.Action) []model.Event {
	t.Helper()
	events, err := e.Do(g, action)
	if err != nil {
		t.Fatalf("Do(%s): %v", action.Type, err)
	}
	return events
}

// forceRole 直接改写角色；reveal 为 true 时同时标记已公开（能力需要公开身份）。
func forceRole(t *testing.T, g *model.Game, id, roleID string, reveal bool) *model.Player {
	t.Helper()
	p := playerIn(g, id)
	if p == nil {
		t.Fatalf("player %q not found", id)
	}
	p.Role = roleID
	p.Revealed = reveal
	return p
}

// playerIn 返回对局内的玩家。
func playerIn(g *model.Game, id string) *model.Player {
	for _, p := range g.Players {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// otherIDs 返回除 id 之外的玩家 id。
func otherIDs(g *model.Game, id string) []string {
	ids := make([]string, 0, len(g.Players))
	for _, p := range g.Players {
		if p.ID != id {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// playerID 返回第 i 名玩家的 id。
func playerID(i int) string {
	return string(rune('1' + i))
}

// turnPlayerID 返回当前回合玩家 id。
func turnPlayerID(g *model.Game) string {
	return g.Turn.Player
}

// setSlot 把玩家放到指定场所格（测试专用）。
// areaPartner 返回与 slot 同区域（互为射程内）的另一个槽位；夹具不要写死槽位号，
// 免得场所卡配对一变就牵连一堆用例。
func areaPartner(t *testing.T, slot int) int {
	t.Helper()
	for _, pair := range content.Ranges() {
		if pair[0] == slot {
			return pair[1]
		}
		if pair[1] == slot {
			return pair[0]
		}
	}
	t.Fatalf("槽位 %d 不在任何区域里（ranges=%v）", slot, content.Ranges())
	return -1
}

// outsideArea 返回一个与 slot 不同区域的槽位（用于「射程内没有其他玩家」的夹具）。
func outsideArea(t *testing.T, slot int) int {
	t.Helper()
	partner := areaPartner(t, slot)
	for candidate := 0; candidate < len(content.Places()); candidate++ {
		if candidate != slot && candidate != partner {
			return candidate
		}
	}
	t.Fatalf("找不到与槽位 %d 不同区域的槽位", slot)
	return -1
}

func setSlot(t *testing.T, g *model.Game, id string, slot int) {
	t.Helper()
	playerIn(g, id).Slot = slot
}

// setDamage 直接设置伤害计数（测试专用）。
func setDamage(t *testing.T, g *model.Game, id string, damage int) {
	t.Helper()
	playerIn(g, id).Damage = damage
}

// respondOK 回应当前的待处理选择（取第 index 个选项）。
func respondOK(t *testing.T, e *engine.Engine, g *model.Game, index int) []model.Event {
	t.Helper()
	if g.Pending == nil {
		t.Fatal("no pending prompt to respond to")
	}
	if index >= len(g.Pending.Options) {
		t.Fatalf("option index %d out of range (%d options)", index, len(g.Pending.Options))
	}
	pending := g.Pending
	return doOK(t, e, g, engine.Action{
		Type:     engine.ActionRespond,
		From:     pending.Player,
		PromptID: pending.ID,
		Value:    pending.Options[index].Value,
	})
}

// requiredEvents 断言事件列表里出现给定类型。
func requiredEvents(t *testing.T, events []model.Event, types ...model.EventType) {
	t.Helper()
	for _, want := range types {
		found := false
		for _, event := range events {
			if event.Type == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing %q in events %v", want, eventTypes(events))
		}
	}
}

// eventTypes 把事件列表压成类型切片。
func eventTypes(events []model.Event) []model.EventType {
	types := make([]model.EventType, 0, len(events))
	for _, event := range events {
		types = append(types, event.Type)
	}
	return types
}

// damageOf 返回事件列表中第一条伤害事件的数值。
func damageOf(events []model.Event) int {
	for _, event := range events {
		if event.Type == model.EventDamage && event.Data.Amount != nil {
			return *event.Data.Amount
		}
	}
	return 0
}
