# touranki-core

《幻想郷闘乱記》的 Go 权威规则引擎：持有对局状态、执行规则并生成按玩家可见性裁剪的 JSON。
它是供 Server 调用的库，也提供 JSONL 调试 CLI；不处理 HTTP、房间、鉴权或界面。

## 运行

要求 Go `1.27.1`。在本仓库根目录执行：

```bash
# 交互调试：stdin 每行一个 JSON 请求，stdout 每行一个响应
go run ./cmd/touranki-core

# 或构建独立 CLI
go build ./cmd/touranki-core
```

可直接回放现有输入：`go run ./cmd/touranki-core < test/scenarios/s02_readme_walkthrough.in.jsonl`。
库接入示例、请求格式与测试命令见[引擎说明](docs/engine.md)。

## 注意事项与已知限制

- 默认使用内存存储；CLI 退出即丢失对局，同一会话的请求须交给同一进程。
- Core 信任调用方身份；Server 必须逐人拆分私有视图和事件，不能整包广播 Core 响应。
- `--debug` 会暴露所有玩家的私有信息，仅供本地调试。
- 当前只接入已审核的 16 名角色与 45 张基础卡；其他角色与 DLC 尚未接入。
- 困难 / Lunatic 的审判员机制尚无完整规则效果；`abort` 仍为预留动作。

## 文档

- [文档导航](docs/README.md)：协议、架构、测试与历史记录。
- [引擎与协议](docs/engine.md) · [源码导读](docs/READING.md) · [进度与已知问题](docs/PROGRESS.md)。
- [联网服务](https://github.com/HustCAteam/touranki-server/blob/go_dev_server/README.md) · [Web 客户端](https://github.com/HustCAteam/touranki-web/blob/main/README.md)。
