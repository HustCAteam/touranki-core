// Package logtest 提供日志输出的检查工具：把日志捕获到内存，
// 并按“级别 + 消息 + 字段”断言输出内容。
package logtest

import (
	"reflect"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// Recorder 保存被捕获的日志条目，供断言使用。
type Recorder struct {
	logs *observer.ObservedLogs
}

// New 构造一个写入内存观察器的日志器；level 以下的日志会被丢弃。
func New(level zapcore.Level, opts ...zap.Option) (*zap.Logger, *Recorder) {
	core, logs := observer.New(level)
	return zap.New(core, opts...), &Recorder{logs: logs}
}

// Len 返回已捕获的日志条目数量。
func (r *Recorder) Len() int { return r.logs.Len() }

// Entries 返回已捕获的全部日志条目。
func (r *Recorder) Entries() []observer.LoggedEntry { return r.logs.All() }

// Messages 返回已捕获日志的消息列表（按捕获顺序）。
func (r *Recorder) Messages() []string {
	entries := r.logs.All()
	messages := make([]string, 0, len(entries))
	for _, entry := range entries {
		messages = append(messages, entry.Message)
	}
	return messages
}

// RequireCount 断言已捕获的日志条目总数为 want。
func (r *Recorder) RequireCount(t testing.TB, want int) {
	t.Helper()
	if got := r.logs.Len(); got != want {
		t.Fatalf("log count = %d, want %d; messages: %v", got, want, r.Messages())
	}
}

// RequireEntry 断言存在一条指定级别与消息的日志，并返回该条目。
func (r *Recorder) RequireEntry(t testing.TB, level zapcore.Level, msg string) observer.LoggedEntry {
	t.Helper()
	for _, entry := range r.logs.All() {
		if entry.Level == level && entry.Message == msg {
			return entry
		}
	}
	t.Fatalf("no log entry level=%s msg=%q; messages: %v", level, msg, r.Messages())
	return observer.LoggedEntry{}
}

// RequireField 断言某条消息的日志上存在期望的字段值。
// 注意：字段按 zap 内部存储的类型比较（int 会存为 int64）。
func (r *Recorder) RequireField(t testing.TB, msg, key string, want any) {
	t.Helper()
	for _, entry := range r.logs.All() {
		if entry.Message != msg {
			continue
		}
		fields := entry.ContextMap()
		got, ok := fields[key]
		if !ok {
			t.Fatalf("log %q has no field %q; fields: %v", msg, key, fields)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("log %q field %q = %#v, want %#v", msg, key, got, want)
		}
		return
	}
	t.Fatalf("no log entry msg=%q; messages: %v", msg, r.Messages())
}
