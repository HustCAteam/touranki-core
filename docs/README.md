# Core 文档

[项目入口与运行](../README.md)

- [引擎说明](engine.md)：库调用、协议、私有信息、骰子事件、规则边界与验证命令。
- [源码导读](READING.md)：按入口、状态机、内容、投影与测试逐层阅读。
- [测试指南](testing.md)：输入剧本、场景表、行为断言与确定性重放；[输入目录](../test/scenarios/)。
- [进度与交接](PROGRESS.md)：已知限制、审核来源、历史决策与评审要点；历史修复记录不代表当前仍有相同问题。
- [Server 接口](https://github.com/HustCAteam/touranki-server/blob/go_dev_server/docs/server.md) · [Web 文档](https://github.com/HustCAteam/touranki-web/blob/main/docs/README.md)。

文档内的 Go 命令均从 `touranki-core/` 仓库根目录执行，要求 Go `1.27.1`。
