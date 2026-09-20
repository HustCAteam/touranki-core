package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// session 是覆盖建局 → 开始 → 查询 → 移动的最小会话（seed 固定，便于断言）。
//
// 注意事项：seed 55 下先手为 p-3，且其第一次移动掷出合计 7（需要选择目的地）；换种子会换先手与落位。
//
// 注意事项：CLI 是逐行处理的，因此每条请求必须写在同一行里。
const session = `{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"create","players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}],"ruleset":{"mode":"normal","abilities":true},"seed":55}}
{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"start"}}
{"protocol":1,"request_id":"r-3","game_id":"g-1","action":{"type":"state","viewer":"p-2"}}
{"protocol":1,"request_id":"r-4","game_id":"g-1","from":"p-3","action":{"type":"move","mode":"dice"}}
`

// responseLine 是 CLI 输出里的一行响应。
type responseLine struct {
	Protocol  int             `json:"protocol"`
	RequestID string          `json:"request_id"`
	GameID    string          `json:"game_id"`
	Seq       int64           `json:"seq"`
	OK        bool            `json:"ok"`
	Error     json.RawMessage `json:"error"`
	State     struct {
		Phase string `json:"phase"`
		Turn  struct {
			Player string `json:"player"`
			Step   string `json:"step"`
		} `json:"turn"`
		Players []struct {
			ID   string `json:"id"`
			Role *struct {
				ID string `json:"id"`
			} `json:"role"`
		} `json:"players"`
	} `json:"state"`
	Pending *struct {
		Kind   string `json:"kind"`
		Player string `json:"player"`
	} `json:"pending"`
}

// runLines 执行一次 CLI 会话并解析每一行响应。
func runLines(t *testing.T, input string, args ...string) ([]responseLine, string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, strings.NewReader(input), &stdout, &stderr)

	lines := make([]responseLine, 0, 4)
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var response responseLine
		if err := json.Unmarshal([]byte(line), &response); err != nil {
			t.Fatalf("unmarshal response line %q: %v", line, err)
		}
		lines = append(lines, response)
	}
	return lines, stderr.String(), code
}

func TestRun_Session(t *testing.T) {
	lines, stderr, code := runLines(t, session)

	if code != exitOK {
		t.Fatalf("exit code = %d, want %d (stderr: %s)", code, exitOK, stderr)
	}
	if len(lines) != 4 {
		t.Fatalf("responses = %d, want 4", len(lines))
	}

	for i, response := range lines {
		if !response.OK {
			t.Fatalf("line %d: ok = false, error = %s", i+1, response.Error)
		}
		if response.Protocol != 1 || response.GameID != "g-1" {
			t.Errorf("line %d: envelope = %+v", i+1, response)
		}
	}

	if lines[0].Seq != 0 || lines[0].State.Phase != "waiting" {
		t.Errorf("create: seq = %d, phase = %q, want 0 / waiting", lines[0].Seq, lines[0].State.Phase)
	}
	if lines[1].Seq != 1 || lines[1].State.Turn.Step != "move" {
		t.Errorf("start: seq = %d, step = %q, want 1 / move", lines[1].Seq, lines[1].State.Turn.Step)
	}
	// state 查询不改变版本号。
	if lines[2].Seq != lines[1].Seq {
		t.Errorf("state query changed seq: %d → %d", lines[1].Seq, lines[2].Seq)
	}
	// seed 55 的第一次移动掷出合计 7 → 需要选择目的地。
	if lines[3].Pending == nil || lines[3].Pending.Kind != "choose_place" {
		t.Errorf("move: pending = %+v, want choose_place", lines[3].Pending)
	}
	if lines[3].Pending != nil && lines[3].Pending.Player != lines[1].State.Turn.Player {
		t.Errorf("pending player = %q, want the turn player %q", lines[3].Pending.Player, lines[1].State.Turn.Player)
	}
}

func TestRun_SkipsBlankLinesAndReportsBadRequest(t *testing.T) {
	input := "\n{\"protocol\":1,\"request_id\":\"r-1\",\"game_id\":\"g-1\",\"action\":{\"type\":\"state\"}}\n\n"
	lines, _, code := runLines(t, input)

	if code != exitOK {
		t.Fatalf("exit code = %d, want %d", code, exitOK)
	}
	if len(lines) != 1 {
		t.Fatalf("responses = %d, want 1 (空行必须跳过)", len(lines))
	}
	if lines[0].OK || !strings.Contains(string(lines[0].Error), "UNKNOWN_GAME") {
		t.Errorf("response = %+v, want ok=false with UNKNOWN_GAME", lines[0])
	}

	bad, _, code := runLines(t, "{not json}\n")
	if code != exitOK {
		t.Fatalf("bad json exit code = %d, want %d (协议错误仍是正常响应)", code, exitOK)
	}
	if len(bad) != 1 || bad[0].OK {
		t.Fatalf("bad json response = %+v, want a single failure response", bad)
	}
	if !strings.Contains(string(bad[0].Error), "BAD_REQUEST") {
		t.Errorf("bad json error = %s, want BAD_REQUEST", bad[0].Error)
	}
}

func TestRun_DebugFlagExposesTruth(t *testing.T) {
	debugLines, stderr, code := runLines(t, session, "--debug")
	if code != exitOK {
		t.Fatalf("exit code = %d, want %d (stderr: %s)", code, exitOK, stderr)
	}
	if debugLines[1].State.Phase != "running" {
		t.Fatalf("start phase = %q, want running", debugLines[1].State.Phase)
	}

	plainLines, _, _ := runLines(t, session)

	// 默认不发未公开玩家的角色；--debug 输出真值（仅本地调试，P-6）。
	if plain := rolesExposed(plainLines[1]); plain != 0 {
		t.Errorf("默认模式公开了 %d 名未公开玩家的角色，want 0", plain)
	}
	if exposed := rolesExposed(debugLines[1]); exposed != 3 {
		t.Errorf("debug 模式公开了 %d 名玩家的角色，want 3", exposed)
	}
}

// rolesExposed 统计公开状态里带角色信息的玩家数。
func rolesExposed(response responseLine) int {
	count := 0
	for _, p := range response.State.Players {
		if p.Role != nil {
			count++
		}
	}
	return count
}

func TestRun_UsageErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--nope"}, strings.NewReader(""), &stdout, &stderr); code != exitUsage {
		t.Errorf("unknown flag exit code = %d, want %d", code, exitUsage)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"--level", "trace"}, strings.NewReader(""), &stdout, &stderr); code != exitUsage {
		t.Errorf("bad level exit code = %d, want %d", code, exitUsage)
	}
	if stderr.Len() == 0 {
		t.Error("bad level must report to stderr")
	}
}

func TestRun_WriteFailure(t *testing.T) {
	var stderr bytes.Buffer
	code := run(nil, strings.NewReader(session), failWriter{}, &stderr)

	if code != exitFail {
		t.Fatalf("exit code = %d, want %d", code, exitFail)
	}
	if !strings.Contains(stderr.String(), "boom") {
		t.Errorf("stderr = %q, want a write error report", stderr.String())
	}
}

// failWriter 总是在写入时失败，用于覆盖 CLI 的错误路径。
type failWriter struct{}

// Write 实现 io.Writer：永远返回错误。
func (failWriter) Write([]byte) (int, error) {
	return 0, errors.New("boom")
}
