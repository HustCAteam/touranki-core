# 仓库导读：从入口开始一层层看

> 面向第一次读这个仓库的人（含外部 review）。配合 `README.md`（对外协议规范）与
> `docs/PROGRESS.md`（当前进度、未完成清单、评审要点）一起看。

---

## 0. 先建立三个概念

1. **Core 是库，不是服务**：对外只有 `core.go` 的 `New` / `Handle`，输入输出都是 JSON 字节。
   `touranki-server` 在进程内调用它；`cmd/touranki-core` 是同一条逻辑的 CLI 壳。
2. **一次请求 = 一条消息**：无推送、无流式；每次响应都返回**全量状态**。
3. **真值 vs 视角**：`internal/model` 里的是真值（含所有人的角色与手牌），
   对外的 `state` / `views` / `events` 是**投影**。隐藏信息只在投影层被切掉。

---

## 1. 第一遍：只读协议，不读代码（约 20 分钟）

`README.md` 的第 3–6 节就是契约，按这个顺序读：

| 读什么 | 记住什么 |
| :--- | :--- |
| §3 协议总则 | `protocol: 1`、snake_case、`seq` 单调、每次全量返回 |
| §4 请求 | 信封字段；`from` 由 Server 保证真实；`action` 一览（create / start / move / area / attack / ability / reveal / respond / pass / state / abort） |
| §5 响应 | `state`（公开）+ `views[player]`（自包含视图）+ `pending`（待处理选择）+ `events`（可见性 + `to`） |
| §5.4 pending | **同一时刻最多一个**；`prompt_id` 是 `pr-<N>`；`options[].value` 的 JSON 类型按 kind 定 |
| §6 示例会话 | 可直接运行：把 6.1 的请求存成 `session.jsonl` 喂给 CLI，逐行对照 6.2 |

```bash
# 把 README 6.1 的请求存成 /tmp/session.jsonl 后
go run ./cmd/touranki-core < /tmp/session.jsonl
```

> 这一步的目的是：先知道"长什么样"，再去看"怎么长出来的"。
> 顺便体会一下：**示例能逐行复现**（`readme_example_test.go` 就是它的回归测试）。

---

## 2. 第二遍：从门面往里走（约 30 分钟）

按这个顺序读代码，每一层只读"入口函数 + 它调用的下一层"：

```
core.go                       ← 入口：New / Handle
  ├─ proto.Decode             ← 信封与 action 校验（第一道关卡）
  ├─ c.lockGame(gameID)       ← 每局一把锁（S-2：同局串行、跨局并行）
  ├─ engine.Do(action)        ← 第二层入口
  └─ proto.Success(...)       ← 投影成响应
```

读 `core.go` 时只问三个问题：
- 什么情况下**不改状态**就返回？（失败路径必须原样返回旧状态：E-6）
- 谁保证 `from` 是真的？（答案：Server；Core 只信任调用方）
- `create` 与其它 action 有什么不同？（只有它建局；game_id 由调用方生成）

---

## 3. 第三遍：引擎是怎么"走完一个回合"的（约 1 小时）

这是全仓最核心的一块，建议按"状态机 → 结算 → 挂起与恢复"三步看：

| 顺序 | 文件 | 看什么 |
| :--- | :--- | :--- |
| 1 | `internal/model/game.go` | `Game` / `Turn` / `Phase`：什么是真值状态 |
| 2 | `internal/engine/turn.go` | 步骤机：`turn_start → move → area → attack → turn_end`，`nextStep` / `advanceTurn` |
| 3 | `internal/engine/resolve.go` | **帧栈**：`run()` 循环、`pushFrame`、`maxRunSteps` 保险丝、`Effects` 的引擎实现（Damage/Heal/Move/Draw/…） |
| 4 | `internal/engine/prompts.go` | `resolvePrompt`：玩家回应一个选择后，状态怎么落地 |
| 5 | `internal/engine/ability.go` | 能力的三种形态：主动（回合开始询问）、反应（引擎钩子）、被动 |
| 6 | `internal/engine/{move,area,attack,death,gameover,klein}.go` | 各步骤与各结算流程的具体实现 |

**读的时候抓住这条主线**：任何状态变化都必须经过 `resolve.go` 的帧栈；
能力与卡牌 handler 只能通过 `content.Effects` 接口提要求（不得直接改 `model.Game`）。
看到"直接写字段"的地方就是 bug。

---

## 4. 第四遍：内容与规则放在哪（约 30 分钟）

| 文件 | 内容 |
| :--- | :--- |
| `internal/content/roles.go` | 16 名角色（id / 阵营 / HP / 胜利条件 / 能力 id） |
| `internal/content/cards.go` | 卡表（卡面原文、种类、张数、`Pending`/`Partial` 标注） |
| `internal/content/deck.go` | 发牌组合（按张数、只发已实现效果的卡、迁移期占位补足） |
| `internal/content/cardhandlers.go` | 一次性卡的效果实现 |
| `internal/content/abilities_*.go` | 各阵营能力的实现 |
| `internal/content/deal.go` / `places.go` | 角色分配表 / 场所卡与骰目分布 |
| `internal/rules/*.go` | 胜负、射程、伤害、公开限制的求值（纯函数） |

**约定**：数据在 `content`，判定在 `rules`，流程在 `engine`；三者不互相越界。

---

## 5. 第五遍：投影与隐私（约 20 分钟）

| 文件 | 看什么 |
| :--- | :--- |
| `internal/proto/view.go` | `BuildState` / `ViewOptions` / `BuildEvents`：真值 → 视角 |
| `internal/proto/state.go` | 公开状态里每个字段的可见条件（如 `role` / `hp` 只在公开或死亡后出现） |
| `internal/proto/request.go` | 请求校验（哪些字段必须由服务端注入） |

一句话验收：**未公开的身份、手牌、随机流绝不进公开 `state`**；私有信息只进
`views[player].private` 或 `events[].to` 指定的人。

---

## 6. 第六遍：测试怎么读（约 30 分钟）

| 层 | 位置 | 作用 |
| :--- | :--- | :--- |
| 单元 | 各包 `*_test.go` | 规则、能力、卡效果、步骤机 |
| 协议级 | `core_test.go` | 信封、错误码、视角与隐私 |
| 黄金剧本 | `core_e2e_test.go` + `test/scenarios/*.jsonl`（14 组） | 逐行回放 + 结构化对照 |
| 文档回放 | `readme_example_test.go` | README 示例必须逐行可复现 |
| 引擎级 | `internal/engine/card_test.go` 等 | 抽牌 → 询问 → 回应 → 效果 这类完整链路 |

```bash
go test -race ./...                                  # 全量
go test -run TestScenarios -v .                      # 剧本
go test -run "TestScenarios/s06_area_human_village" -count=1 .   # 单个剧本
```

**固化规矩**：剧本输出变化时必须逐路径人工核对语义后再写回 `.out.jsonl`
（`test/README.md` 有流程；`docs/PROGRESS.md` §8 有评审要点）。

---

## 7. 建议的"动手验证"清单

读完上面六遍后，用这几条命令把理解变成事实：

```bash
# 1) 同 seed 完全可复现（含棋盘、角色、牌序、先手）
go test -run TestSetup_DeterministicAcrossRuns -v ./internal/engine/

# 2) 缺 ruleset 不再 panic（README 4.3 允许省略）
echo '{"protocol":1,"request_id":"r","game_id":"g","action":{"type":"create","players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}]}}' \
  | go run ./cmd/touranki-core

# 3) basic 模式没有能力（README 4.3：基础规则无特殊能力）
#    （把 §1 里的 ruleset 换成 {"mode":"basic","abilities":true} 再看 pending 是否为空）

# 4) 隐藏信息只到本人
go test -run TestScenarios/s25_privacy_views -v .
```

---

## 8. 已知的坑（读代码时别被误导）

- 卡组张数**完全由卡面的 `Copies` 决定**，不会再补占位卡（迁移期的 `migrationDeckSize` 已删除，
  见 `docs/PROGRESS.md` §4.6）。所以博丽卡组只有 8 张、守矢 15 张：这是「只发能结算的卡」的结果，
  不是 bug；剩余卡面效果落地后张数会自然长回来（届时剧本种子会漂移一次，处理办法见 §4.5.3）。
- 卡表里的 `Pending`（不可发牌）与 `Partial`（部分实现）是**刻意保留的状态标记**，
  不是遗留垃圾：`Pending` 的卡绝不会被发出，避免"抽到但无效果"（卡组因此可能不足 16 张）。
- `moriya_pocket_watch`（夹具）与 `kleinji-07`（历史协议示例）不参与发牌，只服务单元测试；
  README 的示例会话已经改用真卡 `kleinji_a2`。
- 命莲寺卡的 handler 只在收卡者宣言「遵从指示」时被调用：**引擎不校验宣言与真值是否一致**
  （否则会泄露阵营，封兽鵺的撒谎就无法表达）。
- 命名：`kleinji` = 命莲寺卡组；`hakurei` / `moriya` = 博丽神社 / 守矢神社卡组；
  `jiki` / `boss` / `yajiuma` = 自机 / BOSS / 野次马阵营。
