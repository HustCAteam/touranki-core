// Package log 统一封装项目使用的 zap 日志器。
//
// 它只负责“构造与配置”：解析级别与格式、拼装 zapcore、提供兜底默认值。
// 业务代码直接使用返回的 *zap.Logger，不再自定义日志接口。
package log

import (
	"fmt"
	"io"
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// 支持的输出格式。
const (
	FormatJSON    = "json"
	FormatConsole = "console"
)

// Config 描述日志器的构造参数。
type Config struct {
	Level       string      // 级别：debug / info / warn / error，空值取 info
	Format      string      // 格式：json / console，空值取 json
	Development bool        // 开发模式：使用开发编码配置，warn 及以上带堆栈
	Output      io.Writer   // 输出目标，空值取 os.Stderr
	Fields      []zap.Field // 固定附加到每条日志的字段（如 service、version）
}

// New 按配置构造日志器。
func New(cfg Config) (*zap.Logger, error) {
	level, err := ParseLevel(cfg.Level)
	if err != nil {
		return nil, err
	}

	encoder, err := newEncoder(cfg)
	if err != nil {
		return nil, err
	}

	out := cfg.Output
	if out == nil {
		out = os.Stderr
	}

	opts := []zap.Option{zap.AddCaller()}
	if cfg.Development {
		opts = append(opts, zap.AddStacktrace(zapcore.WarnLevel))
	} else {
		opts = append(opts, zap.AddStacktrace(zapcore.ErrorLevel))
	}
	if len(cfg.Fields) > 0 {
		opts = append(opts, zap.Fields(cfg.Fields...))
	}

	return zap.New(zapcore.NewCore(encoder, zapcore.AddSync(out), level), opts...), nil
}

// Default 返回兜底日志器：info 级别、json 格式、输出到 stderr。
func Default() *zap.Logger {
	logger, err := New(Config{})
	if err != nil {
		return zap.NewNop()
	}
	return logger
}

// Must 与 New 相同，但构造失败时 panic；适合 main 等配置确定正确的场景。
func Must(cfg Config) *zap.Logger {
	logger, err := New(cfg)
	if err != nil {
		panic(err)
	}
	return logger
}

// ParseLevel 解析级别文本，空字符串按 info 处理。
func ParseLevel(s string) (zapcore.Level, error) {
	if s == "" {
		return zapcore.InfoLevel, nil
	}
	var level zapcore.Level
	if err := level.UnmarshalText([]byte(s)); err != nil {
		return 0, fmt.Errorf("log: invalid level %q: %w", s, err)
	}
	return level, nil
}

// newEncoder 依据配置选择编码器，时间统一为 ISO8601 便于阅读与检查。
func newEncoder(cfg Config) (zapcore.Encoder, error) {
	var encoderConfig zapcore.EncoderConfig
	if cfg.Development {
		encoderConfig = zap.NewDevelopmentEncoderConfig()
	} else {
		encoderConfig = zap.NewProductionEncoderConfig()
	}
	encoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder

	switch cfg.Format {
	case "", FormatJSON:
		return zapcore.NewJSONEncoder(encoderConfig), nil
	case FormatConsole:
		return zapcore.NewConsoleEncoder(encoderConfig), nil
	default:
		return nil, fmt.Errorf("log: invalid format %q", cfg.Format)
	}
}
