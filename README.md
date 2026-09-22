# touranki-core

《幻想郷闘乱記》（幻想乡斗乱记）的**游戏逻辑核心**，使用 Go 开发。

> 原始约束（来自本仓库最初的注释）：
> - Core 本身采用 GO 语言进行开发
> - 负责进行游戏逻辑的处理，以及对游戏的数据进行存储
> - Core 本身的输入与输出均为 JSON
> - 输入为某个玩家进行某操作，输出为当前游戏的状态
> - Core 本身只与 Server 进行交互，不处理任何其余的逻辑

---

## 1. 职责边界

**Core 负责**

1. 游戏逻辑：准备、回合流程、场所行动、卡牌效果、伤害/死亡、胜负判定。
2. 数据存储：每个对局的状态由 Core 持有（默认内存存储，可替换为落盘快照）。
3. 唯一的 JSON 入口：`Handle(请求) → 响应`，响应为「当前游戏的状态」。

**Core 不负责**（全部属于 Server 或其他项目）：网络与连接、房间/匹配/鉴权、消息推送、UI 渲染、数据库选型。

---

## 2. 集成方式

作为 Go 库嵌入：

```go
import tourankicore "touranki-core"

core := tourankicore.New(tourankicore.Options{})
// Options.Logger 可注入 *zap.Logger；默认 info 级别 JSON 输出到 stderr（见 ../DESIGN.md 4.9）
resp, err := core.Handle(ctx, req) // req / resp 都是 JSON 字节
```

合法动作枚举（调用方「只提供合法操作」的抓手）：

```go
// 该玩家此刻可以合法提交的全部 action；空切片表示只能等待。
// 元素与请求里的 action 形状一致（proto.ActionDTO），原样回发即可被 Handle 接受。
actions, err := core.LegalActions(gameID, playerID)
```

注意事项：枚举走引擎自己的校验口径（与 `Handle` 同源），因此「提交时」与「枚举时」不存在第二套规则；
参数由引擎在副本上试跑得出，调用方不必（也不应）自己拼参数或靠试错。

作为独立进程调试：

```sh
go run ./cmd/touranki-core   # stdin 一行 JSON → stdout 一行 JSON
```

Server 只做三件事：

1. 把玩家的操作原样转发给 Core；
2. 把响应里的 `views[player_id]` 分发给对应玩家；
3. 把 `pending` 展示给 `pending.player` 指定的玩家。

**Server 不需要理解任何规则**。

---

## 3. 协议总则

- `protocol` 当前为 `1`。
- 一个 JSON 对象 = 一条消息；一条请求对应一条响应（无推送、无流式）。
- 字段名统一 `snake_case`。
- `game_id`：所有 action 必填。`create` 请求携带的 `game_id` 由调用方生成并保证唯一（Server 场景由 Server 生成，不信任前端）；其余 action 填既有对局的 `game_id`。
- `from`：除 `create` / `state` 外必填（发起玩家 id，由 Server 保证真实）；`state` 查询不带 `from`，视角由 `viewer` 指定。
- 每次响应返回**全量状态**（对局 ≤ 8 人，无需增量协议）；`seq` 单调递增，可用于去重与断线补齐。
- 请求校验不通过时 `ok:false`，并且**不改变任何状态**。
- 隐私：响应中的 `state` 只含公开信息；每位玩家的私有信息在 `views[player_id].private` 中。

---

## 4. 请求

### 4.1 信封

```json
{
  "protocol": 1,
  "request_id": "r-0001",
  "game_id": "g-0001",
  "from": "p-2",
  "action": { "type": "move", "mode": "dice" }
}
```

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `protocol` | int | 是 | 协议版本，当前 `1` |
| `request_id` | string | 是 | 请求 id，响应原样回带 |
| `game_id` | string | 是 | 对局 id；`create` 时由调用方生成并保证唯一，其余 action 填既有对局 id |
| `from` | string | 视 action | 发起玩家 id；除 `create` / `start` / `state` 外必填 |
| `action` | object | 是 | 见 4.2 |

### 4.2 action 一览

| `type` | 用途 | 主要参数 |
| --- | --- | --- |
| `create` | 建立对局（此时不发牌） | `players[]`、`ruleset{}`、`seed?` |
| `start` | 开始：洗牌、发角色卡、选先手、**开局落位** | — |
| `move` | 移动步骤 | `mode`：`"dice"` 或 `"adjacent"`；`adjacent` 时带 `slot` |
| `area` | 场所行动步骤 | `place`，视场所带 `mode` / `target` / `deck` / `card` |
| `attack` | 攻击步骤 | `targets: [player_id]` |
| `ability` | 使用特殊能力 | `ability`、`params{}` |
| `reveal` | 公开自己的角色卡 | — |
| `respond` | 回应待处理选择 | `prompt_id`、`value`、`params?` |
| `pass` | 放弃可选步骤 / 可选能力 | `prompt_id?` |
| `state` | 查询状态（不改变状态） | `viewer?`、`since_seq?` |
| `abort` | 终止对局（预留） | — |

任何时刻「该谁操作」由响应的 `pending` 决定；Server 不需要自行判断时机。

### 4.3 `create`

```json
{
  "protocol": 1,
  "request_id": "r-1",
  "game_id": "g-1",
  "action": {
    "type": "create",
    "players": [
      { "id": "p-1", "name": "灵梦控", "seat": 0 },
      { "id": "p-2", "name": "紫控", "seat": 1 },
      { "id": "p-3", "name": "路人", "seat": 2 }
    ],
    "ruleset": {
      "mode": "normal",
      "abilities": true,
      "reveal_condition": false,
      "short_time": false,
      "no_deck_refill": false,
      "hime_kome_adjust": false
    },
    "seed": 12345
  }
}
```

`ruleset` 字段：

| 字段 | 类型 | 默认 | 含义 |
| --- | --- | --- | --- |
| `mode` | string | `"basic"` | `basic`（基础规则，无特殊能力）/ `normal`（普通游戏）/ `hard`（困难）/ `lunatic`（Lunatic） |
| `abilities` | bool | `false` | 是否启用特殊能力（`normal` 及以上通常为 `true`） |
| `reveal_condition` | bool | `false` | 选择规则「真实身份公开条件」 |
| `short_time` | bool | `false` | 时间缩短规则（6 人以上，开局各使用 1 次命莲寺卡） |
| `no_deck_refill` | bool | `false` | 选择规则「卡组耗尽不补充」 |
| `hime_kome_adjust` | bool | `false` | 选择规则「辉夜道具数改 3 / 小町杀害数改 2」（3~5 人） |

`seed` 可选。给了种子则整局可完全复现；不填由 Core 随机生成并记录在 `game_created` 事件里。

`game_id` 由调用方生成（Server 场景下由 Server 生成，不信任前端）；Core 只做唯一性检查，与既有对局重复时返回 `BAD_REQUEST`。

### 4.4 `start`

```json
{ "protocol": 1, "request_id": "r-2", "game_id": "g-1", "action": { "type": "start" } }
```

响应中每位玩家通过 `views[p].private.role_card` 收到自己的角色卡；`state.phase` 变为 `running`。

### 4.5 `move`

```json
{ "protocol": 1, "request_id": "r-3", "game_id": "g-1", "from": "p-1",
  "action": { "type": "move", "mode": "dice" } }
```

```json
{ "protocol": 1, "request_id": "r-4", "game_id": "g-1", "from": "p-1",
  "action": { "type": "move", "mode": "adjacent", "slot": 3 } }
```

- `mode:"dice"`：Core 掷 d4 + d6。合计为 `7` 时返回 `pending.kind = "choose_place"`（可选任意场所，**不可原地**）。
- **骰目落在自己所在的场所时重掷**（不可以待在同一场所）：那次掷骰作废并发一条 `reroll` 事件，
  然后继续掷，直到落到别处；掷骰结果记在最终的 `move` 事件里。
- `move` 事件的 `data.cause` 说明来源：`dice`（掷骰移动）、`adjacent`（相邻移动）、`setup`（开局落位）。
- `mode:"adjacent"`：仅当角色具有相邻移动能力（八云紫 / 博丽灵梦）时合法；`slot` 必须是**相邻场所**，
  即**同一个區域里的另一张场所卡**（相邻关系与射程用同一组配对，见 `state.board.ranges`）。

### 4.6 `area`

```json
{ "protocol": 1, "request_id": "r-5", "game_id": "g-1", "from": "p-1",
  "action": { "type": "area", "place": "eientei", "target": "p-2", "mode": "heal" } }
```

| `place` | 追加字段 | 说明 |
| --- | --- | --- |
| `kleinji` | — | 抽命莲寺卡进入当前玩家的私有手牌，再通过 `choose_player` 选择收卡者 |
| `hakurei` | — | 抽博丽神社卡并遵从 |
| `moriya` | — | 抽守矢神社卡并遵从 |
| `human_village` | `deck`（`"hakurei"`/`"moriya"`/`"kleinji"`） | 自选一种卡组，后续同对应场所 |
| `eientei` | `target`、`mode`（`"damage"`/`"heal"`） | 对一名玩家（可为自身）造成 2 点伤害或回复 1 点 |
| `magic_forest` | `card` | 夺取其他玩家持有的一件装备 |

`place` 必须是自己当前所在的场所；不执行时发送 `{"type":"pass"}`。

命莲寺卡的收卡者不再随 `area` 一起提交：抽牌后 Core 返回仅抽卡者可见卡面的
`choose_player`，抽卡者再以 `respond` 选择其他存活玩家。

### 4.7 `attack`

```json
{ "protocol": 1, "request_id": "r-6", "game_id": "g-1", "from": "p-1",
  "action": { "type": "attack", "targets": ["p-2"] } }
```

- 目标必须是「射程内的两个场所」中的其他玩家，且由 Core 判定合法性。
- 第一轮与后续轮次使用相同的攻击规则；只要存在射程内目标，`state.turn.legal_attack_targets` 就会列出。
- 因装备效果需要攻击多人时，`targets` 可含多个玩家；此时只掷一次骰，结果对全员生效。

### 4.8 `ability` / `reveal` / `respond` / `pass`

```json
{ "protocol": 1, "request_id": "r-7", "game_id": "g-1", "from": "p-1",
  "action": { "type": "ability", "ability": "marisa_master_spark", "params": { "target": "p-3" } } }
```

```json
{ "protocol": 1, "request_id": "r-8", "game_id": "g-1", "from": "p-1",
  "action": { "type": "reveal" } }
```

```json
{ "protocol": 1, "request_id": "r-9", "game_id": "g-1", "from": "p-3",
  "action": { "type": "respond", "prompt_id": "pr-2", "value": "obey" } }
```

```json
{ "protocol": 1, "request_id": "r-10", "game_id": "g-1", "from": "p-1",
  "action": { "type": "pass" } }
```

- `ability` 的可用窗口、次数限制、公开身份要求全部由 Core 判定；不合法的调用返回 `ILLEGAL_ACTION`。
- `respond.value` 必须取自 `pending.options[].value`。
- `pass` 等价于「放弃当前可选动作」，仅在有可选步骤（Area / Attack / 可选能力）时合法。

### 4.9 `state`

```json
{ "protocol": 1, "request_id": "r-11", "game_id": "g-1",
  "action": { "type": "state", "viewer": "p-2", "since_seq": 40 } }
```

- 不改变状态，`seq` 不变；任何 `phase`（含 `finished`）都可查询，供终局展示与回放使用——`GAME_FINISHED` 只发生在变更类操作上。
- `viewer` 指定对局内玩家时，`views` 只包含该玩家（重连场景）；`events` 也只返回该玩家可见的事件（公开事件 + `to` 含该玩家的事件），`pending.private_info` 仅在 `viewer` 等于 `pending.player` 时出现——响应是直接发给该玩家的，不得夹带他人私有信息。
- `viewer` 指定的 id 不在对局玩家列表中时，视为**观战查询**：只返回公开 `state` 与公开事件，`views` 为空对象、不含任何 `private` 信息（`pending` 保留但省略 `private_info`）；观战准入与频率限制由 Server 决定，Core 不管理观战权限（对应 `AGENTS.md` OPEN-11 的协议预留）。
- `since_seq` 指定时，`events` 只返回 `seq > since_seq` 的事件（观战查询同理，只含公开事件）。
- 不带 `viewer` 的查询（含变更类请求的响应）是**广播模式**：`events` 返回全部事件、`views` 含全部玩家的私有信息，由 Server 按 `to` / `pending.player` / `views[player_id]` 逐人过滤分发（Server README 的分发规则）；响应本身不直接面向单一玩家。

---

## 5. 响应

### 5.1 信封

```json
{
  "protocol": 1,
  "request_id": "r-3",
  "game_id": "g-1",
  "seq": 12,
  "ok": true,
  "error": null,
  "state":    { "……": "见 5.2" },
  "views":    { "p-1": { "public": {}, "private": {} } },
  "pending":  { "……": "见 5.4" },
  "events":   [ { "……": "见 5.5" } ]
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `seq` | int | 状态版本号；每次状态实际变化 +1（`state` 查询不变） |
| `ok` | bool | 请求是否成功 |
| `error` | object / null | 失败原因，见 5.6 |
| `state` | object | 公开状态，等同 `views[*].public`，供旁观与日志使用 |
| `views` | object | 按玩家 id 索引的自包含视图，Server 直接转发即可 |
| `pending` | object / null | 当前阻塞等待的选择，见 5.4 |
| `events` | array | 本次操作产生的事件（增量，供前端回放动画），见 5.5 |

### 5.2 `state`（公开状态）

```json
{
  "phase": "running",
  "mode": "normal",
  "round": 3,
  "turn": { "player": "p-1", "step": "attack", "extra_turns": 0,
            "legal_attack_targets": ["p-2"] },
  "board": {
    "places": [
      { "slot": 0, "place": "human_village", "name": "人类村落", "numbers": [4, 5], "players": ["p-2"] }
    ],
    "ranges": [[2, 3], [1, 4], [0, 5]]
  },
  "players": [
    {
      "id": "p-1", "seat": 0, "name": "灵梦控", "alive": true, "slot": 2,
      "damage": 3, "revealed": false, "role": null,
      "equipment": ["phoenix"], "is_judge": false
    }
  ],
  "decks": {
    "hakurei": { "remaining": 12, "discard": 2, "discard_visible": true },
    "moriya":  { "remaining": 10, "discard": 4, "discard_visible": true },
    "kleinji": { "remaining": 9,  "discard": 5, "discard_visible": false }
  },
  "result": null
}
```

说明：

- `phase`：`waiting` / `running` / `finished`。
- `turn.step`：`turn_start` / `move` / `area` / `attack` / `turn_end`。
- `players[].role`：未公开时为 `null`；公开或死亡后为 `{"id":"reimu","name":"博丽灵梦","camp":"jiki"}`。
- `players[].hp`：属于角色卡信息，**公开后才出现**（见 ../DESIGN.md 第 9 节）；`damage` 始终公开。
- `numbers`：该场所卡面印有的骰目号码（6 张卡合计覆盖 2..10 去掉 7 的 8 个号码，7 为自由选择）。
- `ranges`：**三大区域**的配对 —— 每组的两个场所卡互为「同一区域」，只有同区域的玩家之间才能攻击。
  号码与配对的当前取值见 `internal/content/places.go`（附数据来源），结构性约束由 `TestKnownPlaces` 守。
- `result`：`phase:"finished"` 时给出，例如
  `{"reason":"boss_all_dead","winners":[{"player":"p-2","camp":"jiki"}]}`。

  `result.reason` 取值：

  | 取值 | 含义 |
  | --- | --- |
  | `boss_all_dead` | BOSS 阵营全灭 |
  | `jiki_all_dead` | 自机阵营全灭 |
  | `yajiuma_deaths` | 野次马阵营死亡 3 人以上 |
  | `yajiuma_win` | 野次马达成个人胜利条件 |

  同一检查点可能同时成立多个条件（DESIGN 4.5）：`reason` 取先判定成立的那一个，`winners` 为本次检查点的全部胜者。

### 5.3 `views[player_id]`

```json
{
  "public": { "……": "同 5.2 的 state" },
  "private": {
    "role_card": {
      "id": "cirno", "name": "琪露诺", "camp": "yajiuma", "hp": 9,
      "win_condition": "活到游戏结束", "revealed": false
    },
    "klein_memory": [
      { "seq": 40, "direction": "received", "card_id": "kleinji_c3", "text": "……" }
    ],
    "abilities": [
      { "id": "cirno_freeze_atmosphere", "usable": true, "used": false }
    ]
  }
}
```

- `klein_memory`：本人作为抽卡者 / 接收者见过的命莲寺卡（规则规定不可外传）。
- `abilities.usable`：当前时点能否**主动**使用。求值含：规则开关（`abilities`）、公开要求（鵺例外）、次数窗口与时机窗口（如「回合开始」型能力仅在自己回合的 `turn_start` 步骤为 true，附加可用条件如帕露希「伤害不是最低」也计入）；引擎钩子型（灵梦改骰、妖梦反击、小町再攻击、早苗重掷）与纯被动型恒为 `false`——它们的发动时机由引擎以 `pending` 询问，不提供主动入口。供前端高亮按钮。

### 5.4 `pending`（待处理选择）

```json
{
  "prompt_id": "pr-2",
  "player": "p-3",
  "kind": "klein_resolve",
  "text": "命莲寺卡：请按卡片指示处理",
  "options": [
    { "value": "obey",    "label": "遵从指示" },
    { "value": "nothing", "label": "宣言「什么都不会发生」" }
  ],
  "allow_pass": false,
  "private_info": {
    "card": { "id": "kleinji_c3", "text": "若是的话，受到【1】点伤害！ HP 在 12 以上时改为受到【2】点伤害。" }
  }
}
```

- 同一时刻**最多一个 `pending`**；解决后 Core 自动继续结算并返回下一个。
- `prompt_id` 由对局内**单调递增计数器**生成，格式 `pr-<N>`（从 1 起）；禁止随机生成——它是 `Game` 状态的一部分，随机取值会破坏确定性（同种子 + 同操作序列 ⇒ 同结果）。
- `options` 已按规则预计算好，前端不需要懂规则。
- `private_info` 只在查看者有权限看到时出现（如命莲寺卡内容、能力详情）：`viewer` 为 `pending.player` 时保留；`viewer` 为对局内其他玩家时省略；观战查询省略；`viewer` 为空（广播模式）时保留，由 Server 只把 `pending` 发给 `pending.player`。
- 恢复方式：`{"type":"respond","prompt_id":"pr-2","value":"obey"}`；`respond.value` 的 JSON 类型与 `pending.kind` 对应，见下表「value 类型」列。

Prompt 种类（初版，可扩展；前端按 `kind` 渲染即可）：

| `kind` | 含义 | `options[].value` 类型 / 取值 |
| --- | --- | --- |
| `choose_place` | 骰目 7：选择移动目的地 | int（slot 编号 0..5） |
| `choose_player` | 选择一名玩家 | string（player_id） |
| `choose_place_card` | 指定一张场所卡（灵乌路空） | int（slot 编号 0..5） |
| `choose_deck` | 人类村落：选择卡组 | string（`"hakurei"` / `"moriya"` / `"kleinji"`） |
| `choose_mode` | 永远亭：造成伤害 / 回复 | string（`"damage"` / `"heal"`） |
| `choose_equipment` | 夺取装备 / 战利品：选一件 | string（card_id） |
| `choose_dice` | 灵梦改骰：选骰子与点数 | object（`{"die": "d4"\|"d6", "face": int}`） |
| `yes_no` | 是否使用某能力（可选能力一律询问） | bool（`true` / `false`） |
| `klein_resolve` | 命莲寺卡处理 | string（`"obey"` / `"nothing"`） |

### 5.5 `events`

```json
[
  { "seq": 12, "type": "move", "visibility": "public",
    "data": { "player": "p-1", "d4": 3, "d6": 4, "sum": 7, "from_slot": 3, "to_slot": 0 } },
  { "seq": 13, "type": "damage", "visibility": "public",
    "data": { "player": "p-3", "amount": 2, "cause": "attack", "by": "p-1", "after": 5 } },
  { "seq": 14, "type": "klein_drawn", "visibility": "private", "to": ["p-1"],
    "data": { "card": { "id": "kleinji_c3", "text": "……" } } }
]
```

- `visibility`：`public` 或 `private`；`private` 一定带 `to` 列表（只有这些玩家能看到）。
- 视角过滤：`viewer` 为对局玩家时，`private` 事件仅当 `to` 含该玩家时返回；观战查询只含公开事件；`viewer` 为空（广播模式）时返回全部事件，由 Server 按 `to` 逐人过滤后分发。
- `seq`：与响应信封的 `seq` 同源，即**状态版本号**：每次状态实际变化 +1（`state` 查询不变）。同一次操作产生的事件共享该次操作的新版本号，事件之间的先后由 `events` 数组顺序表达；漏掉的增量用 `since_seq`（存上一次响应的 `seq`）补齐。
- 常用 `type`：`game_created`、`game_started`、`turn_started`、`turn_ended`、`move`、`reroll`、`card_drawn`、`card_resolved`、`equipment_gained`、`equipment_lost`、`klein_drawn`、`klein_given`、`klein_resolved`、`damage`、`heal`、`revealed`、`died`、`loot`、`extra_turn`、`judge_check`、`game_over`。

### 5.6 `error`

```json
{ "code": "ILLEGAL_ACTION", "message": "target is out of range", "details": {} }
```

| `code` | 场景 |
| --- | --- |
| `BAD_REQUEST` | JSON / 信封不合法、缺字段 |
| `UNKNOWN_GAME` | `game_id` 不存在 |
| `GAME_FINISHED` | 对局已结束（仅变更类操作；`state` 查询在任何 phase 都合法） |
| `NOT_YOUR_TURN` | 不是该玩家的操作窗口 |
| `ILLEGAL_ACTION` | 时机或参数不合法（射程外目标、能力不可用等） |
| `NO_PENDING` | 当前没有等待中的选择 |
| `WRONG_PROMPT` | `prompt_id` 不匹配 |
| `INVALID_OPTION` | `value` 不在 `options` 中 |
| `INTERNAL` | Core 内部错误 |

---

## 6. 示例会话（可逐行复现）

本节示例是**可直接运行**的会话：把 6.1 的请求块存成 `session.jsonl`，逐行喂给 CLI，就能得到 6.2 的响应。

```sh
go run ./cmd/touranki-core < session.jsonl
# PowerShell：Get-Content session.jsonl | go run ./cmd/touranki-core
```

读这段示例前需要知道四件事：

- **先手由 rng 决定**（规则书：用适当的方法决定最初行动的玩家）：`seed:55` 时先手是 `p-3`，换个种子就可能换人，**不要假定 `p-1` 先手**。
- `create` 的 `players[]` 可以省略 `seat`，此时按数组顺序分配 `0..n-1`。
- `from` 只在变更类 action 上必填：`create` / `start` / `state` 都不带。
- `seq` 是状态版本号：只在状态实际变化时 +1，`state` 查询不改变它。

### 6.1 请求（JSONL，每条请求一行）

```jsonl
{"protocol":1,"request_id":"r-1","game_id":"g-1","action":{"type":"create","players":[{"id":"p-1","name":"A"},{"id":"p-2","name":"B"},{"id":"p-3","name":"C"}],"ruleset":{"mode":"normal","abilities":true},"seed":55}}
{"protocol":1,"request_id":"r-2","game_id":"g-1","action":{"type":"start"}}
{"protocol":1,"request_id":"r-3","game_id":"g-1","action":{"type":"state","viewer":"p-2"}}
{"protocol":1,"request_id":"r-4","game_id":"g-1","from":"p-3","action":{"type":"move","mode":"dice"}}
{"protocol":1,"request_id":"r-5","game_id":"g-1","from":"p-3","action":{"type":"respond","prompt_id":"pr-1","value":3}}
{"protocol":1,"request_id":"r-6","game_id":"g-1","from":"p-3","action":{"type":"area","place":"kleinji"}}
{"protocol":1,"request_id":"r-7","game_id":"g-1","from":"p-3","action":{"type":"respond","prompt_id":"pr-2","value":"p-1"}}
{"protocol":1,"request_id":"r-8","game_id":"g-1","from":"p-1","action":{"type":"respond","prompt_id":"pr-3","value":"obey"}}
{"protocol":1,"request_id":"r-9","game_id":"g-1","action":{"type":"state","since_seq":3}}
```

### 6.2 响应（节选：只保留与本节说明相关的字段，完整字段见第 5 节）

```jsonc
// ← r-1 建局成功：phase=waiting，此时尚未发牌（views[*].private 为空）；给了 seed 时 seq 保持 0
{ "protocol":1,"request_id":"r-1","game_id":"g-1","seq":0,"ok":true,
  "state":{"phase":"waiting"},"pending":null,"events":[] }

// ← r-2 开始：seq=1（一次状态变化，所有事件共享该版本号）。先开局落位 ——
//    每位玩家掷 d4+d6，掷出的场所就是起始位置（这里三人分别到 slot 0/1/4；掷出 7 的人会收到
//    choose_place 询问），落位完成后先手 p-3 进入移动步骤
{ "protocol":1,"request_id":"r-2","game_id":"g-1","seq":1,"ok":true,
  "state":{"phase":"running","turn":{"player":"p-3","step":"move"},
           "decks":{"hakurei":{"remaining":8,"discard":0,"discard_visible":true},
                    "moriya":{"remaining":15,"discard":0,"discard_visible":true},
                    "kleinji":{"remaining":20,"discard":0,"discard_visible":false}}},
  "pending":null,
  "events":[{"seq":1,"type":"game_started","visibility":"public","data":{}},
            {"seq":1,"type":"move","visibility":"public",
             "data":{"player":"p-1","cause":"setup","d4":2,"d6":6,"sum":8,"to_slot":0}},
            {"seq":1,"type":"move","visibility":"public",
             "data":{"player":"p-2","cause":"setup","d4":4,"d6":5,"sum":9,"to_slot":1}},
            {"seq":1,"type":"move","visibility":"public",
             "data":{"player":"p-3","cause":"setup","d4":3,"d6":3,"sum":6,"to_slot":4}},
            {"seq":1,"type":"turn_started","visibility":"public","data":{"player":"p-3","round":1}}] }

// ← r-3 查询状态（viewer=p-2）：seq 不变，views 只含 p-2；棋盘给出每个槽位上的场所卡与号码
{ "protocol":1,"request_id":"r-3","game_id":"g-1","seq":1,"ok":true,
  "views":{"p-2":{"public":{"board":{"places":[
              {"slot":0,"place":"moriya","name":"守矢神社","numbers":[8],"players":["p-1"]},
              {"slot":1,"place":"eientei","name":"永远亭","numbers":[9],"players":["p-2"]},
              {"slot":3,"place":"kleinji","name":"命莲寺","numbers":[2,3],"players":[]},
              {"slot":4,"place":"hakurei","name":"博丽神社","numbers":[6],"players":["p-3"]}],
              "ranges":[[2,3],[1,4],[0,5]]},
            "private":{"role_card":{"id":"nue","name":"封兽鵺","camp":"boss","hp":11,
              "win_condition":"消灭自机阵营的全部成员，或使野次马阵营死亡 3 人以上","revealed":false},
              "abilities":[{"id":"nue_unknown_seed","usable":false,"used":false},
                           {"id":"nue_ryuuji_bow","usable":false,"used":false}]}}} }

// ← r-4 p-3 移动：掷出 4 面骰 2、6 面骰 5，合计 7 → 需要自由选择目的地；
//    选项排除自己当前所在的场所（p-3 在 slot 4，所以只有 5 个选项）
{ "protocol":1,"request_id":"r-4","game_id":"g-1","seq":2,"ok":true,
  "pending":{"prompt_id":"pr-1","player":"p-3","kind":"choose_place","text":"骰目合计为 7：请选择移动目的地（不可原地）",
             "options":[{"value":0,"label":"守矢神社"},{"value":1,"label":"永远亭"},
                        {"value":2,"label":"魔法之森"},{"value":3,"label":"命莲寺"},
                        {"value":5,"label":"人类村落"}]} }

// ← r-5 选择命莲寺（slot 3）：移动落地并记录骰目（cause=dice），步骤推进到 area
{ "protocol":1,"request_id":"r-5","game_id":"g-1","seq":3,"ok":true,
  "state":{"turn":{"player":"p-3","step":"area"}},"pending":null,
  "events":[{"seq":3,"type":"move","visibility":"public",
             "data":{"player":"p-3","cause":"dice","d4":2,"d6":5,"sum":7,"from_slot":4,"to_slot":3}}] }

// ← r-6 在命莲寺抽卡：卡进入 p-3 的私有手牌，由抽卡者选择收卡者
{ "protocol":1,"request_id":"r-6","game_id":"g-1","seq":4,"ok":true,
  "pending":{"prompt_id":"pr-2","player":"p-3","kind":"choose_player",
             "options":[{"value":"p-1","label":"A"},{"value":"p-2","label":"B"}],
             "private_info":{"card":{"id":"kleinji_d2","text":"当前HP在11以下：回复【2】点伤害值。当前HP在12以上：回复【1】点伤害值。若你当前的伤害值为0，则不进行回复改为受到【1】点伤害。"}}},
  "events":[{"seq":4,"type":"klein_drawn","visibility":"private","to":["p-3"],
             "data":{"player":"p-3","deck":"kleinji","card":{"id":"kleinji_d2"},"direction":"drawn"}}] }

// ← r-7 p-3 选择把手牌交给 p-1：收卡者看到卡面并决定是否遵从
{ "protocol":1,"request_id":"r-7","game_id":"g-1","seq":5,"ok":true,
  "pending":{"prompt_id":"pr-3","player":"p-1","kind":"klein_resolve",
             "options":[{"value":"obey","label":"遵从指示"},
                        {"value":"nothing","label":"宣言「什么都不会发生」"}],
             "private_info":{"card":{"id":"kleinji_d2"}}},
  "events":[{"seq":5,"type":"klein_given","visibility":"private","to":["p-3","p-1"],
             "data":{"player":"p-3","target":"p-1","card":{"id":"kleinji_d2"}}}] }

// ← r-8 p-1 遵从指示（由被交付者回应；回合仍属于 p-3）：卡牌进命莲寺弃牌堆，伤害公开
{ "protocol":1,"request_id":"r-8","game_id":"g-1","seq":6,"ok":true,
  "state":{"turn":{"player":"p-3","step":"attack"}},"pending":null,
  "events":[{"seq":6,"type":"klein_resolved","visibility":"public",
             "data":{"player":"p-1","card_id":"kleinji_d2","direction":"obey"}},
            {"seq":6,"type":"damage","visibility":"public",
             "data":{"player":"p-1","cause":"card","by":"p-3","amount":1,"after":1}}] }

// ← r-9 增量查询（since_seq=3）：只返回 seq > 3 的事件，state/seq 仍是当前值
{ "protocol":1,"request_id":"r-9","game_id":"g-1","seq":6,"ok":true,
  "events":[ ... 上面 seq 4、5、6 的四个事件 ... ] }
```

后续可以继续：p-3 在攻击步骤选择射程内的目标（`{"type":"attack","targets":["p-1"]}`），或者 `{"type":"pass"}` 结束回合。

