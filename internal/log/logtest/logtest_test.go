package logtest_test

import (
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"touranki-core/internal/log/logtest"
)

func TestRecorder_CapturesEntries(t *testing.T) {
	logger, recorder := logtest.New(zapcore.DebugLevel)
	logger.Named("engine").Info("resolved", zap.String("game_id", "g-1"), zap.Int("effects", 3))
	logger.Debug("detail")
	logger.Warn("careful")

	recorder.RequireCount(t, 3)
	entry := recorder.RequireEntry(t, zapcore.InfoLevel, "resolved")
	if entry.LoggerName != "engine" {
		t.Errorf("logger name = %q, want engine", entry.LoggerName)
	}
	recorder.RequireField(t, "resolved", "game_id", "g-1")
	// zap 把 int 存成 int64。
	recorder.RequireField(t, "resolved", "effects", int64(3))

	want := []string{"resolved", "detail", "careful"}
	got := recorder.Messages()
	if len(got) != len(want) {
		t.Fatalf("messages = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("messages[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if len(recorder.Entries()) != 3 {
		t.Errorf("entries = %d, want 3", len(recorder.Entries()))
	}
}

func TestRecorder_LevelFilter(t *testing.T) {
	logger, recorder := logtest.New(zapcore.WarnLevel)
	logger.Debug("debug")
	logger.Info("info")
	logger.Warn("warn")
	logger.Error("error")

	recorder.RequireCount(t, 2)
	recorder.RequireEntry(t, zapcore.WarnLevel, "warn")
	recorder.RequireEntry(t, zapcore.ErrorLevel, "error")

	for _, message := range recorder.Messages() {
		if message == "debug" || message == "info" {
			t.Errorf("message %q must be filtered out at warn level", message)
		}
	}
}
