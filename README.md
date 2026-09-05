# Touranki Core

幻想乡闘乱记重建项目的共享核心仓库，包含确定性领域引擎、版本化协议、三层规范数据、schema、行为规格与研究来源。

本仓严格区分：

1. `data/historical/`：有来源支持的历史事实；
2. `data/reconstruction/`：明确标注依据的高置信重建；
3. `data/playable/`：为了可玩性创建的项目内容。

`research/catalog/` 不是运行时数据。未知历史值不得由可玩默认值静默补全。

## 验收

可游玩 Demo 的规则和边界见 [demo-rules](spec/demo-rules.md)。0.2.0 新增四人隐藏阵营战、有限回合结算、观察者投影和只使用可见信息的机器人。

```bash
corepack enable
pnpm install
python3 -m pip install -r requirements-dev.txt
pnpm check
```

当前跨仓入口与版本约束见 [HustCAteam/touranki-project](https://github.com/HustCAteam/touranki-project)。
