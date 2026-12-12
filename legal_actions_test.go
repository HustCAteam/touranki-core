package tourankicore_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"testing"

	"go.uber.org/zap"

	tourankicore "touranki-core"
	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
	"touranki-core/internal/rules"
	"touranki-core/internal/store"
)

// 本文件覆盖「合法动作枚举」这条对外契约：legal_actions 是该玩家此刻可以提交的全部 action。
//
// 断言方式（与契约一致）：对每个用例，把枚举出的**每一条** action 都用 Handle 提交到
// 「同一个种子 + 同一份状态」的对局上（提交前把存储恢复成模板状态），必须被接受；
// 再挑几条已知非法的动作断言它们不在列表里。

// legalGameID 是本文件所有用例的对局 id。
const legalGameID = "g-legal"

// legalRequest 是建局请求：3 人、普通规则（开启特殊能力）、固定种子（可复现）。
const legalRequest = `{"protocol":1,"request_id":"r-1","game_id":"g-legal","action":{"type":"create",
 "players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}],
 "ruleset":{"mode":"normal","abilities":true},"seed":20260920}}`

// legalFixture 是一局「状态可自由摆布」的真实对局：真实 Core + 内存存储。
//
// 摆布方式：直接改写存储里的对局（引擎之外不得改对局真值，测试夹具是唯一例外），
// 并把改写后的那份额外留作模板 —— 每条候选提交前都先恢复模板，
// 因此「枚举时」与「提交时」看到的是同一份状态。
type legalFixture struct {
	core   *tourankicore.Core
	memory *store.Memory

	template *model.Game
}

// newLegalFixture 建立一局已开好局（waiting → running）的对局。
func newLegalFixture(t *testing.T) *legalFixture {
	t.Helper()

	memory := store.NewMemory()
	core := tourankicore.New(tourankicore.Options{Logger: zap.NewNop(), Store: memory})
	fixture := &legalFixture{core: core, memory: memory}

	if response := handle(t, core, legalRequest); !response.OK {
		t.Fatalf("create: %+v", response.Error)
	}
	start := `{"protocol":1,"request_id":"r-2","game_id":"` + legalGameID + `","action":{"type":"start"}}`
	if response := handle(t, core, start); !response.OK {
		t.Fatalf("start: %+v", response.Error)
	}

	fixture.template = fixture.load(t)
	return fixture
}

// load 读取存储里的对局副本。
func (f *legalFixture) load(t *testing.T) *model.Game {
	t.Helper()

	game, err := f.memory.Load(context.Background(), legalGameID)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return game
}

// patch 改写对局状态，并把改写结果记为模板状态。
func (f *legalFixture) patch(t *testing.T, mutate func(game *model.Game)) *model.Game {
	t.Helper()

	game := f.load(t)
	mutate(game)
	if err := f.memory.Save(context.Background(), game); err != nil {
		t.Fatalf("save: %v", err)
	}
	f.template = game
	return game
}

// restore 把存储恢复成模板状态。
func (f *legalFixture) restore(t *testing.T) {
	t.Helper()

	if err := f.memory.Save(context.Background(), f.template); err != nil {
		t.Fatalf("restore: %v", err)
	}
}

// raw 返回当前存储里对局的 JSON（用于断言枚举不改动状态）。
func (f *legalFixture) raw(t *testing.T) string {
	t.Helper()

	encoded, err := json.Marshal(f.load(t))
	if err != nil {
		t.Fatalf("marshal game: %v", err)
	}
	return string(encoded)
}

// actions 枚举某玩家此刻的合法动作，并断言枚举本身没有改动对局状态（E-6）。
func (f *legalFixture) actions(t *testing.T, playerID string) []tourankicore.LegalAction {
	t.Helper()

	f.restore(t)
	before := f.raw(t)

	actions, err := f.core.LegalActions(legalGameID, playerID)
	if err != nil {
		t.Fatalf("LegalActions(%s): %v", playerID, err)
	}
	if after := f.raw(t); after != before {
		t.Errorf("LegalActions 改动了对局状态:\n前 %s\n后 %s", before, after)
	}
	return actions
}

func (f *legalFixture) submit(t *testing.T, playerID string, action tourankicore.LegalAction) proto.Response {
	t.Helper()
	request := fmt.Sprintf(`{"protocol":1,"request_id":"r-legal","game_id":%q,"from":%q,"action":%s}`,
		legalGameID, playerID, encodeAction(action))
	return handle(t, f.core, request)
}

// accept 把每条候选原样提交给 Handle（提交前恢复模板状态），每条都必须被接受。
func (f *legalFixture) accept(t *testing.T, playerID string, actions []tourankicore.LegalAction) {
	t.Helper()

	for _, action := range actions {
		f.restore(t)
		if response := f.submit(t, playerID, action); !response.OK {
			t.Fatalf("候选动作被 Handle 拒绝: %s → %+v", encodeAction(action), response.Error)
		}
	}
}

func (f *legalFixture) rejectIllegal(t *testing.T, playerID string, action tourankicore.LegalAction) {
	t.Helper()
	before := f.raw(t)
	response := f.submit(t, playerID, action)
	if response.OK || response.Error == nil || response.Error.Code != proto.CodeIllegalAction {
		t.Fatalf("%s: want ILLEGAL_ACTION, got %+v", encodeAction(action), response.Error)
	}
	if after := f.raw(t); after != before {
		t.Fatalf("被拒绝的动作 %s 改动了对局状态:\n前 %s\n后 %s", encodeAction(action), before, after)
	}
}

// enumerate 枚举 + 逐条提交验证。
func (f *legalFixture) enumerate(t *testing.T, playerID string) []tourankicore.LegalAction {
	t.Helper()

	actions := f.actions(t, playerID)
	f.accept(t, playerID, actions)
	return actions
}

// settle 把对局摆到「进行中、没有 pending、结算栈为空、按座位落位」的公共起点。
func settle(game *model.Game) {
	game.Phase = model.PhaseRunning
	game.Pending = nil
	game.Stack = nil
	game.Result = nil
	game.WinCheckNeeded = false
	game.Round = 1
	game.Turn = model.TurnState{Player: "p-1", Step: model.StepMove}

	for index, player := range game.Players {
		player.Alive = true
		player.Slot = index
		player.Damage = 0
		player.Revealed = false
		player.RevealPermission = false
		player.Equipment = []string{}
		player.AbilityUses = nil
	}
}

// slotOf 返回某场所卡在棋盘上的格号（6 张场所卡各占一格，必定存在）。
func slotOf(t *testing.T, game *model.Game, place model.PlaceID) int {
	t.Helper()

	slot, ok := game.Board.SlotOf(place)
	if !ok {
		t.Fatalf("棋盘上没有 %q", place)
	}
	return slot
}

// partnerSlot 返回与 slot 互为射程（同區域）的另一格。
func partnerSlot(t *testing.T, game *model.Game, slot int) int {
	t.Helper()

	for _, pair := range game.Board.Ranges {
		if pair[0] == slot {
			return pair[1]
		}
		if pair[1] == slot {
			return pair[0]
		}
	}
	t.Fatalf("场所格 %d 不在任何射程配对里", slot)
	return -1
}

// distantSlot 返回一个与 slot 既不同格、也不互在射程内的场所格。
func distantSlot(t *testing.T, game *model.Game, slot int) int {
	t.Helper()

	for candidate := range game.Board.Places {
		if candidate == slot || rules.InRange(game.Board, slot, candidate) {
			continue
		}
		return candidate
	}
	t.Fatalf("找不到与场所格 %d 不互在射程内的场所格", slot)
	return -1
}

// equipmentCardID 返回卡表里第一件装备卡 id（按 id 排序，结果稳定）。
func equipmentCardID(t *testing.T) string {
	t.Helper()

	set := content.Default()
	ids := make([]string, 0, len(set.Cards))
	for id, card := range set.Cards {
		if card.Kind == model.CardEquipment && card.Equip != nil {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		t.Fatal("卡表里没有装备卡")
	}
	return ids[0]
}

// encodeAction 把一条候选编码成规范 JSON（map 字段的键由 encoding/json 排序）。
func encodeAction(action tourankicore.LegalAction) string {
	raw, err := json.Marshal(action)
	if err != nil {
		panic("legal action must marshal: " + err.Error())
	}
	return string(raw)
}

// actionList 返回候选列表的规范 JSON 形式，用于失败信息。
func actionList(actions []tourankicore.LegalAction) []string {
	encoded := make([]string, 0, len(actions))
	for _, action := range actions {
		encoded = append(encoded, encodeAction(action))
	}
	return encoded
}

// containsAction 报告候选列表里是否有这条 action（按 JSON 形状比较）。
func containsAction(actions []tourankicore.LegalAction, want tourankicore.LegalAction) bool {
	target := encodeAction(want)
	for _, action := range actions {
		if encodeAction(action) == target {
			return true
		}
	}
	return false
}

// has 断言候选列表里有这条 action。
func has(t *testing.T, actions []tourankicore.LegalAction, want tourankicore.LegalAction) {
	t.Helper()

	if !containsAction(actions, want) {
		t.Errorf("legal_actions 缺少 %s；实际 %v", encodeAction(want), actionList(actions))
	}
}

// lacks 断言候选列表里没有这条 action（已知非法动作）。
func lacks(t *testing.T, actions []tourankicore.LegalAction, unwanted tourankicore.LegalAction) {
	t.Helper()

	if containsAction(actions, unwanted) {
		t.Errorf("legal_actions 不该包含 %s；实际 %v", encodeAction(unwanted), actionList(actions))
	}
}

// onlyTypes 断言候选列表里只出现给定的 action 类型。
func onlyTypes(t *testing.T, actions []tourankicore.LegalAction, allowed ...string) {
	t.Helper()

	permitted := make(map[string]bool, len(allowed))
	for _, kind := range allowed {
		permitted[kind] = true
	}
	for _, action := range actions {
		if !permitted[action.Type] {
			t.Errorf("legal_actions 出现了不该有的类型 %q：%s", action.Type, encodeAction(action))
		}
	}
}

// TestLegalActions_MoveStep 覆盖移动步骤：掷骰必给，灵梦的「梦想封印 瞬」提供相邻移动。
func TestLegalActions_MoveStep(t *testing.T) {
	fixture := newLegalFixture(t)

	t.Run("灵梦未使用瞬时可移动到相邻场所", func(t *testing.T) {
		game := fixture.patch(t, func(game *model.Game) {
			settle(game)
			game.Players[0].Role = model.RoleReimu
			game.Players[0].Revealed = true
			game.Players[0].Slot = 0
		})
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "move", Mode: "dice"})

		partner := partnerSlot(t, game, 0)
		has(t, actions, tourankicore.LegalAction{Type: "move", Mode: "adjacent", Slot: new(partner)})
		lacks(t, actions, tourankicore.LegalAction{Type: "move", Mode: "adjacent", Slot: new(0)})
		for slot := range game.Board.Places {
			if slot == partner {
				continue
			}
			lacks(t, actions, tourankicore.LegalAction{Type: "move", Mode: "adjacent", Slot: new(slot)})
		}

		// 移动是必须的；也不是场所行动步骤。
		lacks(t, actions, tourankicore.LegalAction{Type: "pass"})
		lacks(t, actions, tourankicore.LegalAction{Type: "area", Place: "eientei", Mode: "damage", Target: "p-2"})
		// 已经公开过身份：不能再公开。
		lacks(t, actions, tourankicore.LegalAction{Type: "reveal"})
	})

	t.Run("没有相邻移动能力时只给掷骰", func(t *testing.T) {
		game := fixture.patch(t, func(game *model.Game) {
			settle(game)
			game.Players[0].Role = model.RoleMarisa
		})
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "move", Mode: "dice"})
		for slot := range game.Board.Places {
			lacks(t, actions, tourankicore.LegalAction{Type: "move", Mode: "adjacent", Slot: new(slot)})
		}
		// 未公开且没有公开限制：可以公开自己的角色卡。
		has(t, actions, tourankicore.LegalAction{Type: "reveal"})
	})
}

// TestLegalActions_AreaStep 覆盖场所行动步骤：当前场所的每个合法参数组合 + pass。
func TestLegalActions_AreaStep(t *testing.T) {
	fixture := newLegalFixture(t)

	t.Run("永远亭：效果 × 目标", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			settle(game)
			game.Turn.Step = model.StepArea
			game.Players[0].Slot = slotOf(t, game, model.PlaceEientei)
		})
		actions := fixture.enumerate(t, "p-1")

		for _, mode := range []string{"damage", "heal"} {
			for _, target := range []string{"p-1", "p-2", "p-3"} {
				has(t, actions, tourankicore.LegalAction{Type: "area", Place: "eientei", Mode: mode, Target: target})
			}
			// 少了目标：永远亭必须指定对象。
			lacks(t, actions, tourankicore.LegalAction{Type: "area", Place: "eientei", Mode: mode})
		}
		// 少了效果：永远亭必须指定 damage / heal。
		lacks(t, actions, tourankicore.LegalAction{Type: "area", Place: "eientei", Target: "p-2"})
		// 不在该场所、不是该步骤。
		lacks(t, actions, tourankicore.LegalAction{Type: "area", Place: "hakurei"})
		lacks(t, actions, tourankicore.LegalAction{Type: "move", Mode: "dice"})
		// 场所行动可以放弃。
		has(t, actions, tourankicore.LegalAction{Type: "pass"})
	})

	t.Run("人类村落：先选择卡组", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			settle(game)
			game.Turn.Step = model.StepArea
			game.Players[0].Slot = slotOf(t, game, model.PlaceHumanVillage)
		})
		actions := fixture.enumerate(t, "p-1")

		for _, deck := range []string{"hakurei", "moriya", "kleinji"} {
			has(t, actions, tourankicore.LegalAction{Type: "area", Place: "human_village", Deck: deck})
		}
		lacks(t, actions, tourankicore.LegalAction{Type: "area", Place: "human_village", Deck: "kleinji", Target: "p-2"})
		lacks(t, actions, tourankicore.LegalAction{Type: "area", Place: "human_village", Deck: "unknown"})
	})

	t.Run("命莲寺：先抽牌再选择收卡者", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			settle(game)
			game.Turn.Step = model.StepArea
			game.Players[0].Slot = slotOf(t, game, model.PlaceKleinji)
		})
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "area", Place: "kleinji"})
		lacks(t, actions, tourankicore.LegalAction{Type: "area", Place: "kleinji", Target: "p-2"})
	})

	t.Run("魔法之森：只列别人真正持有的装备", func(t *testing.T) {
		held := equipmentCardID(t)
		fixture.patch(t, func(game *model.Game) {
			settle(game)
			game.Turn.Step = model.StepArea
			game.Players[0].Slot = slotOf(t, game, model.PlaceMagicForest)
			game.Players[1].Equipment = []string{held}
		})
		actions := fixture.enumerate(t, "p-1")

		// 不给卡牌：视为已执行效果（规则 §二・魔法之森）。
		has(t, actions, tourankicore.LegalAction{Type: "area", Place: "magic_forest"})
		has(t, actions, tourankicore.LegalAction{Type: "area", Place: "magic_forest", Card: held})
		// 没人持有的卡（含自己持有的卡）不可夺取。
		lacks(t, actions, tourankicore.LegalAction{Type: "area", Place: "magic_forest", Card: "phantom_card"})
	})
}

func TestLegalActions_DiscardCard(t *testing.T) {
	for _, card := range []string{"hakurei_sake", "moriya_kaguya_treasure"} {
		t.Run(card, func(t *testing.T) {
			f := newLegalFixture(t)
			deck := content.Cards()[card].Deck
			f.patch(t, func(g *model.Game) {
				settle(g)
				g.Turn.Step = model.StepArea
				g.Players[0].Role = model.RoleReimu
				g.Players[0].Slot = slotOf(t, g, model.PlaceHumanVillage)
				g.Players[0].Hand = []string{"kleinji_a1"}
				g.Decks[deck].Cards = []string{card}
			})
			draw := f.submit(t, "p-1", proto.ActionDTO{Type: "area", Place: "human_village", Deck: string(deck)})
			p := draw.Pending
			if !draw.OK || p == nil || p.Kind != proto.PromptDiscardCard || p.Player != "p-1" || p.Text == "" ||
				p.PrivateInfo == nil || p.PrivateInfo.Held || p.PrivateInfo.Card == nil || p.PrivateInfo.Card.ID != card ||
				p.AllowPass || len(p.Options) != 1 || p.Options[0].Value != "discard" || p.Options[0].Label != "弃牌" {
				t.Fatalf("draw: pending=%+v error=%+v", p, draw.Error)
			}
			before := f.raw(t)
			waiting := f.load(t)
			if len(waiting.Decks[deck].Cards) != 0 || len(waiting.Decks[deck].Discard) != 0 ||
				!reflect.DeepEqual(waiting.Players[0].Hand, []string{"kleinji_a1"}) {
				t.Fatal("pending card must leave its deck but not enter either discard or persistent hand")
			}
			// 重新构造 Core，只从存储恢复待弃牌及其场所帧。
			f.core = tourankicore.New(tourankicore.Options{Logger: zap.NewNop(), Store: f.memory})
			query := proto.ActionDTO{Type: "state", Viewer: "p-1", SinceSeq: draw.Seq}
			resumed := f.submit(t, "", query)
			if !resumed.OK || resumed.Seq != draw.Seq || !reflect.DeepEqual(resumed.Pending, p) || len(resumed.Events) != 0 {
				t.Fatalf("lost pending on reconnect: %+v", resumed)
			}
			query.Viewer = "p-2"
			other := f.submit(t, "", query)
			if !other.OK || other.Pending == nil || other.Pending.Text != "" || len(other.Pending.Options) != 0 ||
				other.Pending.PrivateInfo != nil || other.Pending.Context != nil {
				t.Fatalf("other seat saw the private reason or card context: %+v", other.Pending)
			}
			view := botView(t, f, resumed, proto.RulesetDTO{Mode: "normal", Abilities: true})
			want := proto.ActionDTO{Type: "respond", PromptID: p.PromptID, Value: []byte(`"discard"`)}
			if len(view.Legal) != 1 || !reflect.DeepEqual(view.Legal[0], want) {
				t.Fatalf("legal: %s", actionList(view.Legal))
			}
			if actions, err := f.core.LegalActions(legalGameID, "p-2"); err != nil || len(actions) != 0 {
				t.Fatalf("other seat actions=%v err=%v", actions, err)
			}
			policy := tourankicore.NewBotPolicy()
			for _, mode := range []tourankicore.AutomationMode{tourankicore.Competitive, tourankicore.Conservative} {
				if order := policy.Rank(view, mode); !reflect.DeepEqual(order, []int{0}) {
					t.Fatalf("bot or timeout cannot discard: %v", order)
				}
			}
			for _, bad := range []struct {
				from   string
				action proto.ActionDTO
				code   proto.ErrorCode
			}{
				{"p-2", want, proto.CodeNotYourTurn},
				{"p-1", proto.ActionDTO{Type: "respond", PromptID: "stale", Value: want.Value}, proto.CodeWrongPrompt},
				{"p-1", proto.ActionDTO{Type: "respond", PromptID: p.PromptID, Value: []byte(`true`)}, proto.CodeInvalidOption},
				{"p-1", proto.ActionDTO{Type: "respond", PromptID: p.PromptID, Value: []byte(`"pass"`)}, proto.CodeInvalidOption},
				{"p-1", proto.ActionDTO{Type: "pass", PromptID: p.PromptID}, proto.CodeIllegalAction},
				{"p-1", proto.ActionDTO{Type: "reveal"}, proto.CodeIllegalAction},
			} {
				r := f.submit(t, bad.from, bad.action)
				if r.OK || r.Error == nil || r.Error.Code != bad.code || f.raw(t) != before {
					t.Fatalf("query/invalid reply changed pending or failed incorrectly: %+v => %+v", bad, r.Error)
				}
			}
			request := fmt.Sprintf(`{"protocol":1,"request_id":"discard","game_id":%q,"from":"p-1","action":{"type":"respond","prompt_id":%q,"value":"discard","extension":42}}`, legalGameID, p.PromptID)
			done := handle(t, f.core, request)
			after := f.load(t)
			if !done.OK || done.Pending != nil || done.Seq != draw.Seq+1 || after.Turn.Step != model.StepAttack ||
				after.RNG != waiting.RNG || !reflect.DeepEqual(after.Decks[deck].Discard, []string{card}) ||
				!reflect.DeepEqual(after.Players[0].Hand, waiting.Players[0].Hand) {
				t.Fatalf("discard: error=%+v pending=%+v step=%s discard=%v", done.Error, done.Pending, after.Turn.Step, after.Decks[deck].Discard)
			}
			visible := f.submit(t, "", query)
			if !visible.OK || len(visible.Events) != 1 || visible.Events[0].Type != "card_resolved" ||
				visible.Events[0].Data.Reason != "ineffective" || visible.Events[0].Data.Deck != string(deck) {
				t.Fatalf("public resolution should disclose only the ineffective marker: %+v", visible.Events)
			}
			saved := f.raw(t)
			if replay := f.submit(t, "p-1", want); replay.OK || replay.Error == nil || replay.Error.Code != proto.CodeNoPending || f.raw(t) != saved {
				t.Fatalf("replayed discard: %+v", replay.Error)
			}
		})
	}
}

// TestLegalActions_AttackStep 覆盖攻击步骤：合法单目标、射程内全体、强制攻击时没有 pass。
func TestLegalActions_AttackStep(t *testing.T) {
	fixture := newLegalFixture(t)

	// secondRound 摆出「第二轮、攻击步骤、p-1 与 p-2 同格、p-3 在射程外」的起点。
	secondRound := func(game *model.Game) {
		settle(game)
		game.Round = 2
		game.Turn.Step = model.StepAttack
		game.Players[0].Role = model.RoleMarisa
		game.Players[0].Slot = 0
		game.Players[1].Slot = 0
		game.Players[2].Slot = distantSlot(t, game, 0)
	}

	t.Run("单目标", func(t *testing.T) {
		fixture.patch(t, secondRound)
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2"}})
		lacks(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-3"}}) // 射程外
		lacks(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2", "p-3"}})
		has(t, actions, tourankicore.LegalAction{Type: "pass"})
	})

	t.Run("射程内多人：普通攻击仍只接受单目标", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			secondRound(game)
			game.Players[2].Slot = 0
		})
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2"}})
		has(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-3"}})
		lacks(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2", "p-3"}})
		has(t, actions, tourankicore.LegalAction{Type: "pass"})
	})

	t.Run("歌仙与动物：只能攻击通常射程外目标", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			secondRound(game)
			game.Players[0].Equipment = []string{model.CardPoetAndAnimal}
		})
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-3"}})
		lacks(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2"}})
		has(t, actions, tourankicore.LegalAction{Type: "pass"})
	})

	t.Run("Master Spark：普通单目标与显式全体模式并存", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			secondRound(game)
			game.Players[2].Slot = 0
			game.Players[0].Equipment = []string{model.CardMasterSpark}
		})
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2"}})
		has(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-3"}})
		has(t, actions, tourankicore.LegalAction{
			Type: "attack", Targets: []string{"p-2", "p-3"}, AttackAll: true,
		})
		has(t, actions, tourankicore.LegalAction{Type: "pass"})
	})

	t.Run("火の鳥：必须攻击时没有 pass", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			secondRound(game)
			game.Players[0].Equipment = []string{"moriya_phoenix"}
		})
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2"}})
		lacks(t, actions, tourankicore.LegalAction{Type: "pass"})
	})

	t.Run("第一轮可以攻击", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			secondRound(game)
			game.Round = 1
			game.Players[2].Slot = 0
		})
		actions := fixture.enumerate(t, "p-1")

		has(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2"}})
		lacks(t, actions, tourankicore.LegalAction{Type: "attack", Targets: []string{"p-2", "p-3"}})
		has(t, actions, tourankicore.LegalAction{Type: "pass"})
	})
}

// TestLegalActions_Pending 覆盖 pending 询问：属于自己→respond（+ 允许放弃时 pass）；属于别人→空。
func TestLegalActions_Pending(t *testing.T) {
	fixture := newLegalFixture(t)

	// pendingForSecond 摆一个属于 p-2 的选择（骰目 7 的目的地询问），此时轮到 p-1。
	pendingForSecond := func(game *model.Game) {
		settle(game)
		game.Players[1].Revealed = true // 公开过身份：询问期间没有别的可选动作
		game.Pending = &model.Pending{
			ID:     "pr-99",
			Player: "p-2",
			Kind:   model.PromptChoosePlace,
			Text:   "骰目合计为 7：请选择移动目的地",
			Options: []model.Option{
				{Value: model.OptionValue{Int: new(3)}, Label: "命莲寺"},
				{Value: model.OptionValue{Int: new(4)}, Label: "守矢神社"},
			},
			Context: model.PromptContext{D4: 3, D6: 4},
		}
	}

	t.Run("别人有询问时只能等待", func(t *testing.T) {
		fixture.patch(t, pendingForSecond)

		if actions := fixture.actions(t, "p-1"); len(actions) != 0 {
			t.Fatalf("等待期间不该有合法动作: %v", actionList(actions))
		}

		// 空列表的含义：引擎此刻确实拒绝 p-1 的提交。
		fixture.restore(t)
		request := `{"protocol":1,"request_id":"r-wait","game_id":"` + legalGameID +
			`","from":"p-1","action":{"type":"move","mode":"dice"}}`
		if response := handle(t, fixture.core, request); response.Error == nil || response.Error.Code != proto.CodeNotYourTurn {
			t.Fatalf("move = %+v, want NOT_YOUR_TURN", response)
		}
	})

	t.Run("自己有询问时每个选项一条 respond", func(t *testing.T) {
		fixture.patch(t, pendingForSecond)
		actions := fixture.enumerate(t, "p-2")

		onlyTypes(t, actions, "respond")
		for _, value := range []string{"3", "4"} {
			has(t, actions, tourankicore.LegalAction{
				Type:     "respond",
				PromptID: "pr-99",
				Value:    json.RawMessage(value),
			})
		}
		// 不在选项里的取值、以及未开放放弃时，都不该出现。
		lacks(t, actions, tourankicore.LegalAction{Type: "respond", PromptID: "pr-99", Value: json.RawMessage("5")})
		lacks(t, actions, tourankicore.LegalAction{Type: "pass"})
	})

	t.Run("允许放弃时多一条 pass", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			pendingForSecond(game)
			game.Pending.AllowPass = true
		})
		actions := fixture.enumerate(t, "p-2")

		onlyTypes(t, actions, "respond", "pass")
		has(t, actions, tourankicore.LegalAction{Type: "pass", PromptID: "pr-99"})
	})
}

// TestLegalActions_AbilityStep 覆盖回合开始与自己回合内的主动能力；
// 带参数能力由 handler 在状态副本上展开为可直接提交的完整动作。
func TestLegalActions_AbilityStep(t *testing.T) {
	fixture := newLegalFixture(t)

	turnStart := func(game *model.Game) {
		settle(game)
		game.Turn.Step = model.StepTurnStart
	}

	t.Run("需要目标的能力：每个存活玩家一条", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			turnStart(game)
			game.Players[0].Role = model.RoleMarisa
			game.Players[0].Revealed = true
		})
		actions := fixture.enumerate(t, "p-1")

		onlyTypes(t, actions, "ability")
		for _, target := range []string{"p-2", "p-3"} {
			has(t, actions, tourankicore.LegalAction{
				Type:    "ability",
				Ability: "marisa_master_spark",
				Params:  map[string]string{"target": target},
			})
		}
		lacks(t, actions, tourankicore.LegalAction{
			Type:    "ability",
			Ability: "marisa_master_spark",
			Params:  map[string]string{"target": "p-1"},
		})
		// 不带参数会被引擎追问目标，因此不是一条「完整」的候选。
		lacks(t, actions, tourankicore.LegalAction{Type: "ability", Ability: "marisa_master_spark"})
		// 不是自己的角色能力。
		lacks(t, actions, tourankicore.LegalAction{
			Type:    "ability",
			Ability: "reimu_dream_seal",
			Params:  map[string]string{"target": "p-2"},
		})
	})

	t.Run("未公开不能使用能力", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			turnStart(game)
			game.Players[0].Role = model.RoleMarisa
			game.Players[0].Revealed = false
		})
		actions := fixture.actions(t, "p-1")

		onlyTypes(t, actions, "reveal")
		has(t, actions, tourankicore.LegalAction{Type: "reveal"})
		fixture.rejectIllegal(t, "p-1", tourankicore.LegalAction{
			Type:    "ability",
			Ability: "marisa_master_spark",
			Params:  map[string]string{"target": "p-2"},
		})
		fixture.accept(t, "p-1", actions)
	})

	t.Run("鵺能力：自己回合内选择其他目标，首次可伤害或回复", func(t *testing.T) {
		fixture.patch(t, func(game *model.Game) {
			settle(game)
			game.Turn.Step = model.StepMove
			game.Players[0].Role = model.RoleNue
			game.Players[0].Revealed = true
		})
		actions := fixture.enumerate(t, "p-1")

		onlyTypes(t, actions, "ability", "move")
		for _, target := range []string{"p-2", "p-3"} {
			for _, option := range []string{"damage", "heal"} {
				has(t, actions, tourankicore.LegalAction{
					Type:    "ability",
					Ability: "nue_ryuuji_bow",
					Params:  map[string]string{"target": target, "option": option},
				})
			}
		}
		lacks(t, actions, tourankicore.LegalAction{
			Type:    "ability",
			Ability: "nue_ryuuji_bow",
			Params:  map[string]string{"target": "p-1", "option": "damage"},
		})
	})
}

func TestLegalActions_NoHiddenReactionOracle(t *testing.T) {
	f := newLegalFixture(t)
	var first []tourankicore.LegalAction
	for i, role := range []string{model.RoleCirno, model.RoleReimu} {
		f.patch(t, func(g *model.Game) {
			settle(g)
			g.Players[0].Role, g.Players[0].Revealed = model.RoleUtsuho, true
			g.Players[1].Role, g.Players[1].Damage = role, 8
			g.Players[2].Role = model.RoleMarisa
			g.RNG.Seed = int64(i)
		})
		actions := f.enumerate(t, "p-1")
		for n := range 6 {
			has(t, actions, tourankicore.LegalAction{Type: "ability", Ability: content.AbilityUtsuhoMegaFlare, Params: map[string]string{"slot": strconv.Itoa(n)}})
		}
		if i == 0 {
			first = actions
		} else if !reflect.DeepEqual(actions, first) {
			t.Fatal("choice set depends on hidden rescue or upcoming dice")
		}
		f.restore(t)
		for _, bad := range []string{"-1", "6", "1.0", "01", ""} {
			f.rejectIllegal(t, "p-1", tourankicore.LegalAction{Type: "ability", Ability: content.AbilityUtsuhoMegaFlare, Params: map[string]string{"slot": bad}})
		}
	}
}

func TestAbilityParameterPrefixes(t *testing.T) {
	f := newLegalFixture(t)
	card := equipmentCardID(t)
	f.patch(t, func(g *model.Game) {
		settle(g)
		g.Turn.Step = model.StepTurnStart
		g.Players[0].Role, g.Players[0].Revealed = model.RoleSakuya, true
		g.Players[1].Equipment = []string{card}
	})
	action := func(params map[string]string) tourankicore.LegalAction {
		return tourankicore.LegalAction{Type: "ability", Ability: content.AbilitySakuyaEternalMeek, Params: params}
	}
	actions := f.enumerate(t, "p-1")
	has(t, actions, action(map[string]string{"option": "equipment", "target": "p-2", "card": card}))
	f.restore(t)
	for _, params := range []map[string]string{
		{"target": "p-2"}, {"option": "equipment", "target": "p-3", "card": card}, {"option": "damage", "card": card, "target": "p-2"},
		{"option": "damage", "target": "p-1"}, {"option": "equipment", "card": card}, {"option": "damage", "target": "p-3", "d4": "3"},
	} {
		f.rejectIllegal(t, "p-1", action(params))
	}
	for i, params := range []map[string]string{nil, {"option": "equipment"}, {"option": "equipment", "target": "p-2"}} {
		f.restore(t)
		res := f.submit(t, "p-1", action(params))
		if !res.OK || res.Pending == nil || res.Pending.Kind != []string{"choose_mode", "choose_player", "choose_equipment"}[i] {
			t.Fatalf("prefix %v: %+v", params, res.Pending)
		}
		for _, a := range res.Views["p-1"].Private.Abilities {
			if a.Usable {
				t.Fatal("active skill offered during prompt")
			}
		}
	}
}

func TestLegalActions_NueRevealGate(t *testing.T) {
	for _, tt := range []struct {
		name              string
		revealed, enabled bool
	}{
		{name: "hidden", enabled: true},
		{name: "disabled", revealed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newLegalFixture(t)
			setGate := func(g *model.Game) {
				g.Ruleset.Abilities = tt.enabled
				g.Players[0].Revealed = tt.revealed
			}
			f.patch(t, func(g *model.Game) {
				settle(g)
				g.Players[0].Role = model.RoleNue
				g.Players[1].Damage = 2
				setGate(g)
			})
			actions := f.actions(t, "p-1")
			onlyTypes(t, actions, "move", "reveal")
			if !tt.revealed {
				has(t, actions, tourankicore.LegalAction{Type: "reveal"})
			}
			for _, params := range []map[string]string{
				nil,
				{"target": "p-2"},
				{"target": "p-2", "option": "damage"},
				{"target": "p-2", "option": "heal"},
			} {
				f.rejectIllegal(t, "p-1", tourankicore.LegalAction{
					Type: "ability", Ability: content.AbilityNueRyuujiBow, Params: params,
				})
			}

			// 先取得真实询问，再模拟存档中的技能门槛已不满足。合法枚举和续接都必须复核。
			for _, prompt := range []struct {
				params map[string]string
				kind   model.PromptKind
				value  string
			}{
				{nil, model.PromptChoosePlayer, `"p-2"`},
				{map[string]string{"target": "p-2"}, model.PromptChooseMode, `"heal"`},
			} {
				f.patch(t, func(g *model.Game) {
					g.Ruleset.Abilities = true
					g.Players[0].Revealed = true
					g.Pending = nil
				})
				start := tourankicore.LegalAction{Type: "ability", Ability: content.AbilityNueRyuujiBow, Params: prompt.params}
				if response := f.submit(t, "p-1", start); !response.OK {
					t.Fatalf("start: %+v", response.Error)
				}
				g := f.load(t)
				if g.Pending == nil || g.Pending.Kind != prompt.kind {
					t.Fatalf("pending=%+v, want %s", g.Pending, prompt.kind)
				}
				answer := tourankicore.LegalAction{
					Type: "respond", PromptID: g.Pending.ID, Value: json.RawMessage(prompt.value),
				}
				f.template = g
				has(t, f.actions(t, "p-1"), answer)
				f.patch(t, setGate)
				lacks(t, f.actions(t, "p-1"), answer)
				f.rejectIllegal(t, "p-1", answer)
			}
		})
	}
}
