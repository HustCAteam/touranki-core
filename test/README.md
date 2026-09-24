# test/ 输入剧本

本目录保存逐行提交给 Core 的 JSONL 请求；行为断言在仓库根目录的
`scenario_intents_test.go` 与 `core_e2e_test.go`，不保存完整响应 golden。

## 运行

要求 Go `1.27.1`，在 `touranki-core/` 仓库根目录执行：

```bash
go run ./cmd/touranki-core < test/scenarios/s02_readme_walkthrough.in.jsonl
go test . -run 'TestScenario(Intents|Determinism)' -count=1
```

## 注意事项

- `create` 必须显式带 `seed`；规则与牌库改变后，应按可观察行为重新驱动场景，而不是固化牌序或完整响应。
- 覆盖状态、完整场景表和新增/修改流程见[测试指南](../docs/testing.md)。
- [Core 项目入口](../README.md) · [文档导航](../docs/README.md)。
