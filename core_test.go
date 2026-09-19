package tourankicore_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"go.uber.org/zap"

	tourankicore "touranki-core"
	"touranki-core/internal/proto"
	"touranki-core/internal/store"
)

// newCore 构造一个日志丢弃、内存存储的 Core。
func newCore(t *testing.T) *tourankicore.Core {
	t.Helper()
	return tourankicore.New(tourankicore.Options{Logger: zap.NewNop()})
}

// handle 处理一条请求并解析响应。
func handle(t *testing.T, core *tourankicore.Core, request string) proto.Response {
	t.Helper()
	raw, err := core.Handle(context.Background(), []byte(request))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	var response proto.Response
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatalf("unmarshal response: %v\n%s", err, raw)
	}
	return response
}

// createRequest 是 Core README 4.3 的建局请求（seed 固定，便于复现）。
const createRequest = `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"create",
 "players":[{"id":"p-1","name":"A","seat":0},{"id":"p-2","name":"B","seat":1},{"id":"p-3","name":"C","seat":2}],
 "ruleset":{"mode":"normal","abilities":true},"seed":12345}}`

func TestHandle_CreateStartMove(t *testing.T) {
	core := newCore(t)

	t.Run("create", func(t *testing.T) {
		response := handle(t, core, createRequest)
		if !response.OK {
			t.Fatalf("create failed: %+v", response.Error)
		}
		if response.Protocol != proto.Protocol || response.RequestID != "r-1" || response.GameID != "g-1" {
			t.Errorf("envelope = %+v", response)
		}
		if response.Seq != 0 {
			t.Errorf("seq = %d, want 0 (给了 seed 时 create 不产生事件)", response.Seq)
		}
		if response.State == nil || response.State.Phase != "waiting" {
			t.Fatalf("state = %+v, want phase waiting", response.State)
		}
		if len(response.Events) != 0 {
			t.Errorf("events = %+v, want empty", response.Events)
		}
		if len(response.Views) != 3 {
			t.Errorf("views = %d, want 3", len(response.Views))
		}
		for id, view := range response.Views {
			// 角色卡在 start 之后才发；create 阶段不应出现私有角色信息。
			if view.Private.RoleCard != nil {
				t.Errorf("view %s already has a role card before start", id)
			}
		}
	})

	t.Run("duplicate_create", func(t *testing.T) {
		response := handle(t, core, createRequest)
		if response.OK || response.Error == nil || response.Error.Code != proto.CodeBadRequest {
			t.Fatalf("duplicate create = %+v, want BAD_REQUEST", response)
		}
	})

	var turnPlayer string
	t.Run("start", func(t *testing.T) {
		response := handle(t, core, `{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"start"}}`)
		if !response.OK {
			t.Fatalf("start failed: %+v", response.Error)
		}
		if response.Seq != 1 {
			t.Errorf("seq = %d, want 1", response.Seq)
		}
		if response.State == nil || response.State.Phase != "running" {
			t.Fatalf("state = %+v, want running", response.State)
		}
		turnPlayer = response.State.Turn.Player
		// 先手角色的能力在回合开始时询问（是否使用特殊能力？）；协议测试只关心「进入移动步骤」，
		// 因此先把能力窗关掉，再看步骤。
		if response.Pending != nil {
			decline := handle(t, core, `{"protocol":1,"request_id":"r-2b","game_id":"g-1","from":"`+turnPlayer+`","action":{"type":"pass","prompt_id":"`+response.Pending.PromptID+`"}}`)
			if !decline.OK {
				t.Fatalf("decline ability: %+v", decline.Error)
			}
			response = decline
		}
		if response.State.Turn.Step != "move" {
			t.Errorf("step = %q, want move", response.State.Turn.Step)
		}
		if len(response.Events) == 0 || response.Events[0].Type != "game_started" {
			t.Errorf("events = %+v, want game_started first", response.Events)
		}
		for id, view := range response.Views {
			if view.Private.RoleCard == nil {
				t.Errorf("view %s has no role card after start", id)
			}
		}
	})

	t.Run("move", func(t *testing.T) {
		response := handle(t, core, `{"protocol":1,"request_id":"r-3","game_id":"g-1","from":"`+turnPlayer+`","action":{"type":"move","mode":"dice"}}`)
		if !response.OK {
			t.Fatalf("move failed: %+v", response.Error)
		}

		if response.Pending != nil {
			if response.Pending.Kind != proto.PromptChoosePlace {
				t.Fatalf("pending kind = %q, want choose_place", response.Pending.Kind)
			}
			if response.Pending.Player != turnPlayer {
				t.Errorf("pending player = %q, want %q", response.Pending.Player, turnPlayer)
			}
			// 选择目的地后进入场所行动步骤。
			option := response.Pending.Options[0]
			raw, err := json.Marshal(option.Value)
			if err != nil {
				t.Fatalf("marshal option: %v", err)
			}
			follow := `{"protocol":1,"request_id":"r-4","game_id":"g-1","from":"` + turnPlayer + `","action":{"type":"respond","prompt_id":"` + response.Pending.PromptID + `","value":` + string(raw) + `}}`
			next := handle(t, core, follow)
			if !next.OK {
				t.Fatalf("respond failed: %+v", next.Error)
			}
			if next.Pending != nil {
				t.Errorf("pending = %+v, want nil after respond", next.Pending)
			}
			if next.State.Turn.Step != "area" {
				t.Errorf("step = %q, want area", next.State.Turn.Step)
			}
			return
		}

		if response.State.Turn.Step != "area" {
			t.Errorf("step = %q, want area", response.State.Turn.Step)
		}
		if len(response.Events) == 0 {
			t.Error("move must produce an event")
		}
	})
}

// createRequestSeed1 与 README 6 同形（同一种子）：
// 该种子下先手为 p-3，且其第一次移动会掷出合计 7（回归用：需覆盖 JSON 往返后的 respond）。
const createRequestSeed1 = `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"create",
 "players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}],
 "ruleset":{"mode":"normal","abilities":true},"seed":1}}`

func TestHandle_ChoosePlaceRoundTrip(t *testing.T) {
	core := newCore(t)

	if response := handle(t, core, createRequestSeed1); !response.OK {
		t.Fatalf("create: %+v", response.Error)
	}
	start := handle(t, core, `{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"start"}}`)
	if !start.OK {
		t.Fatalf("start: %+v", start.Error)
	}
	turn := start.State.Turn.Player

	moved := handle(t, core, `{"protocol":1,"request_id":"r-3","game_id":"g-1","from":"`+turn+`","action":{"type":"move","mode":"dice"}}`)
	if !moved.OK {
		t.Fatalf("move: %+v", moved.Error)
	}
	if moved.Pending == nil || moved.Pending.Kind != proto.PromptChoosePlace {
		t.Fatalf("pending = %+v, want choose_place (seed 1 的第一次移动掷出 7)", moved.Pending)
	}

	// 回应的取值经过 JSON 编解码（与 Server / 前端一致），不得被误判为 INVALID_OPTION。
	option := moved.Pending.Options[1]
	raw, err := json.Marshal(option.Value)
	if err != nil {
		t.Fatalf("marshal option: %v", err)
	}
	request := `{"protocol":1,"request_id":"r-4","game_id":"g-1","from":"` + turn +
		`","action":{"type":"respond","prompt_id":"` + moved.Pending.PromptID + `","value":` + string(raw) + `}}`

	response := handle(t, core, request)
	if !response.OK {
		t.Fatalf("respond: %+v", response.Error)
	}
	if response.Pending != nil {
		t.Errorf("pending = %+v, want nil", response.Pending)
	}
	if response.State.Turn.Step != "area" {
		t.Errorf("step = %q, want area", response.State.Turn.Step)
	}
}

func TestHandle_Errors(t *testing.T) {
	core := newCore(t)

	t.Run("unknown_game", func(t *testing.T) {
		response := handle(t, core, `{"protocol":1,"request_id":"r-1","game_id":"g-x","action":{"type":"state"}}`)
		if response.OK || response.Error == nil || response.Error.Code != proto.CodeUnknownGame {
			t.Fatalf("response = %+v, want UNKNOWN_GAME", response)
		}
		if response.State != nil || response.Pending != nil || len(response.Views) != 0 {
			t.Errorf("失败响应必须给出空数据字段: %+v", response)
		}
	})

	t.Run("bad_request", func(t *testing.T) {
		response := handle(t, core, `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"nope"}}`)
		if response.Error == nil || response.Error.Code != proto.CodeBadRequest {
			t.Fatalf("response = %+v, want BAD_REQUEST", response)
		}
	})

	handle(t, core, createRequest)
	start := handle(t, core, `{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"start"}}`)
	turn := start.State.Turn.Player
	// 先手角色可能带回合开始能力窗；关掉它，后续用例的「移动步骤」前提才成立。
	if start.Pending != nil {
		declined := handle(t, core, `{"protocol":1,"request_id":"r-2b","game_id":"g-1","from":"`+turn+`","action":{"type":"pass","prompt_id":"`+start.Pending.PromptID+`"}}`)
		if !declined.OK {
			t.Fatalf("decline ability: %+v", declined.Error)
		}
	}

	t.Run("not_your_turn", func(t *testing.T) {
		other := "p-1"
		for _, p := range start.State.Players {
			if p.ID != turn {
				other = p.ID
			}
		}
		response := handle(t, core, `{"protocol":1,"request_id":"r-4","game_id":"g-1","from":"`+other+`","action":{"type":"move","mode":"dice"}}`)
		if response.Error == nil || response.Error.Code != proto.CodeNotYourTurn {
			t.Fatalf("response = %+v, want NOT_YOUR_TURN", response)
		}
	})

	t.Run("illegal_action_keeps_seq", func(t *testing.T) {
		before := handle(t, core, `{"protocol":1,"request_id":"r-5","game_id":"g-1","action":{"type":"state"}}`)
		// 在移动步骤里 pass 是非法的；失败请求不得改变状态（E-6）。
		failed := handle(t, core, `{"protocol":1,"request_id":"r-6","game_id":"g-1","from":"`+turn+`","action":{"type":"pass"}}`)
		if failed.Error == nil || failed.Error.Code != proto.CodeIllegalAction {
			t.Fatalf("response = %+v, want ILLEGAL_ACTION", failed)
		}
		after := handle(t, core, `{"protocol":1,"request_id":"r-7","game_id":"g-1","action":{"type":"state"}}`)
		if after.Seq != before.Seq {
			t.Errorf("seq = %d, want %d (失败请求不改变状态)", after.Seq, before.Seq)
		}
	})

	t.Run("state_is_read_only", func(t *testing.T) {
		before := handle(t, core, `{"protocol":1,"request_id":"r-8","game_id":"g-1","action":{"type":"state"}}`)
		after := handle(t, core, `{"protocol":1,"request_id":"r-9","game_id":"g-1","action":{"type":"state","viewer":"p-2","since_seq":0}}`)
		if after.Seq != before.Seq {
			t.Errorf("state 查询改变了 seq: %d → %d", before.Seq, after.Seq)
		}
		if len(after.Views) != 1 {
			t.Errorf("views = %d, want only the viewer", len(after.Views))
		}
	})
}

func TestHandle_GameFinished(t *testing.T) {
	memory := store.NewMemory()
	core := tourankicore.New(tourankicore.Options{Logger: zap.NewNop(), Store: memory})

	handle(t, core, createRequest)
	handle(t, core, `{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"start"}}`)

	game, err := memory.Load(context.Background(), "g-1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	game.Phase = "finished"
	if err := memory.Save(context.Background(), game); err != nil {
		t.Fatalf("Save: %v", err)
	}

	query := handle(t, core, `{"protocol":1,"request_id":"r-3","game_id":"g-1","action":{"type":"state"}}`)
	if !query.OK {
		t.Errorf("state 查询在 finished 后仍应合法: %+v", query.Error)
	}

	failed := handle(t, core, `{"protocol":1,"request_id":"r-4","game_id":"g-1","from":"p-1","action":{"type":"move","mode":"dice"}}`)
	if failed.Error == nil || failed.Error.Code != proto.CodeGameFinished {
		t.Errorf("response = %+v, want GAME_FINISHED", failed)
	}
}

func TestHandle_ConcurrentGames(t *testing.T) {
	core := newCore(t)
	const games = 4

	for i := 0; i < games; i++ {
		id := string(rune('a' + i))
		request := `{"protocol":1,"request_id":"r-1","game_id":"g-` + id + `","action":{"type":"create",
		 "players":[{"id":"p-1","name":"A","seat":0},{"id":"p-2","name":"B","seat":1},{"id":"p-3","name":"C","seat":2}],
		 "ruleset":{"mode":"basic"},"seed":7}}`
		if response := handle(t, core, request); !response.OK {
			t.Fatalf("create g-%s failed: %+v", id, response.Error)
		}
		start := `{"protocol":1,"request_id":"r-2","game_id":"g-` + id + `","action":{"type":"start"}}`
		if response := handle(t, core, start); !response.OK {
			t.Fatalf("start g-%s failed: %+v", id, response.Error)
		}
	}

	var wg sync.WaitGroup
	for i := 0; i < games; i++ {
		id := string(rune('a' + i))
		wg.Add(1)
		go func(gameID string) {
			defer wg.Done()
			for round := 0; round < 20; round++ {
				request := `{"protocol":1,"request_id":"q","game_id":"g-` + gameID + `","action":{"type":"state"}}`
				raw, err := core.Handle(context.Background(), []byte(request))
				if err != nil {
					t.Errorf("Handle g-%s: %v", gameID, err)
					return
				}
				var response proto.Response
				if err := json.Unmarshal(raw, &response); err != nil {
					t.Errorf("unmarshal: %v", err)
					return
				}
				if !response.OK || response.GameID != "g-"+gameID {
					t.Errorf("response for g-%s = %+v", gameID, response)
					return
				}
			}
		}(id)
	}
	wg.Wait()
}

// TestHandle_CreateWithoutRuleset 覆盖 ruleset 省略或为 null 的建局请求。
//
// 回归背景：create 曾在这里解引用空指针直接 panic（Core README 4.3 允许省略 ruleset，
// 字段各有默认值），修复后必须返回 ok:true 且 mode 归一为 basic。
func TestHandle_CreateWithoutRuleset(t *testing.T) {
	cases := []struct {
		name    string
		request string
	}{
		{
			name: "ruleset 省略",
			request: `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"create",
 "players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}],"seed":12345}}`,
		},
		{
			name: "ruleset 为 null",
			request: `{"protocol":1,"request_id":"r-1","game_id":"g-2","action":{"type":"create",
 "players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}],"ruleset":null,"seed":12345}}`,
		},
		{
			name: "ruleset 为空对象",
			request: `{"protocol":1,"request_id":"r-1","game_id":"g-3","action":{"type":"create",
 "players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}],"ruleset":{},"seed":12345}}`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			core := newCore(t)
			created := handle(t, core, testCase.request)
			if !created.OK {
				t.Fatalf("create failed: %+v", created.Error)
			}
			if created.State == nil || created.State.Mode != "basic" {
				t.Fatalf("mode = %+v, want basic（省略 ruleset 时的默认值）", created.State)
			}
			// 建局必须真的可用：紧接着 start 要能进入 running。
			started := handle(t, core, `{"protocol":1,"request_id":"r-2","game_id":"`+created.GameID+`","action":{"type":"start"}}`)
			if !started.OK {
				t.Fatalf("start failed: %+v", started.Error)
			}
			if started.State == nil || started.State.Phase != "running" {
				t.Fatalf("phase = %+v, want running", started.State)
			}
		})
	}
}
