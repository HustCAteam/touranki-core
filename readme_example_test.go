package tourankicore_test

import (
	"os"
	"strings"
	"testing"

	"touranki-core/internal/proto"
)

// TestReadmeExampleSession 把 README §6.1 的 JSONL 会话块当作回归用例逐行回放。
//
// 目的：文档里的示例会话必须**真的能跑**，并且它声明的 seq 与 pending 行为不能悄悄失真。
// 约定：README 中唯一的 ```jsonl 代码块就是这段可复现会话（§6.1）。
func TestReadmeExampleSession(t *testing.T) {
	session := readmeSession(t)
	if len(session) < 9 {
		t.Fatalf("README 示例会话只有 %d 行，期望完整的建局 → 移动 → 命莲寺抽牌与交付链", len(session))
	}

	core := newCore(t)
	responses := make([]proto.Response, 0, len(session))
	for i, line := range session {
		response := handle(t, core, line)
		if !response.OK {
			t.Fatalf("第 %d 行响应失败: %+v\n请求: %s", i+1, response.Error, line)
		}
		responses = append(responses, response)
	}

	// seq 序列：create 0 → start 1（开局落位与 turn_started 共享）→ state 不变 → move 2 →
	// respond 3 → area 抽牌 4 → 选择收卡者 5 → 收卡者回应 6 → state 不变。
	wantSeq := []int64{0, 1, 1, 2, 3, 4, 5, 6, 6}
	for i, want := range wantSeq {
		if got := responses[i].Seq; got != want {
			t.Errorf("第 %d 行 seq = %d, want %d", i+1, got, want)
		}
	}

	// 掷出 7 → choose_place；开局落位后玩家一定有位置，所以选项排除自己当前所在的场所（5 个）。
	if pending := responses[3].Pending; pending == nil || pending.Kind != proto.PromptChoosePlace {
		t.Fatalf("第 4 行 pending = %+v, want choose_place", pending)
	} else if len(pending.Options) != 5 {
		t.Errorf("choose_place 选项数 = %d, want 5（排除当前场所）", len(pending.Options))
	}

	// 命莲寺先把卡放进抽卡者的私有手牌，再由抽卡者选择收卡者。
	drawPending := responses[5].Pending
	if drawPending == nil || drawPending.Kind != proto.PromptChoosePlayer {
		t.Fatalf("第 6 行 pending = %+v, want choose_player", drawPending)
	}
	if drawPending.Player != "p-3" {
		t.Errorf("第 6 行 pending.player = %q, want p-3", drawPending.Player)
	}
	if drawPending.PrivateInfo == nil || drawPending.PrivateInfo.Card == nil || drawPending.PrivateInfo.Card.ID != "kleinji_d2" {
		t.Errorf("第 6 行 private_info = %+v, want card kleinji_d2", drawPending.PrivateInfo)
	}

	resolvePending := responses[6].Pending
	if resolvePending == nil || resolvePending.Kind != proto.PromptKleinResolve {
		t.Fatalf("第 7 行 pending = %+v, want klein_resolve", resolvePending)
	}
	if resolvePending.Player != "p-1" {
		t.Errorf("第 7 行 pending.player = %q, want p-1", resolvePending.Player)
	}
	if resolvePending.PrivateInfo == nil || resolvePending.PrivateInfo.Card == nil || resolvePending.PrivateInfo.Card.ID != "kleinji_d2" {
		t.Errorf("第 7 行 private_info = %+v, want card kleinji_d2", resolvePending.PrivateInfo)
	}

	// 增量查询：只返回 seq > 3 的事件。
	for _, event := range responses[8].Events {
		if event.Seq <= 3 {
			t.Errorf("since_seq=3 时返回了 seq=%d 的事件", event.Seq)
		}
	}
	if len(responses[8].Events) == 0 {
		t.Error("since_seq=3 时应当返回 seq 4、5、6 的事件")
	}

	// 请求 id 顺序与 README 中一致，保证文档与用例指向同一段会话。
	wantIDs := []string{"r-1", "r-2", "r-3", "r-4", "r-5", "r-6", "r-7", "r-8", "r-9"}
	for i, want := range wantIDs {
		if got := responses[i].RequestID; got != want {
			t.Errorf("第 %d 行 request_id = %q, want %q", i+1, got, want)
		}
	}
}

// readmeSession 抽取 README.md 中唯一的 jsonl 代码块（§6.1 的可复现会话）。
func readmeSession(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}

	lines := strings.Split(string(raw), "\n")
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```jsonl") {
			start = i + 1
			break
		}
	}
	if start < 0 {
		t.Fatal("README.md 中没有 jsonl 代码块（§6.1 的可复现会话）")
	}

	session := make([]string, 0, 8)
	for _, line := range lines[start:] {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			return session
		}
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			session = append(session, trimmed)
		}
	}
	t.Fatal("README.md 的 jsonl 代码块没有闭合")
	return nil
}
