package engine_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// 本文件验收真实命莲寺卡的条件判定与指示效果（卡面数据见 internal/content/cards.go，
// handler 见 internal/content/kleinhandlers.go）。
//
// 条件由引擎按真实角色结算，但公开事件不暴露条件真假；只有封兽鵺可用「正体不明之种」
// 令本应生效的指示无效。

// drawKleinji 把命莲寺卡组钉成一张已知卡：先抽进当前玩家手牌，再选择 target 交付。
//
// 注意事项：卡组里额外留一张备用卡（drawCard 从头取牌），这样「回合开始再抽一张命莲寺卡」
// 这类效果也有牌可抽。装备卡会先询问是否留下，因此不提前选择交付目标。
func drawKleinji(t *testing.T, e *engine.Engine, g *model.Game, cardID, target string) []model.Event {
	t.Helper()
	for i := range g.Decks {
		if g.Decks[i].ID == model.DeckKleinji {
			g.Decks[i].Cards = []string{cardID, "kleinji_a1"}
		}
	}
	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionArea, From: g.Turn.Player, Place: model.PlaceKleinji,
	})
	if !hasCardIDForTest(playerByID(g, g.Turn.Player).Hand, cardID) {
		t.Fatalf("hand = %v, want drawn card %q", playerByID(g, g.Turn.Player).Hand, cardID)
	}
	events = append(events, doOK(t, e, g, engine.Action{
		Type: engine.ActionPlayCard, From: g.Turn.Player, Card: cardID,
	})...)
	if g.Pending != nil && g.Pending.Kind == model.PromptChoosePlayer {
		events = append(events, doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: g.Pending.Player,
			PromptID: g.Pending.ID, Value: model.OptionValue{Str: target},
		})...)
	}
	return events
}

func hasCardIDForTest(cards []string, cardID string) bool {
	for _, id := range cards {
		if id == cardID {
			return true
		}
	}
	return false
}

// respondKlein 对当前命莲寺宣言询问作答，并返回结算产生的事件。
func respondKlein(t *testing.T, e *engine.Engine, g *model.Game, declared string) []model.Event {
	t.Helper()
	if g.Pending == nil || g.Pending.Kind != model.PromptKleinResolve {
		t.Fatalf("pending = %+v, want klein_resolve", g.Pending)
	}
	return doOK(t, e, g, engine.Action{
		Type: engine.ActionRespond, From: g.Pending.Player,
		PromptID: g.Pending.ID, Value: model.OptionValue{Str: declared},
	})
}

// kleinSetup 摆好「当前回合玩家站在命莲寺、准备交卡」的局面，并返回收卡者 id。
//
// 参数：role 是收卡者的角色（决定卡面里的 HP 分段判定）。
func kleinSetup(t *testing.T, e *engine.Engine, seed int64, role string) (*model.Game, string, string) {
	t.Helper()
	g := prepareTurn(t, e, seed, 3, model.PlaceKleinji, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	target := otherPlayer(g)
	playerByID(g, target).Role = role
	return g, g.Turn.Player, target
}

// 同时检查收卡者的私有询问、可提交动作和伪造回复。违规宣言不能推进游戏或写入记忆。
func assertKleinDeclarations(t *testing.T, e *engine.Engine, g *model.Game, want ...string) {
	t.Helper()
	p := g.Pending
	if p == nil || p.Kind != model.PromptKleinResolve || p.AllowPass {
		t.Fatalf("expected mandatory declaration, got %+v", p)
	}
	var offered, legal []string
	for _, option := range p.Options {
		offered = append(offered, option.Value.Str)
	}
	for _, a := range e.LegalActions(g, p.Player) {
		if a.Type == engine.ActionRespond {
			legal = append(legal, a.Value.Str)
		}
	}
	if !slices.Equal(offered, want) || !slices.Equal(legal, want) {
		t.Fatalf("options=%v legal=%v want=%v", offered, legal, want)
	}
	for _, declaration := range []string{"obey", "nothing"} {
		if slices.Contains(want, declaration) {
			continue
		}
		before := g.Seq
		events, err := e.Do(g, engine.Action{Type: engine.ActionRespond, From: p.Player, PromptID: p.ID, Value: model.OptionValue{Str: declaration}})
		if !errors.Is(err, engine.ErrInvalidOption) || len(events) != 0 || g.Seq != before || g.Pending != p {
			t.Fatalf("forged %q: err=%v events=%v pending=%+v", declaration, err, events, g.Pending)
		}
	}
}

// TestKleinji_InstructionCards 逐张验收「判定后受到伤害 / 回复」的命莲寺卡。
func TestKleinji_InstructionCards(t *testing.T) {
	tests := []struct {
		name     string
		card     string
		role     string
		damage   int
		declared string
		want     int
		note     string
	}{
		{
			name: "a2 阵营不匹配时只能宣言无事", card: "kleinji_a2", role: model.RoleRemilia,
			declared: "nothing", want: 0,
		},
		{
			name: "咲夜命中 a1 必须遵从", card: "kleinji_a1", role: model.RoleSakuya,
			declared: "obey", want: 1,
		},
		{
			name: "鵺可以无视本应生效的指示", card: "kleinji_a1", role: model.RoleNue,
			declared: "nothing", want: 0,
		},
		{
			name: "b1 当前 HP 降至 12 时无事", card: "kleinji_b1", role: model.RoleYuyuko,
			damage: 2, declared: "nothing", want: 2,
		},
		{
			name: "b1 当前 HP 为 13 时必须受伤", card: "kleinji_b1", role: model.RoleYuyuko,
			damage: 1, declared: "obey", want: 2,
		},
		{
			name: "b2 满血时仍须遵从回复指示", card: "kleinji_b2", role: model.RoleCirno,
			declared: "obey", want: 0,
		},
		{
			name: "b2 不符回复条件时仍须遵从受伤分支", card: "kleinji_b2", role: model.RoleMarisa,
			declared: "obey", want: 1,
		},
		{
			name: "b1 当前 HP 超过 12 时受 1 点", card: "kleinji_b1", role: model.RoleYuyuko,
			declared: "obey", want: 1,
		},
		{
			name: "c1 自机当前 HP 为 11 时受 1 点", card: "kleinji_c1", role: model.RoleReimu,
			declared: "obey", want: 1,
		},
		{
			name: "c1 当前 HP 超过 11 时受 2 点", card: "kleinji_c1", role: model.RoleYoumu,
			declared: "obey", want: 2,
		},
		{
			name: "d1 已有伤害时回复 2 点", card: "kleinji_d1", role: model.RoleCirno,
			damage: 3, declared: "obey", want: 1,
			note: "cirno HP 9、已有 3 点伤害（当前 HP 6 ≤ 10）→ 回复 2 点 → 伤害剩 1",
		},
		{
			name: "d1 伤害为 0 时不回复而是受 1 点", card: "kleinji_d1", role: model.RoleCirno,
			damage: 0, declared: "obey", want: 1,
			note: "卡面例外：当前伤害值为 0 时改为受到固定伤害（ZeroDamageDamage）",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEngine()
			g, giver, target := kleinSetup(t, e, 101, tt.role)
			playerByID(g, target).Damage = tt.damage
			if tt.note != "" {
				t.Log(tt.note)
			}

			events := drawKleinji(t, e, g, tt.card, target)
			if g.Pending == nil || g.Pending.Player != target {
				t.Fatalf("pending = %+v, want the receiver %q to decide", g.Pending, target)
			}
			if tt.role == model.RoleNue {
				assertKleinDeclarations(t, e, g, "obey", "nothing")
			} else {
				assertKleinDeclarations(t, e, g, tt.declared)
			}
			events = append(events, respondKlein(t, e, g, tt.declared)...)

			if got := playerByID(g, target).Damage; got != tt.want {
				t.Errorf("damage = %d, want %d (events=%v)", got, tt.want, eventTypes(events))
			}
			resolved, ok := findEvent(events, model.EventKleinResolved)
			if !ok {
				t.Fatalf("missing klein_resolved in %v", eventTypes(events))
			}
			want := model.KleinJudgment{Seq: resolved.Seq, Giver: giver, Receiver: target, Declaration: tt.declared}
			for _, id := range []string{giver, target} {
				memory := playerByID(g, id).KleinMemory
				if len(memory) != 1 || memory[0].Judgment == nil || *memory[0].Judgment != want {
					t.Errorf("%s memory = %+v, want declaration %+v", id, memory, want)
				}
			}
		})
	}
}

func TestKleinji_JudgmentHistory(t *testing.T) {
	e := newEngine()
	g, giver, target := kleinSetup(t, e, 108, model.RoleNue)
	cardID := "kleinji_a1"
	old := model.KleinJudgment{Seq: 2, Giver: target, Receiver: giver, Declaration: "obey"}
	for _, id := range []string{giver, target} {
		playerByID(g, id).KleinMemory = []model.KleinRecord{
			{Seq: 1, Direction: model.KleinDirectionDrawn, CardID: cardID, Text: "earlier draw", Judgment: &old},
			{Seq: 1, Direction: model.KleinDirectionReceived, CardID: cardID, Text: "earlier receipt", Judgment: &old},
			{Seq: 3, Direction: model.KleinDirectionDrawn, CardID: cardID, Text: "seen without declaration"},
		}
	}
	before, err := g.Clone()
	if err != nil {
		t.Fatal(err)
	}
	drawKleinji(t, e, g, cardID, target)
	for _, id := range []string{giver, target} {
		memory := playerByID(g, id).KleinMemory
		if len(memory) != 4 || memory[3].Judgment != nil {
			t.Fatalf("%s pending memory = %+v, want a new seen-only entry", id, memory)
		}
	}

	// Resume from serialized state while the recipient's declaration is still pending.
	resumed, err := g.Clone()
	if err != nil {
		t.Fatal(err)
	}
	events := respondKlein(t, e, resumed, "nothing")
	resolved, ok := findEvent(events, model.EventKleinResolved)
	if !ok {
		t.Fatal("missing klein_resolved")
	}
	want := model.KleinJudgment{Seq: resolved.Seq, Giver: giver, Receiver: target, Declaration: "nothing"}
	snapshot, err := resumed.Clone()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{giver, target} {
		memory := playerByID(snapshot, id).KleinMemory
		if len(memory) != 4 {
			t.Fatalf("%s history has %d entries, want 4", id, len(memory))
		}
		if !reflect.DeepEqual(memory[:3], playerByID(before, id).KleinMemory) {
			t.Errorf("%s older same-card history was modified: %+v", id, memory[:3])
		}
		if memory[3].Judgment == nil || *memory[3].Judgment != want {
			t.Fatalf("%s restored judgment = %+v, want %+v", id, memory[3].Judgment, want)
		}
		if playerByID(g, id).KleinMemory[3].Judgment != nil {
			t.Errorf("%s pre-resolution snapshot was mutated", id)
		}
		playerByID(resumed, id).KleinMemory[3].Judgment.Declaration = "obey"
		if memory[3].Judgment.Declaration != "nothing" {
			t.Errorf("%s cloned judgment aliases mutable state", id)
		}
	}
}

// TestKleinji_EquipmentTransfer 验收 E 系列：按判定结果在两个方向转移装备。
func TestKleinji_EquipmentTransfer(t *testing.T) {
	t.Run("判定成立：交给递卡者一件装备", func(t *testing.T) {
		e := newEngine()
		g, giver, target := kleinSetup(t, e, 102, model.RoleSakuya) // 自机阵营，e1 判定成立
		playerByID(g, target).Equipment = []string{"moriya_reaper_scythe"}

		drawKleinji(t, e, g, "kleinji_e1", target)
		assertKleinDeclarations(t, e, g, "obey")
		events := respondKlein(t, e, g, "obey")

		if got := playerByID(g, target).Equipment; len(got) != 0 {
			t.Errorf("收卡者装备 = %v, want 空（已交出）", got)
		}
		// 事件流必须与状态一一对应：一次转移 = 一条失去 + 一条获得（曾多发一条同名获得事件，
		// 按增量重建状态的客户端会把同一件装备挂两次）。
		assertEventCount(t, events, model.EventEquipmentLost, 1)
		assertEventCount(t, events, model.EventEquipmentGained, 1)
		if gained := lastEventOf(events, model.EventEquipmentGained); gained != nil && gained.Data.By != target {
			t.Errorf("equipment_gained 的 by = %q, want %q（来源是收卡者）", gained.Data.By, target)
		}
		if got := playerByID(g, giver).Equipment; len(got) != 1 || got[0] != "moriya_reaper_scythe" {
			t.Errorf("递卡者装备 = %v, want [moriya_reaper_scythe]", got)
		}
	})

	t.Run("判定不成立：从递卡者处取走一件装备", func(t *testing.T) {
		e := newEngine()
		g, giver, target := kleinSetup(t, e, 103, model.RoleRemilia) // BOSS，e1 判定不成立
		playerByID(g, giver).Equipment = []string{"moriya_chainsaw"}

		drawKleinji(t, e, g, "kleinji_e1", target)
		assertKleinDeclarations(t, e, g, "obey")
		respondKlein(t, e, g, "obey")

		if got := playerByID(g, giver).Equipment; len(got) != 0 {
			t.Errorf("递卡者装备 = %v, want 空（被拿走）", got)
		}
		if got := playerByID(g, target).Equipment; len(got) != 1 || got[0] != "moriya_chainsaw" {
			t.Errorf("收卡者装备 = %v, want [moriya_chainsaw]", got)
		}
	})

	t.Run("反向取装备：遵从后仍由收卡者选择", func(t *testing.T) {
		e := newEngine()
		g, giver, target := kleinSetup(t, e, 103, model.RoleRemilia)
		playerByID(g, giver).Equipment = []string{model.CardMasterSpark, model.CardGungnir}
		drawKleinji(t, e, g, "kleinji_e1", target)
		assertKleinDeclarations(t, e, g, "obey")
		respondKlein(t, e, g, "obey")
		if g.Pending == nil || g.Pending.Kind != model.PromptChooseEquipment || g.Pending.Player != target {
			t.Fatalf("expected receiver to select equipment: %+v", g.Pending)
		}
		doOK(t, e, g, engine.Action{Type: engine.ActionRespond, From: target, PromptID: g.Pending.ID, Value: model.OptionValue{Str: model.CardGungnir}})
		if !slices.Equal(playerByID(g, target).Equipment, []string{model.CardGungnir}) ||
			!slices.Equal(playerByID(g, giver).Equipment, []string{model.CardMasterSpark}) {
			t.Fatalf("wrong transfer: giver=%v receiver=%v", playerByID(g, giver).Equipment, playerByID(g, target).Equipment)
		}
	})

	t.Run("判定不成立且递卡者没有装备：无事发生", func(t *testing.T) {
		e := newEngine()
		g, _, target := kleinSetup(t, e, 103, model.RoleRemilia)
		drawKleinji(t, e, g, "kleinji_e1", target)
		assertKleinDeclarations(t, e, g, "nothing")
		events := respondKlein(t, e, g, "nothing")
		assertEventCount(t, events, model.EventEquipmentGained, 0)
		assertEventCount(t, events, model.EventDamage, 0)
	})

	t.Run("判定成立但自己没有装备：受固定伤害", func(t *testing.T) {
		e := newEngine()
		g, _, target := kleinSetup(t, e, 104, model.RoleSakuya)

		drawKleinji(t, e, g, "kleinji_e1", target)
		assertKleinDeclarations(t, e, g, "obey")
		respondKlein(t, e, g, "obey")

		if got := playerByID(g, target).Damage; got != 1 {
			t.Errorf("damage = %d, want 1（GiveEquipment 的伤害分支）", got)
		}
	})
}

// TestKleinji_RevealToGiver 验收南无三：只把角色卡交给递卡者，不公开。
func TestKleinji_RevealToGiver(t *testing.T) {
	e := newEngine()
	g, giver, target := kleinSetup(t, e, 105, model.RoleRemilia)

	event, ok := findEvent(drawKleinji(t, e, g, "kleinji_namusam", target), model.EventKleinDrawn)
	if !ok {
		t.Fatalf("missing klein_drawn")
	}
	if event.Data.Card == nil || event.Data.Card.ID != "kleinji_namusam" {
		t.Fatalf("drawn card = %+v, want kleinji_namusam", event.Data.Card)
	}

	events := respondKlein(t, e, g, "obey")
	revealed, ok := findEvent(events, model.EventRevealed)
	if !ok {
		t.Fatalf("missing revealed in %v", eventTypes(events))
	}
	if revealed.Visibility != model.VisibilityPrivate {
		t.Errorf("revealed visibility = %q, want private（只有递卡者能看到）", revealed.Visibility)
	}
	if len(revealed.To) != 1 || revealed.To[0] != giver {
		t.Errorf("revealed to = %v, want {%s}", revealed.To, giver)
	}
	if revealed.Data.Player != target || revealed.Data.Role != model.RoleRemilia {
		t.Errorf("revealed data = %+v, want player=%s role=%s", revealed.Data, target, model.RoleRemilia)
	}
	if playerByID(g, target).Revealed {
		t.Error("南无三不应把角色卡变成公开状态")
	}
}

// TestKleinji_HourinScripture 验收法力经典：抽到时可以留在装备区，并在自己回合开始抽卡交付。
func TestKleinji_HourinScripture(t *testing.T) {
	e := newEngine()
	g, giver, target := kleinSetup(t, e, 106, model.RoleRemilia)

	drawKleinji(t, e, g, "kleinji_hourin_scripture", target)
	if g.Pending == nil || g.Pending.Kind != model.PromptYesNo || g.Pending.Player != giver {
		t.Fatalf("pending = %+v, want the drawer's keep prompt", g.Pending)
	}

	// 选择「置于装备区」：卡留在自己身上，不进装备区以外的任何地方。
	var keep model.OptionValue
	for _, option := range g.Pending.Options {
		if option.Value.Bool != nil && *option.Value.Bool {
			keep = option.Value
		}
	}
	doOK(t, e, g, engine.Action{
		Type: engine.ActionRespond, From: giver, PromptID: g.Pending.ID, Value: keep,
	})
	if g.Pending != nil {
		t.Fatalf("pending = %+v, want nil after keeping", g.Pending)
	}
	if got := playerByID(g, giver).Equipment; len(got) != 1 || got[0] != "kleinji_hourin_scripture" {
		t.Fatalf("装备区 = %v, want [kleinji_hourin_scripture]", got)
	}
	if memory := playerByID(g, giver).KleinMemory; len(memory) != 1 || memory[0].Judgment != nil || memory[0].Held {
		t.Fatalf("kept equipment memory = %+v, want one seen-only entry", memory)
	}

	// 走完当前回合，再绕一圈回到自己：回合开始时应挂起「选择一名玩家交付命莲寺卡」的询问。
	endTurn := func(player string) {
		for guard := 0; guard < 12; guard++ {
			if g.Turn.Player != player {
				// 回合已经交给下一位：不要动他的回合开始询问（法力经典的效果就在那里挂起）。
				return
			}
			clearPending(t, e, g) // 先处理掉能力窗 / 骰目 7 的目的地询问
			if g.Turn.Step == model.StepMove {
				playMove(t, e, g)
				continue
			}
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: player})
		}
		t.Fatalf("无法结束 %s 的回合", player)
	}
	endTurn(giver)
	for g.Turn.Player != giver {
		endTurn(g.Turn.Player)
	}
	if g.Turn.Step != model.StepTurnStart {
		t.Fatalf("step = %q, want turn_start（回合开始触发装备卡的 TurnStart 效果）", g.Turn.Step)
	}
	if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer {
		t.Fatalf("pending = %+v, want choose_player", g.Pending)
	}
	if g.Pending.Context.Card == nil || g.Pending.Context.Card.ID != "kleinji_hourin_scripture" {
		t.Errorf("pending card = %+v, want kleinji_hourin_scripture", g.Pending.Context.Card)
	}

	chosen := g.Pending.Options[0].Value.Str
	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionRespond, From: giver, PromptID: g.Pending.ID, Value: model.OptionValue{Str: chosen},
	})
	if _, ok := findEvent(events, model.EventKleinGiven); !ok {
		t.Errorf("missing klein_given in %v", eventTypes(events))
	}
	if g.Pending == nil || g.Pending.Kind != model.PromptKleinResolve || g.Pending.Player != chosen {
		t.Errorf("pending = %+v, want the chosen player %q to resolve a kleinji card", g.Pending, chosen)
	}
}

// TestKleinji_HourinScriptureHandOver 验收法力经典的「交给其他玩家」分支：抽卡记录只出现一次。
//
// 背景：装备型命莲寺卡先要问「留下还是交付」，抽卡本身只发生一次，因此 klein_drawn 事件与
// 私有 klein_memory 都只能有一条（曾因为交付路径重复记录而出现两条）。
func TestKleinji_HourinScriptureHandOver(t *testing.T) {
	e := newEngine()
	g, giver, target := kleinSetup(t, e, 107, model.RoleRemilia)

	drawn := drawKleinji(t, e, g, "kleinji_hourin_scripture", target)
	if g.Pending == nil || g.Pending.Kind != model.PromptYesNo {
		t.Fatalf("pending = %+v, want the keep prompt", g.Pending)
	}

	// 选择「交给其他玩家」后，卡进入手牌；再选择收卡者完成交付。
	var handOver model.OptionValue
	for _, option := range g.Pending.Options {
		if option.Value.Bool != nil && !*option.Value.Bool {
			handOver = option.Value
		}
	}
	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionRespond, From: giver, PromptID: g.Pending.ID, Value: handOver,
	})
	if g.Pending == nil || g.Pending.Kind != model.PromptChoosePlayer || g.Pending.Player != giver {
		t.Fatalf("pending = %+v, want the drawer's target choice", g.Pending)
	}
	events = append(events, doOK(t, e, g, engine.Action{
		Type: engine.ActionRespond, From: giver, PromptID: g.Pending.ID, Value: model.OptionValue{Str: target},
	})...)

	assertEventCount(t, append(drawn, events...), model.EventKleinDrawn, 1)
	assertEventCount(t, events, model.EventKleinGiven, 1)
	if drawn := drawnRecords(playerByID(g, giver)); drawn != 1 {
		t.Errorf("递卡者的 klein_memory 抽到记录 = %d 条, want 1 条", drawn)
	}
	if g.Pending == nil || g.Pending.Kind != model.PromptKleinResolve || g.Pending.Player != target {
		t.Errorf("pending = %+v, want the receiver %q to resolve", g.Pending, target)
	}
	if got := playerByID(g, giver).Equipment; len(got) != 0 {
		t.Errorf("选择交付后装备区 = %v, want 空", got)
	}
	assertKleinDeclarations(t, e, g, "nothing")
	respondKlein(t, e, g, "nothing")
}

// drawnRecords 统计某玩家私有记忆里「抽到」的记录条数。
func drawnRecords(p *model.Player) int {
	if p == nil {
		return 0
	}
	count := 0
	for _, record := range p.KleinMemory {
		if record.Direction == model.KleinDirectionDrawn {
			count++
		}
	}
	return count
}

// assertEventCount 断言事件列表里某类型事件的条数。
func assertEventCount(t *testing.T, events []model.Event, want model.EventType, count int) {
	t.Helper()
	got := 0
	for _, event := range events {
		if event.Type == want {
			got++
		}
	}
	if got != count {
		t.Errorf("%s 事件 = %d 条, want %d 条（events=%v）", want, got, count, eventTypes(events))
	}
}

// lastEventOf 返回某类型事件的最后一条（没有时返回 nil）。
func lastEventOf(events []model.Event, want model.EventType) *model.Event {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Type == want {
			return &events[i]
		}
	}
	return nil
}

// TestKleinji_DeckIsFullyImplemented 检查发牌用的命莲寺卡都有 handler（没有留在 Pending 的卡）。
func TestKleinji_DeckIsFullyImplemented(t *testing.T) {
	cards := content.Cards()
	for _, id := range content.DeckCards(cards, model.DeckKleinji) {
		card, ok := cards[id]
		if !ok {
			t.Fatalf("card %q 不在卡表里", id)
		}
		if card.Handler == "" {
			t.Errorf("card %q 没有 handler", id)
		}
		if _, ok := content.Handlers()[card.Handler]; !ok {
			t.Errorf("card %q 的 handler %q 未注册", id, card.Handler)
		}
	}
}

func TestKleinji_NueMustObeyNamusam(t *testing.T) {
	e := newEngine()
	g, giver, target := kleinSetup(t, e, 105, model.RoleNue)
	drawKleinji(t, e, g, "kleinji_namusam", target)
	assertKleinDeclarations(t, e, g, "obey")
	events := respondKlein(t, e, g, "obey")
	assertEventCount(t, events, model.EventKleinResolved, 1)
	resolved, _ := findEvent(events, model.EventKleinResolved)
	if resolved.Data.Direction != "obey" || resolved.Data.By != giver || resolved.Data.Player != target || resolved.Data.CardID != "kleinji_namusam" {
		t.Fatalf("wrong declaration: %+v", resolved)
	}
	assertEventCount(t, events, model.EventRevealed, 1)
	reveal, _ := findEvent(events, model.EventRevealed)
	if reveal.Visibility != model.VisibilityPrivate || !reflect.DeepEqual(reveal.To, []string{giver}) || reveal.Data.Role != model.RoleNue || playerByID(g, target).Revealed {
		t.Fatalf("wrong private reveal: %+v", reveal)
	}
}
