# touranki-core

《幻想郷闘乱記》的权威规则引擎。它持有对局状态、校验动作、执行规则并输出按可见性分层的 JSON；不处理 HTTP、房间、鉴权或界面。

## 边界

```text
浏览器 ──HTTP/WS──> touranki-server ──Go API──> touranki-core
```

Core 负责：

- 对局创建、发牌、回合推进、移动、场所行动、攻击、能力与胜负；
- 随机数、卡组、角色及隐藏状态；
- 从同一套规则枚举合法动作并执行动作；
- 生成公开状态、玩家私有视图和带可见性的事件。

Core 不负责：

- 网络连接、房间列表、会话、超时托管；
- UI 文案、动画或素材；
- 把完整状态交给客户端后再靠前端隐藏。

## 使用

要求 Go `1.27.1`。

```go
package main

import (
    "context"
    tourankicore "touranki-core"
)

func main() {
    core := tourankicore.New(tourankicore.Options{})
    response, err := core.Handle(context.Background(), []byte(`{
      "protocol": 1,
      "request_id": "req-1",
      "game_id": "game-1",
      "action": {
        "type": "create",
        "players": [
          {"id":"p1","name":"灵梦","seat":0},
          {"id":"p2","name":"魔理沙","seat":1},
          {"id":"p3","name":"咲夜","seat":2}
        ],
        "ruleset": {"mode":"normal","abilities":true},
        "seed": 42
      }
    }`))
    _, _ = response, err
}
```

`Handle` 接收一个 JSON 对象并返回一个 JSON 对象。失败动作不会修改状态。

调试 CLI 每行读取一个请求、每行输出一个响应：

```bash
go run ./cmd/touranki-core
```

## 协议

所有字段使用 `snake_case`，当前 `protocol` 为 `1`。

请求信封：

```json
{
  "protocol": 1,
  "request_id": "req-2",
  "game_id": "game-1",
  "from": "p1",
  "action": { "type": "move", "mode": "dice" }
}
```

主要动作：

| `action.type` | 用途 |
| --- | --- |
| `create` | 创建对局并写入玩家、规则与可选种子 |
| `start` | 洗牌、发角色、选择先手并完成开局落位 |
| `move` | 掷骰移动或移动到相邻场所 |
| `area` | 执行当前场所行动 |
| `attack` | 攻击一个或多个合法目标 |
| `ability` | 使用角色能力 |
| `reveal` | 公开自己的角色卡 |
| `respond` | 回应 `pending` 选择 |
| `pass` | 放弃当前可选步骤 |
| `state` | 查询状态，不推进 `seq` |

响应的关键字段：

| 字段 | 含义 |
| --- | --- |
| `seq` | 对局状态版本；成功变更时递增 |
| `state` | 所有人都能看到的公开状态 |
| `views[player].private` | 只允许发给该玩家的角色、能力状态与命莲寺私有记录；没有跨回合手牌 |
| `pending` | 当前阻塞选择；`context` 中的能力来源／骰目和 `private_info` 中的卡牌只给答复者 |
| `events` | 本次动作产生的事件，供日志和动画消费 |

调用方不得自行猜测合法动作。使用：

```go
actions, err := core.LegalActions(gameID, playerID)
```

返回值与请求中的 `action` 同形，可原样提交。枚举和执行共用校验逻辑。

### 命莲寺私有记录

`views[player].private.klein_memory` 逐次保存本人抽到／收到的卡面：
`{seq, direction, card_id, text, judgment?}`。`direction` 为 `drawn` 或 `received`。
收卡者回应后，递卡者和收卡者的本次记录都会补齐
`judgment: {seq, giver, receiver, declaration}`；`declaration` 只记录实际宣言
`obey`／`nothing`，**不表示隐藏身份、真实条件命中或宣言真假**。
未交付、待回应和自留装备等没有宣言的记录不带 `judgment`。重复抽到同一卡牌会保留独立历史，
序列化／重连后仍可查询；第三人和旁观者拿不到他人的私有记录。

### 掷骰与后续选择

- `dice_rolled` 是公开的实际掷骰事件，载荷为 `{player, cause, d4?, d6?, sum, card_id?}`。
  `cause` 为 `move`（包括灵摆的每次投掷与原地重掷）、`setup`（开局落位）、
  `attack`（包括反击与追加攻击）或 `card`（地底蔷薇，附已公开的 `card_id`）。
  单骰攻击只携带实际投掷的骰子，例如火鸟没有 `d6`。
- 每次实际投掷只发布一次，先于目的地选择、攻击反应或伤害；移动／开局合计 7 时，
  产生 `choose_place` 的同一响应已经含有 `dice_rolled`。回应目的地不会再次掷骰或重发该事件。
  灵梦改骰不是一次投掷，不发布新的 `dice_rolled`；后续伤害字段保留修改后的最终骰目。
- `move`、`reroll`、`damage` 仍保留原有骰目字段以支持日志与上下文，不代表新的投掷，
  客户端不得用它们重复播放已收到的 `dice_rolled`。
- 地底蔷薇抽到后通过 `pending.kind = "roll_dice"` 等待持有者主动掷骰：
  `options` 只有布尔 `true`，`allow_pass = false`，提交
  `{"type":"respond","prompt_id":"当前询问 ID","value":true}`。
  等待期间不消耗骰子随机数或造成伤害；合法回应才掷一次，随后按原规则结算。
  合计 7 或对应场所无人时仍公开骰目，但不造成伤害，也不询问目的地。
  这不是 `choose_dice`，玩家不能指定骰目；错误玩家、过期 ID、`false` 或 `pass` 按既有校验拒绝。
- 卡牌续接的 `card`、`owner`、`handler` 保存在内部询问上下文中；对外沿用
  `pending.private_info.card` 给答复者定位卡牌，不公开内部续接参数或隐藏身份。
- 场所抽到的待选择卡在询问期间保留，所有续接完成后才舍弃并发送 `card_resolved`；
  人类村落选择神社卡组时也遵循同一流程。

## 可见性不变量

- `state` 在对局进行中不含隐藏身份、私有卡牌或私有询问内容；进入 `finished` 后公开全员角色卡，供终局结算；
- `views` 必须由 Server 按玩家拆分，不能整包发送；
- `pending.context` 只投影 UI 定位实体符卡／骰具所需的 `ability`、`d4`、`d6`、`move_rolls`，与 `private_info` 一样仅在答复者视图保留；广播响应由 Server 按 `pending.player` 分发；
- `events[].visibility == "private"` 时只发给 `to` 中的玩家；
- 观战查询只返回公开状态和公开事件；
- 同一 `game_id` 的动作必须串行执行。

## 规则与内容

- 卡牌定义：`internal/content/cards.go`
- 角色定义：`internal/content/roles.go`
- 协议 DTO：`internal/proto/`
- 状态模型：`internal/model/`
- 动作执行与合法性：`internal/engine/`
- 规则细节：`internal/rules/`
- 输入场景：`test/scenarios/`

已审核的 45 张卡均可完整结算；两张带 `Pending` 的历史测试夹具不会进入可发牌集合。

胜负检查独立汇总每名玩家满足的条件：阵营胜利不排除满足个人条件的玩家，个人胜利也不排除
满足阵营条件的玩家；永琳按实际跟随目标是否获胜判定，不会自动授予所有野次马胜利。
游戏结束时再补算琪露诺存活、神奈子所在场所等终局条件，既有存活／死亡判定与检查时机不变。
`result.winners` 按座位顺序包含所有胜者；`result.reason` 只是单一结束原因，不限制胜者集合。
同时成立时原因顺序保持 `jiki_all_dead`、`boss_all_dead`、`yajiuma_deaths`、`yajiuma_win`。

## 验证

```bash
go test ./...
```

重点覆盖：

- 失败动作不改变状态；
- 固定种子可复现；
- `LegalActions` 返回的动作可被 `Handle` 接受；
- 私有视图与事件不会泄露给其他玩家；
- `test/scenarios/` 中的完整对局轨迹保持稳定。

## 目录

```text
cmd/touranki-core/   stdin/stdout 调试入口
internal/content/    卡牌与角色数据
internal/engine/     回合状态机和动作执行
internal/model/      权威状态模型
internal/proto/      JSON 编解码与 DTO
internal/rules/      规则计算
internal/store/      对局存储接口及内存实现
test/scenarios/      可复现的黄金场景
```
