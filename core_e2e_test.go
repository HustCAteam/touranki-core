package tourankicore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/zap"

	tourankicore "touranki-core"
)

// scenarioDir 是端到端剧本输入目录。
const scenarioDir = "test/scenarios"

// TestScenarioDeterminism 验证确定性（P-1）：同一个剧本用三个**全新**的 Core 实例回放，逐行输出必须完全一致。
//
// 这是计划书里的 S26 场景：确定性不依赖归档文件，而靠「同输入 ⇒ 同输出」直接证明。
func TestScenarioDeterminism(t *testing.T) {
	inputs, err := filepath.Glob(filepath.Join(scenarioDir, "*.in.jsonl"))
	if err != nil {
		t.Fatalf("glob scenarios: %v", err)
	}
	if len(inputs) == 0 {
		t.Fatalf("no scenarios found in %s", scenarioDir)
	}

	for _, inputPath := range inputs {
		name := filepath.Base(strings.TrimSuffix(inputPath, ".in.jsonl"))
		t.Run(name, func(t *testing.T) {
			requests := readLines(t, inputPath)

			first := replayAll(t, requests)
			for round := 2; round <= 3; round++ {
				again := replayAll(t, requests)
				for i := range first {
					if first[i] != again[i] {
						t.Fatalf("第 %d 轮 line %d 输出不一致（同输入必须同输出）\n第一次: %s\n第%d次: %s",
							round, i+1, first[i], round, again[i])
					}
				}
			}
		})
	}
}

// replayAll 用全新的 Core 实例回放全部请求，返回逐行响应。
func replayAll(t *testing.T, requests []string) []string {
	t.Helper()
	core := tourankicore.New(tourankicore.Options{Logger: zap.NewNop()})

	responses := make([]string, 0, len(requests))
	for i, request := range requests {
		response, err := core.Handle(context.Background(), []byte(request))
		if err != nil {
			t.Fatalf("line %d: Handle: %v", i+1, err)
		}
		responses = append(responses, compact(response))
	}
	return responses
}

// readLines 读取文件并按行去空白与空行。
func readLines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	lines := make([]string, 0, 8)
	for _, line := range strings.Split(string(raw), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

// compact 压缩 JSON 便于打印。
func compact(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}
