package tourankicore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"go.uber.org/zap"

	tourankicore "touranki-core"
)

// scenarioDir 是端到端剧本目录（输入 .in.jsonl 与期望输出 .out.jsonl 成对存放）。
const scenarioDir = "test/scenarios"

// TestScenarios 遍历 test/scenarios/ 下的全部剧本，逐行回放并结构化对照期望输出。
//
// 约定（见 test/README.md）：
//   - 每个 `<id>_<name>.in.jsonl` 必须有同名的 `.out.jsonl`，行数一致、一一对应；
//   - 输入每条请求一行，`create` 必须显式带 `seed`（保证可复现，P-1）；
//   - 对照用结构化 DeepEqual（规避字段顺序 / 空格差异），不一致时打印首个差异路径；
//   - `.out.jsonl` 必须经过人工核对语义后才允许固化（禁止把 bug 输出固化为「正确答案」）。
func TestScenarios(t *testing.T) {
	inputs, err := filepath.Glob(filepath.Join(scenarioDir, "*.in.jsonl"))
	if err != nil {
		t.Fatalf("glob scenarios: %v", err)
	}
	if len(inputs) == 0 {
		t.Fatalf("no scenarios found in %s", scenarioDir)
	}

	for _, inputPath := range inputs {
		outputPath := strings.TrimSuffix(inputPath, ".in.jsonl") + ".out.jsonl"
		name := filepath.Base(strings.TrimSuffix(inputPath, ".in.jsonl"))
		t.Run(name, func(t *testing.T) {
			runScenario(t, inputPath, outputPath)
		})
	}
}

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

// runScenario 回放单个剧本：同一个 Core 实例按行处理输入，并逐行对照期望输出。
func runScenario(t *testing.T, inputPath, outputPath string) {
	t.Helper()

	requests := readLines(t, inputPath)
	expected := readLines(t, outputPath)
	if len(requests) != len(expected) {
		t.Fatalf("%s: 请求 %d 行，期望输出 %d 行（必须一一对应）",
			inputPath, len(requests), len(expected))
	}

	core := tourankicore.New(tourankicore.Options{Logger: zap.NewNop()})
	for i, request := range requests {
		response, err := core.Handle(context.Background(), []byte(request))
		if err != nil {
			t.Fatalf("line %d: Handle: %v\n请求: %s", i+1, err, request)
		}

		var got, want any
		if err := json.Unmarshal(response, &got); err != nil {
			t.Fatalf("line %d: unmarshal response: %v", i+1, err)
		}
		if err := json.Unmarshal([]byte(expected[i]), &want); err != nil {
			t.Fatalf("line %d: unmarshal expected: %v\n期望: %s", i+1, err, expected[i])
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("line %d 响应不一致（首个差异：%s）\n请求: %s\n实际: %s\n期望: %s",
				i+1, firstDiffPath(got, want), request, compact(response), expected[i])
			return
		}
	}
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

// firstDiffPath 返回两个 JSON 值的首个差异路径（如 `views.p-1.private.role_card.hp`）。
func firstDiffPath(got, want any) string {
	if diff, found := diffValue(got, want, ""); found {
		return diff
	}
	return "(no diff)"
}

// diffValue 递归比较两个解码后的 JSON 值，返回首个差异的路径。
func diffValue(got, want any, path string) (string, bool) {
	switch wantValue := want.(type) {
	case map[string]any:
		gotValue, ok := got.(map[string]any)
		if !ok {
			return path + " (类型不同)", true
		}
		for _, key := range sortedKeys(wantValue) {
			if diff, found := diffValue(gotValue[key], wantValue[key], childPath(path, key)); found {
				return diff, true
			}
		}
		for _, key := range sortedKeys(gotValue) {
			if _, exists := wantValue[key]; !exists {
				return childPath(path, key) + " (多出字段)", true
			}
		}
	case []any:
		gotValue, ok := got.([]any)
		if !ok {
			return path + " (类型不同)", true
		}
		if len(gotValue) != len(wantValue) {
			return fmt.Sprintf("%s (长度 %d != %d)", path, len(gotValue), len(wantValue)), true
		}
		for i := range wantValue {
			if diff, found := diffValue(gotValue[i], wantValue[i], fmt.Sprintf("%s[%d]", path, i)); found {
				return diff, true
			}
		}
	default:
		if !reflect.DeepEqual(got, want) {
			return fmt.Sprintf("%s (实际 %v != 期望 %v)", path, got, want), true
		}
	}
	return "", false
}

// childPath 拼接一层键路径。
func childPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// sortedKeys 返回 map 的键（排序，保证差异路径稳定，R-5）。
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// compact 压缩 JSON 便于打印。
func compact(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}
