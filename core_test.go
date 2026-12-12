package tourankicore_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"go.uber.org/zap"

	tourankicore "touranki-core"
	"touranki-core/internal/model"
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

func handlePlayer(t *testing.T, core *tourankicore.Core, request string) proto.Response {
	t.Helper()
	raw, err := core.HandlePlayer(t.Context(), []byte(request))
	if err != nil {
		t.Fatal(err)
	}
	var response proto.Response
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatalf("decode HandlePlayer response: %v\n%s", err, raw)
	}
	return response
}

// settleStart 回应所有开局落位与回合开始询问，返回稳定的移动步骤状态。
func settleStart(t *testing.T, core *tourankicore.Core, response proto.Response) proto.Response {
	t.Helper()
	for i := 0; response.Pending != nil; i++ {
		if i > 16 {
			t.Fatalf("start prompts did not settle: %+v", response.Pending)
		}
		pending := response.Pending
		action := `{"type":"pass","prompt_id":"` + pending.PromptID + `"}`
		if !pending.AllowPass {
			if len(pending.Options) == 0 {
				t.Fatalf("pending has no option: %+v", pending)
			}
			value, err := json.Marshal(pending.Options[0].Value)
			if err != nil {
				t.Fatalf("marshal pending option: %v", err)
			}
			action = `{"type":"respond","prompt_id":"` + pending.PromptID + `","value":` + string(value) + `}`
		}
		response = handle(t, core, `{"protocol":1,"request_id":"settle-`+string(rune('a'+i))+`","game_id":"g-1","from":"`+pending.Player+`","action":`+action+`}`)
		if !response.OK {
			t.Fatalf("settle start prompt: %+v", response.Error)
		}
	}
	return response
}

// createRequest 是 docs/engine.md 的建局请求（seed 固定，便于复现）。
const createRequest = `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"create",
 "players":[{"id":"p-1","name":"A","seat":0},{"id":"p-2","name":"B","seat":1},{"id":"p-3","name":"C","seat":2}],
 "ruleset":{"mode":"normal","abilities":true},"seed":12345}}`

func TestHandlePlayer_RejectsServerOperations(t *testing.T) {
	core := newCore(t)
	reject := func(request string) {
		t.Helper()
		resp := handlePlayer(t, core, request)
		if resp.OK || resp.Error == nil || resp.Error.Code != proto.CodeBadRequest ||
			resp.State != nil || resp.Pending != nil || len(resp.Events) != 0 || len(resp.Views) != 0 {
			t.Fatalf("expected BAD_REQUEST without data for %s: %+v", request, resp)
		}
	}
	reject(createRequest)
	if resp := handle(t, core, createRequest); !resp.OK {
		t.Fatalf("create after rejection: %+v", resp.Error)
	}
	for _, kind := range []string{"start", "abort", "state"} {
		reject(`{"protocol":1,"request_id":"r","game_id":"g-1","from":"p-1","action":{"type":"` + kind + `"}}`)
	}
	if resp := handle(t, core, `{"protocol":1,"request_id":"r","game_id":"g-1","action":{"type":"start"}}`); !resp.OK {
		t.Fatalf("start after rejection: %+v", resp.Error)
	}
	reject(`{"protocol":1,"request_id":"r","game_id":"g-1","from":"p-1","action":{"type":"state","viewer":"p-2"}}`)
}

func TestHandlePlayer_ProjectionAndCursor(t *testing.T) {
	f := newLegalFixture(t)
	game := f.patch(t, func(g *model.Game) {
		settle(g)
		// 两次投掷保证有多条同版本事件，不能只回一条。
		g.Players[0].Equipment = []string{model.CardPendulum}
	})
	before := f.raw(t)
	const move = `{"protocol":1,"request_id":"move","game_id":"g-legal","from":"p-1","action":{"type":"move","mode":"dice"`
	for _, field := range []string{
		`"viewer":"p-2"`, `"viewer":""`, `"viewer":null`, `"VIEWER":"p-2"`,
		`"since_seq":-1`, `"since_seq":0`, `"since_seq":null`, `"since_\u0073eq":100`,
	} {
		resp := handlePlayer(t, f.core, move+`,`+field+`}}`)
		if resp.OK || resp.Error == nil || resp.Error.Code != proto.CodeBadRequest ||
			resp.State != nil || resp.Pending != nil || len(resp.Views) != 0 || len(resp.Events) != 0 {
			t.Fatalf("%s: expected BAD_REQUEST without data, got %+v", field, resp)
		}
		if before != f.raw(t) {
			t.Fatalf("%s: rejected request changed game", field)
		}
	}

	resp := handlePlayer(t, f.core, move+`}}`)
	if !resp.OK || resp.RequestID != "move" || resp.GameID != game.ID || resp.Seq != game.Seq+1 || len(resp.Views) != len(game.Players) {
		t.Fatalf("move: %+v", resp)
	}
	history := handle(t, f.core, `{"protocol":1,"request_id":"sync","game_id":"g-legal","action":{"type":"state"}}`)
	if !history.OK || len(game.Events) == 0 || len(history.Events) < len(game.Events)+2 {
		t.Fatalf("missing history or same-sequence events: %+v", history)
	}
	if want := history.Events[len(game.Events):]; !reflect.DeepEqual(resp.Events, want) {
		t.Fatalf("move events = %+v, want %+v", resp.Events, want)
	}
	for _, event := range resp.Events {
		if event.Seq != resp.Seq {
			t.Fatalf("move seq %d included event %+v", resp.Seq, event)
		}
	}
	synced := handle(t, f.core, fmt.Sprintf(`{"protocol":1,"request_id":"sync","game_id":"g-legal","action":{"type":"state","viewer":"p-2","since_seq":%d}}`, resp.Seq))
	if !synced.OK || len(synced.Views) != 1 || synced.Views["p-2"].Private.RoleCard == nil || len(synced.Events) != 0 {
		t.Fatalf("trusted viewer and cursor: %+v", synced)
	}
}

func TestValidateRulesetAndCreate(t *testing.T) {
	if err := tourankicore.ValidateRuleset(nil); err != nil {
		t.Fatalf("omitted ruleset: %v", err)
	}
	for _, tc := range []struct {
		raw  string
		mode string // 空表示必须拒绝。
	}{
		{`null`, "basic"}, {`{}`, "basic"}, {`{"mode":""}`, "basic"},
		{`{"mode":"basic","abilities":true}`, "basic"},
		{`{"mode":"normal","abilities":true,"extension":{"values":[null,1]}}`, "normal"},
		{`{"mode":"hard","no_deck_refill":true,"short_time":false}`, "hard"},
		{`{"mode":"lunatic","hime_kome_adjust":true,"reveal_condition":false}`, "lunatic"},
		{`[]`, ""}, {`true`, ""}, {`{"mode":"invalid"}`, ""}, {`{"mode":1}`, ""},
		{`{"mode":null}`, ""}, {`{"abilities":null}`, ""}, {`{"abilities":"true"}`, ""},
		{`{"reveal_condition":1}`, ""}, {`{"short_time":null}`, ""},
		{`{"no_deck_refill":[]}`, ""}, {`{"hime_kome_adjust":{}}`, ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			err := tourankicore.ValidateRuleset(json.RawMessage(tc.raw))
			resp := handle(t, newCore(t), `{"protocol":1,"request_id":"r","game_id":"g","action":{"type":"create","players":[{"id":"a"},{"id":"b"},{"id":"c"}],"seed":0,"ruleset":`+tc.raw+`}}`)
			if tc.mode == "" {
				if err == nil || resp.OK || resp.Error == nil || resp.Error.Code != proto.CodeBadRequest {
					t.Fatalf("wanted invalid ruleset: validation=%v create=%+v", err, resp)
				}
			} else if err != nil || !resp.OK || resp.State == nil || resp.State.Mode != tc.mode {
				t.Fatalf("wanted mode %s: validation=%v create=%+v", tc.mode, err, resp)
			}
		})
	}
}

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
		started := handle(t, core, `{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"start"}}`)
		if !started.OK {
			t.Fatalf("start failed: %+v", started.Error)
		}
		if started.Seq != 1 {
			t.Errorf("initial start seq = %d, want 1", started.Seq)
		}
		if len(started.Events) == 0 || started.Events[0].Type != "game_started" {
			t.Errorf("events = %+v, want game_started first", started.Events)
		}

		response := settleStart(t, core, started)
		if response.State == nil || response.State.Phase != "running" {
			t.Fatalf("state = %+v, want phase running", response.State)
		}
		turnPlayer = response.State.Turn.Player
		if response.State.Turn.Step != "move" {
			t.Errorf("step = %q, want move", response.State.Turn.Step)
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

// TestHandle_ChoosePlaceRoundTrip 验证开局合计 7 的地点选择可以经过 JSON 编解码后提交。
func TestHandle_ChoosePlaceRoundTrip(t *testing.T) {
	core := newCore(t)
	if response := handle(t, core, createRequest); !response.OK {
		t.Fatalf("create: %+v", response.Error)
	}
	started := handle(t, core, `{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"start"}}`)
	if !started.OK {
		t.Fatalf("start: %+v", started.Error)
	}
	if started.Pending == nil || started.Pending.Kind != proto.PromptChoosePlace {
		t.Fatalf("pending = %+v, want opening choose_place", started.Pending)
	}

	pending := started.Pending
	raw, err := json.Marshal(pending.Options[1].Value)
	if err != nil {
		t.Fatalf("marshal option: %v", err)
	}
	request := `{"protocol":1,"request_id":"r-3","game_id":"g-1","from":"` + pending.Player +
		`","action":{"type":"respond","prompt_id":"` + pending.PromptID + `","value":` + string(raw) + `}}`
	response := handle(t, core, request)
	if !response.OK {
		t.Fatalf("respond: %+v", response.Error)
	}

	response = settleStart(t, core, response)
	if response.State.Turn.Step != "move" {
		t.Errorf("step = %q, want move", response.State.Turn.Step)
	}
}

func TestDeleteGame(t *testing.T) {
	core := newCore(t)
	if response := handle(t, core, createRequest); !response.OK {
		t.Fatalf("create: %+v", response.Error)
	}
	for i := range 2 {
		if err := core.DeleteGame(t.Context(), "g-1"); err != nil {
			t.Fatalf("DeleteGame #%d: %v", i+1, err)
		}
	}
	response := handle(t, core, `{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"state"}}`)
	if response.OK || response.Error == nil || response.Error.Code != proto.CodeUnknownGame {
		t.Fatalf("state after DeleteGame = %+v, want UNKNOWN_GAME", response)
	}
	if response := handle(t, core, createRequest); !response.OK {
		t.Fatalf("recreate after DeleteGame: %+v", response.Error)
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
	start = settleStart(t, core, start)
	turn := start.State.Turn.Player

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
// 回归背景：create 曾在这里解引用空指针直接 panic（docs/engine.md 允许省略 ruleset，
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
