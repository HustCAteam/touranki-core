package log_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"touranki-core/internal/log"
	"touranki-core/internal/log/logtest"
)

func TestParseLevel(t *testing.T) {
	tests := []struct {
		in      string
		want    zapcore.Level
		wantErr bool
	}{
		{in: "", want: zapcore.InfoLevel},
		{in: "debug", want: zapcore.DebugLevel},
		{in: "INFO", want: zapcore.InfoLevel},
		{in: "warn", want: zapcore.WarnLevel},
		{in: "error", want: zapcore.ErrorLevel},
		{in: "trace", wantErr: true},
	}

	for _, tt := range tests {
		got, err := log.ParseLevel(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseLevel(%q): expected error, got %v", tt.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseLevel(%q): unexpected error: %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestNewInvalidConfig(t *testing.T) {
	if _, err := log.New(log.Config{Level: "trace"}); err == nil {
		t.Error("New with invalid level: expected error")
	}
	if _, err := log.New(log.Config{Format: "yaml"}); err == nil {
		t.Error("New with invalid format: expected error")
	}
}

func TestDefault(t *testing.T) {
	if logger := log.Default(); logger == nil {
		t.Fatal("Default() returned nil")
	}
}

func TestMustPanicsOnInvalidConfig(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Must with invalid level: expected panic")
		}
	}()
	log.Must(log.Config{Level: "trace"})
}

func TestJSONOutput(t *testing.T) {
	var buf bytes.Buffer
	logger, err := log.New(log.Config{
		Level:  "debug",
		Format: log.FormatJSON,
		Output: &buf,
		Fields: []zap.Field{zap.String("service", "touranki-core")},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	logger.With(zap.String("game_id", "g-1")).Info("moved", zap.Int("slot", 2))

	entry := decodeJSONEntry(t, buf.String())
	wants := map[string]any{
		"level":   "info",
		"msg":     "moved",
		"service": "touranki-core",
		"game_id": "g-1",
		"slot":    float64(2),
	}
	for key, want := range wants {
		if got := entry[key]; got != want {
			t.Errorf("field %q = %v, want %v", key, got, want)
		}
	}
	for _, key := range []string{"ts", "caller"} {
		if _, ok := entry[key]; !ok {
			t.Errorf("field %q missing", key)
		}
	}
}

func TestConsoleOutput(t *testing.T) {
	var buf bytes.Buffer
	logger, err := log.New(log.Config{
		Level:       "debug",
		Format:      log.FormatConsole,
		Development: true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	logger.Debug("state advanced", zap.String("game_id", "g-1"))

	line := buf.String()
	for _, want := range []string{"DEBUG", "state advanced", "g-1"} {
		if !strings.Contains(line, want) {
			t.Errorf("console output %q does not contain %q", line, want)
		}
	}
}

func TestLevelFilter(t *testing.T) {
	var buf bytes.Buffer
	logger, err := log.New(log.Config{Level: "warn", Output: &buf})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	logger.Debug("debug line")
	logger.Info("info line")
	logger.Warn("warn line")

	lines := nonEmptyLines(buf.String())
	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want 1: %q", len(lines), lines)
	}
	if !strings.Contains(lines[0], "warn line") {
		t.Errorf("only warn level should be emitted, got %q", lines[0])
	}
}

func TestRecorder(t *testing.T) {
	logger, rec := logtest.New(zapcore.DebugLevel)
	logger.Named("engine").Info("resolved", zap.String("game_id", "g-1"), zap.Int("effects", 3))
	logger.Debug("verbose")

	rec.RequireCount(t, 2)

	entry := rec.RequireEntry(t, zapcore.InfoLevel, "resolved")
	if entry.LoggerName != "engine" {
		t.Errorf("logger name = %q, want engine", entry.LoggerName)
	}
	rec.RequireField(t, "resolved", "game_id", "g-1")
	rec.RequireField(t, "resolved", "effects", int64(3))
}

func TestRecorderLevelFilter(t *testing.T) {
	logger, rec := logtest.New(zapcore.WarnLevel)
	logger.Info("dropped")
	logger.Warn("kept")

	rec.RequireCount(t, 1)
	rec.RequireEntry(t, zapcore.WarnLevel, "kept")
}

// decodeJSONEntry 解析输出中的第一行 JSON 日志。
func decodeJSONEntry(t *testing.T, out string) map[string]any {
	t.Helper()
	lines := nonEmptyLines(out)
	if len(lines) == 0 {
		t.Fatal("no log output")
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("decode log line %q: %v", lines[0], err)
	}
	return entry
}

// nonEmptyLines 拆分输出中的非空行。
func nonEmptyLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
