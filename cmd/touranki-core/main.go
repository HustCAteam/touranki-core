// Package main 是 touranki-core 调试 CLI 的入口包：stdin 逐行读 JSON 请求，stdout 逐行写 JSON 响应。
package main

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	tourankicore "touranki-core"
	"touranki-core/internal/log"
)

// maxLineBytes 是单行请求的最大长度，避免超长输入撑爆缓冲。
const maxLineBytes = 1 << 20

// 退出码约定。
const (
	exitOK    = 0 // 输入流正常处理完毕
	exitFail  = 1 // 读写或响应编码失败
	exitUsage = 2 // 命令行参数或日志配置错误
)

// main 是 CLI 入口：把进程的标准流交给 run 并以其返回值作为退出码。
//
// 用法：go run ./cmd/touranki-core [--debug] [--level debug] < 请求.jsonl
func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run 执行一次 CLI 会话并返回进程退出码。
//
// 参数：
//   - args []string：命令行参数（不含程序名）。
//   - stdin io.Reader：逐行读取 JSON 请求。
//   - stdout io.Writer：逐行写出 JSON 响应。
//   - stderr io.Writer：错误与日志输出。
//
// 返回值：见 exitOK / exitFail / exitUsage。
//
// 注意事项：对局状态保存在进程内的内存存储里，因此同一次会话的逐行请求共享同一批对局；
// --debug 会输出真值状态，仅供本地调试（P-6）。
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("touranki-core", flag.ContinueOnError)
	flags.SetOutput(stderr)
	debug := flags.Bool("debug", false, "输出真值状态（仅本地调试，会泄露所有玩家的私有信息）")
	level := flags.String("level", "warn", "日志级别：debug / info / warn / error")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}

	logger, err := log.New(log.Config{Level: *level, Output: stderr})
	if err != nil {
		fmt.Fprintln(stderr, "touranki-core:", err)
		return exitUsage
	}

	core := tourankicore.New(tourankicore.Options{Logger: logger, Debug: *debug})
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	writer := bufio.NewWriter(stdout)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		response, err := core.Handle(context.Background(), line)
		if err != nil {
			return cliFail(stderr, "handle request", err)
		}
		if _, err := writer.Write(response); err != nil {
			return cliFail(stderr, "write response", err)
		}
		if err := writer.WriteByte('\n'); err != nil {
			return cliFail(stderr, "terminate response line", err)
		}
		if err := writer.Flush(); err != nil {
			return cliFail(stderr, "flush stdout", err)
		}
	}

	if err := scanner.Err(); err != nil {
		return cliFail(stderr, "read stdin", err)
	}
	// 日志冲刷失败不影响结果（stderr 可能已关闭）。
	_ = logger.Sync()
	return exitOK
}

// cliFail 报告一次 CLI 失败并返回失败退出码。
func cliFail(stderr io.Writer, action string, err error) int {
	fmt.Fprintf(stderr, "touranki-core: %s: %v\n", action, err)
	return exitFail
}
