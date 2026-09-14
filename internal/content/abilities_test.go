package content_test

import (
	"testing"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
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
		GameID:       "g-1",
		Players:      specs,
		Ruleset:      model.Ruleset{Mode: model.ModeNormal, Abilities: true},
		Seed:         seed,
		SeedProvided: true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := e.Do(g, engine.Action{Type: engine.ActionStart}); err != nil {
		t.Fatalf("start: %v", err)
	}
	return e, g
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
