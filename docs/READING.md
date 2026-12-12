# 仓库导读：从入口开始一层层看

> 面向第一次读这个仓库的人（含外部 review）。配合[引擎与协议](engine.md)和
> [进度与交接](PROGRESS.md)（当前进度、未完成清单、评审要点）一起看。
> 下文源码路径与命令均相对 `touranki-core/` 仓库根目录；[文档导航](README.md)。

---

## 0. 先建立三个概念

1. **Core 是库，不是服务**：Server 在进程内调用根包。管理与查询走 `Handle`，玩家动作走 `HandlePlayer`；
   `LegalActions` 只读枚举，`DeleteGame` 回收对局，`bot.go` 提供基于单席视图的策略。CLI 走 `Handle`。
2. **一次请求 = 一条消息**：无推送、无流式；成功响应有当前状态，事件按视角和游标裁剪。
3. **真值 vs 视角**：`internal/model` 里的是真值（含所有人的角色与手牌），
   对外的 `state` / `views` / `events` 是**投影**。隐藏信息只在投影层被切掉。

---

## 1. 第一遍：只读协议，不读代码（约 20 分钟）

[引擎说明](engine.md)的「协议」与「可见性不变量」两节就是契约，按这个顺序读：

| 读什么 | 记住什么 |
| :--- | :--- |
| 「协议」节：总则 | `protocol: 1`、snake_case、`seq` 单调、每次全量返回 |
| 「协议」节：请求信封与动作表 | 信封字段；`from` 由 Server 保证真实；`action` 一览（create / start / move / area / attack / play_card / ability / reveal / respond / pass / state / abort） |
| 「协议」节：响应字段表 | `state`（公开）+ `views[player]`（自包含视图）+ `pending`（待处理选择）+ `events`（可见性 + `to`） |
| `internal/proto/pending.go` | **同一时刻最多一个** pending；`prompt_id` 是 `pr-<N>`；`options[].value` 的 JSON 类型按 kind 定 |
| 可复现会话 | `test/scenarios/s02_readme_walkthrough.in.jsonl`：骰目 7 → `choose_place` → 命莲寺抽牌入手 → `play_card` → 交付链 |

```bash
# 逐行回放一段真实输入会话
go run ./cmd/touranki-core < test/scenarios/s02_readme_walkthrough.in.jsonl
```

> 这一步的目的是：先知道"长什么样"，再去看"怎么长出来的"。
> 剧本显式给了种子，在相同版本下可复现（`TestScenarioDeterminism` 用三个全新 Core 重放并逐响应对照）。
> 省略 `seed` 或传 `null` 时使用私密随机流，不能从事件取种子重放，详见 [v1 升级与回放](engine.md#v1-升级与回放)。

---

## 2. 第二遍：从门面往里走（约 30 分钟）

按这个顺序读代码，每一层只读"入口函数 + 它调用的下一层"：

```
core.go                       ← 入口：New / Handle / HandlePlayer
  ├─ proto.Decode             ← 信封与 action 校验（第一道关卡）
  ├─ c.lockGame(gameID)       ← 每局一把锁（S-2：同局串行、跨局并行）
  ├─ engine.Do(action)        ← 第二层入口
  └─ proto.Success(...)       ← 投影成响应
```

读 `core.go` 时只问三个问题：
- 什么情况下**不改状态**就返回？（拒绝动作不写回存档，失败响应不带旧状态；要看旧状态请用 `state` 查询：E-6）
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
| `internal/content/cards.go` | 已审核卡表（卡面原文、种类、张数、效果与两张不可发牌的历史夹具） |
| `internal/content/deck.go` | 发牌组合（按 `Copies` 展开，只发 `Dealable()` 卡，不补占位卡） |
| `internal/content/cardhandlers.go` / `kleinhandlers.go` | 普通卡与命莲寺卡效果实现 |
| `internal/content/abilities_*.go` | 各阵营能力的实现 |
| `internal/content/deal.go` / `places.go` | 角色分配表 / 场所卡与骰目分布 |
| `internal/rules/*.go` | 胜负、射程、伤害、公开限制的求值（纯函数） |

**约定**：数据在 `content`，判定在 `rules`，流程在 `engine`；三者不互相越界。

---

## 5. 第五遍：投影与隐私（约 20 分钟）

| 文件 | 看什么 |
| :--- | :--- |
| `internal/proto/view.go` | `Build` / `ViewOptions`：广播、玩家与观战视角 |
| `internal/proto/event.go` / `pending.go` | 事件游标、`event_overrides` 与询问正文的收件人限制 |
| `internal/proto/state.go` | 正常模式的 `role` / `hp` 在公开、死亡或终局后可见 |
| `internal/proto/request.go` | 请求校验（哪些字段必须由服务端注入） |

**空 `viewer` 不是观战**。广播视图包含每席的 `private`、私有事件和答复者的完整 `pending`；
命莲寺宣言的递收双方还要按本批原始事件下标应用 `event_overrides`。详见[可见性不变量](engine.md#可见性不变量)。

---

## 6. 第六遍：测试怎么读（约 30 分钟）

| 层 | 位置 | 作用 |
| :--- | :--- | :--- |
| 单元 | 各包 `*_test.go` | 规则、能力、卡效果、步骤机 |
| 协议级 | `core_test.go` | 信封、错误码、视角与隐私 |
| 输入剧本 | `core_e2e_test.go` + `test/scenarios/*.in.jsonl`（14 组） | 同输入多实例确定性重放 |
| 剧本意图 | `scenario_intents_test.go` | 重放当前 Core 后断言剧本名声明的可观察事实 |
| 引擎级 | `internal/engine/card_test.go` 等 | 抽牌 → 询问 → 回应 → 效果 这类完整链路 |

```bash
go test -race ./...                                  # 全量
go test -run TestScenarioDeterminism -v .            # 全部输入剧本的确定性
go test -run "TestScenarioIntents/s06_area_human_village" -count=1 . # 单个行为剧本
```

**维护规矩**：剧本只保存输入；规则变化时重放当前 Core，并在 `scenario_intents_test.go`
中更新或新增可观察行为断言。不要把完整响应快照重新固化为测试契约。

---

## 7. 建议的"动手验证"清单

读完上面六遍后，用这几条命令把理解变成事实：

```bash
# 1) 同 seed 完全可复现（含棋盘、角色、牌序、先手）
go test -run TestSetup_DeterministicAcrossRuns -v ./internal/engine/

# 2) 缺 ruleset 不再 panic（docs/engine.md：允许省略）
echo '{"protocol":1,"request_id":"r","game_id":"g","action":{"type":"create","players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}]}}' \
  | go run ./cmd/touranki-core

# 3) basic 模式没有能力（docs/engine.md：基础规则无特殊能力）
#    （在上面的 create 请求 action 中加入 "ruleset":{"mode":"basic","abilities":true} 再 start）

# 4) 隐藏信息只到本人
go test -run 'TestScenarioIntents/s25_privacy_views' -v .
```

---

## 8. 已知的坑（读代码时别被误导）

- 基础版三副牌库使用已人工审核的 45 张卡；张数由卡面的 `Copies` 决定，不补占位卡。
- `Pending` 只保留在 `kleinji-07` 与 `moriya_pocket_watch` 两张历史测试夹具上；它们不参与发牌。
  新增真实卡若不能完整结算，必须明确标记为不可发牌，不能产生「抽到但无效果」的路径。
- 命莲寺卡的公开宣言不是真值来源：引擎始终按隐藏阵营与当前 HP 结算卡面条件。
  能力开启时封兽鵺可暗置宣言「什么都不会发生」忽略指示，但不能跳过「南无三」向递卡者私下展示身份，也不能暗置使用恨弓。
- 命名：`kleinji` = 命莲寺卡组；`hakurei` / `moriya` = 博丽神社 / 守矢神社卡组；
  `jiki` / `boss` / `yajiuma` = 自机 / BOSS / 野次马阵营。
