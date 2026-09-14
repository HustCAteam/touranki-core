// Package main 是 touranki-core 调试 CLI 的入口包：stdin 逐行读 JSON 请求，stdout 逐行写 JSON 响应。
package main

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"

	tourankicore "touranki-core"
	"touranki-core/internal/log"
)

// maxLineBytes 是单行请求的最大长度，避免超长输入撑爆缓冲。
const maxLineBytes = 1 << 20

// main 是 CLI 入口。
//
// 用法：go run ./cmd/touranki-core [--debug] [--level debug] < 请求.jsonl
// 退出码：输入流正常结束为 0，内部错误（无法编码响应 / 读输入失败）为非 0。
func main() {
	debug := flag.Bool("debug", false, "输出真值状态（仅本地调试，会泄露所有玩家的私有信息）")
	level := flag.String("level", "warn", "日志级别：debug / info / warn / error")
	flag.Parse()

	logger := log.Must(log.Config{Level: *level})
	core := tourankicore.New(tourankicore.Options{Logger: logger, Debug: *debug})

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	writer := bufio.NewWriter(os.Stdout)
	defer func() { _ = writer.Flush() }()

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		response, err := core.Handle(context.Background(), line)
		if err != nil {
			fmt.Fprintln(os.Stderr, "touranki-core:", err)
			os.Exit(1)
		}
		if _, err := writer.Write(response); err != nil {
			fmt.Fprintln(os.Stderr, "touranki-core: write stdout:", err)
			os.Exit(1)
		}
		if err := writer.WriteByte('\n'); err != nil {
			fmt.Fprintln(os.Stderr, "touranki-core: write stdout:", err)
			os.Exit(1)
		}
		if err := writer.Flush(); err != nil {
			fmt.Fprintln(os.Stderr, "touranki-core: flush stdout:", err)
			os.Exit(1)
		}
	}

	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "touranki-core: read stdin:", err)
		os.Exit(1)
	}
	// 日志冲刷失败不影响结果（stderr 可能已关闭）。
	_ = logger.Sync()
}
