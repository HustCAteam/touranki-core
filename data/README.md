# Canonical data layers

这三个目录是未来实现唯一允许读取的规范数据层。各文件都由 `schemas/` 中对应的 JSON Schema 约束，并采用 `subject + field = value` 的原子条目；实现不得读取 `research/catalog/`。

消费者必须显式选择加载哪些层。`historical` 缺少字段时返回缺失，不得自动查询 `reconstruction` 或 `playable`；需要混合模式时，由上层用明确的模式名称和可见 provenance 组合结果。

## `historical/`

仅包含有证据支持的原作事实。每条记录必须引用 `research/catalog/provenance.yaml` 中的来源。二手事实需显式标记为 secondary；无足够证据的值不进入本层，而是记录在 `research/open-questions.yaml`。

## `reconstruction/`

仅包含高置信系统重建，例如有明确参考规则和对应关系的行为。必须标记 `shadow_hunters_reconstruction` 或未来批准的等价重建类型，并说明依据。

## `playable/`

仅包含项目原创的可玩性补全。必须标记 `project_reconstruction`。加载本层必须由调用方显式选择，不得在 historical 值为 null 时自动回退。
