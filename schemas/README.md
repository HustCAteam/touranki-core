# Data schemas

三个 YAML 文件使用 JSON Schema 2020-12 语法，分别约束 historical、reconstruction 和 playable 数据层。仓库脚本会执行项目所依赖的核心约束；未来引入完整 JSON Schema validator 时，应继续使用这些文件而不是复制一份类型定义。

共同模型是一组原子条目：

```text
subject + field = value
```

同一实体的不同字段可以有不同证据等级。例如角色存在和角色 HP 必须在证据不同的时候拆成两个条目。条目 ID 永久稳定；修正时新增勘误/替代关系，不通过重命名抹掉历史。
