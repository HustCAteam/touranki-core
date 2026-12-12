# Core：引擎、协议与验证

[文档导航](README.md) · [项目入口](../README.md)

《幻想郷闘乱記》的权威规则引擎。它持有对局状态、校验动作、执行规则并输出按可见性分层的 JSON；不处理 HTTP、房间、鉴权或界面。

## 边界

```text
浏览器 ──HTTP/WS──> touranki-server ──Go API──> touranki-core
```

Core 负责：

- 对局创建、发牌、回合推进、移动、场所行动、攻击、能力与胜负；
- 随机数、卡组、角色及隐藏状态；
- 从同一套规则枚举合法动作并执行动作；
- 生成公开状态、玩家私有视图和带可见性的事件；
- 按单席可见信息给合法动作排序；是否托管、何时提交由 Server 决定。

Core 不负责：

- 网络连接、房间列表、会话、超时托管；
- UI 文案、动画或素材；
- 把完整状态交给客户端后再靠前端隐藏。

## 使用

以下命令均在 `touranki-core/` 仓库根目录执行。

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
        "ruleset": {"mode":"normal","abilities":true}
      }
    }`))
    _, _ = response, err
}
```

`Handle` 接收一个 JSON 对象并返回一个 JSON 对象，适用于受信任的建局、开局、查询与本地回放。
Go 的 `err` 为 `nil` 时仍要检查响应中的 `ok`；被拒绝的动作不改变存储中的对局。
`core.DeleteGame(ctx, gameID)` 供调用方回收对局，与同局请求串行；重复删除成功，不产生胜者或终局事件。

调试 CLI 每行读取一个请求、每行输出一个响应：

```bash
go run ./cmd/touranki-core
```

## v1 升级与回放

协议仍为 `1`，保留 `waiting`、`running`、`finished` 三个阶段及原动作格式。
建局时请区分两种用途：

| `action.seed` | 建局响应 | 适用场景 |
| --- | --- | --- |
| 省略或 `null` | `seq=1`，有 `game_created`，**不再有 `data.seed`** | 普通对局。Core 用 `crypto/rand` 生成 32 字节初始化私有 ChaCha8 流，不能从请求或事件重建随机序列 |
| 显式 JSON 整数（`int64`，含 `0` 和负数） | `seq=0`，无 `game_created` | 同版重放。保留 SplitMix64，选角色池使用从种子独立派生的流；知道种子即可预测牌序和骰子 |

- 旧 Web 会给空白输入也填上种子，后端无法区分它与手填值。要启用私密局，请同步升级 Web，让留空时省略 `seed`。不要在前端把 `0` 当成空值。
- 回放需自行保存 Core 版本、显式种子、规则、玩家与座次以及完整请求顺序。角色改为无放回随机抽样，旧种子不保证重现原角色、询问或结局；旧剧本用原 Core 回放。更新剧本见[测试指南](testing.md)。
- 玩家动作改走 `HandlePlayer`；不要再透传管理动作、视角或游标。命莲寺宣言的卡号只给递收双方，询问正文只给答复者，广播接入须按[可见性规则](#可见性不变量)分发。
- **不要跨版热载进行中的存档。** 未结算攻击帧由 `triggered` 布尔值改为 `damaged_targets` 人数，旧值无法还原群攻命中数。这是私有存储变化，不是 v1 字段。升级前先在旧版结束对局；默认内存存储不会跨进程保留对局。

## 协议

所有字段使用 `snake_case`，当前 `protocol` 为 `1`。

请求信封（接上面的建局示例）：

```json
{
  "protocol": 1,
  "request_id": "req-2",
  "game_id": "game-1",
  "action": { "type": "start" }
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
| `play_card` | 主动打出一张本人持有的命莲寺手牌；随后按卡面选择装备或交付目标 |
| `ability` | 使用角色能力 |
| `reveal` | 公开自己的角色卡 |
| `respond` | 回应 `pending` 选择 |
| `pass` | 放弃当前可选步骤 |
| `state` | 查询状态，不推进 `seq` |
| `abort` | 预留，尚未实现；提交会被拒绝 |

`create.ruleset` 可以省略、为 `null` 或 `{}`：空模式归一为 `basic`，并强制关闭能力；
其他布尔开关默认为 `false`。`mode` 支持 `basic`、`normal`、`hard`、`lunatic`。
可选开关为 `abilities`、`reveal_condition`、`short_time`、`no_deck_refill`、`hime_kome_adjust`；
其中辉夜 / 小町调整只在 3～5 人局生效。`tourankicore.ValidateRuleset(raw)` 与建局使用相同校验：
允许未知扩展字段，但已知字段不能填 `null`、错误类型或未知模式。
`game_id` 由调用方保证唯一，重复创建返回 `BAD_REQUEST`。3～8 名玩家的 `id` 各不相同；
`seat` 省略时使用该玩家的数组下标，补齐后须恰好覆盖 `0..人数-1`。发牌、落位、邻座、回合与胜者顺序按座位而非请求排列决定。

响应的关键字段：

| 字段 | 含义 |
| --- | --- |
| `seq` | 对局状态版本；成功变更时递增 |
| `state` | 所有人都能看到的公开状态 |
| `views[player].private` | 只允许发给该玩家的角色、能力状态、命莲寺手牌与私有记录；手牌不会投影给其他玩家或观战者 |
| `pending` | 当前阻塞选择；`context` 中的能力来源／骰目和 `private_info` 中的卡牌只给答复者 |
| `events` | 按视角和游标筛选的有序事件；`HandlePlayer` 只返回本次动作的增量 |

### 玩家动作与选择

Server 从已认证会话设置 `from` 和所属 `game_id`，调用 `core.HandlePlayer(ctx, req)`。
只接受 `move`、`area`、`attack`、`play_card`、`ability`、`reveal`、`respond`、`pass`。
`create`、`start`、`state`、`abort` 以及带 `action.viewer` 或 `action.since_seq` 的玩家请求均被拒绝，
即使填的是空串、`0` 或 `null`。终局后只可查询，不能再操作。

调用方不得自行猜测合法动作。使用：

```go
actions, err := core.LegalActions(gameID, playerID)
```

返回值与请求中的 `action` 同形；Server 按席下发为 `legal_actions`。只在同一决策窗口原样提交，
保留 `prompt_id`、`attack_all`、嵌套 `params`、`slot:0`、`value:false` 等字段。
没有操作权时列表为空。枚举不试跑效果、不读取未来骰目；查询、枚举和拒绝动作都不推进随机流。

- 有 `pending` 时，优先由 `pending.player` 操作，不一定是回合玩家。按当前 `prompt_id`、`options[].value` 提交 `respond`；只在合法列表出现时才能 `pass` 或 `reveal`。整数选项与骰面不接受小数、溢出或 `null`；`choose_dice` 的 `value` 是 `{die, face}`，四面骰只允许 1～4，六面骰只允许 1～6。
- `private.abilities[].usable` 表示当前能主动发动，不等于拥有该能力。被动、改骰、反击、早苗的替代回复及小町再攻没有直接 `ability` 入口。主动技能枚举完整 `params`（值为字符串），也接受按追问顺序提供的合法前缀；不能跳过前面的选择、夹带额外参数或用 `respond.params` 补写效果。
- 角色技能通常要求能力开启、本人存活且已公开。暗置鵺不能发动恨弓，连无参追问也不会触发；先合法 `reveal`，再取新的合法动作。首次选其他存活者 `target` 和 `option`（`damage` 或 `heal`），以后只选 `target`。鵺暗置时的命莲寺豁免不开放其他技能。
- 琪露诺濒死时通过询问接受自救才公开并归零，拒绝则正常死亡，不能另发 `reveal` 绕过。开启 `reveal_condition` 时，持御柱的神奈子可在回合开始收到 `yes_no`（`context.reason=kanako_reveal`），可拒绝。
- `tourankicore.NewBotPolicy().Rank(view, mode)` 按优先次序返回原合法动作数组的下标。`DecisionView` 只传同一版公开状态、该席私有视图、本人可见询问、规则、合法动作及该席记忆。机器人用 `Competitive`，真人超时用 `Conservative`；排序不会提交动作或消耗对局随机数。

完整字段定义见[请求 DTO](../internal/proto/request.go)、[响应 DTO](../internal/proto/response.go)、
[公开状态](../internal/proto/state.go)、[私有视图](../internal/proto/view.go)和[待处理选择](../internal/proto/pending.go)。

### 错误码

| `error.code` | 含义 |
| --- | --- |
| `BAD_REQUEST` | JSON / 信封不合法、缺字段或重复建局 |
| `UNKNOWN_GAME` | `game_id` 不存在 |
| `GAME_FINISHED` | 对局已结束，不能再变更 |
| `NOT_YOUR_TURN` | 不是该玩家的操作窗口 |
| `ILLEGAL_ACTION` | 时机或参数不合法 |
| `NO_PENDING` | 当前没有等待中的选择 |
| `WRONG_PROMPT` | `prompt_id` 不匹配 |
| `INVALID_OPTION` | 取值不在选项中 |
| `INTERNAL` | 内部错误；细节不向玩家暴露 |

映射定义见[错误 DTO](../internal/proto/errors.go)与[Core 门面](../core.go)；拒绝动作不改变状态。


### 命莲寺私有记录

`klein_resolved` 只发一条公开宣言，公开 `data` 保留 `player` 和 `direction`；
只有递卡者和收卡者的版本有 `card_id`，旁人即使终局后补看历史也拿不到该卡号。
`klein_resolve` 只向收卡者提供合法宣言。普通角色有指示只能 `obey`，无事发生只能
`nothing`；不在选项中的回复返回 `INVALID_OPTION`，不推进结算。按当前 HP、阵营和双方装备
选择卡面分支：例如 E 类未命中但递卡者有装备时仍须取装备，交付「法力经典」则无事发生。
开启能力的封兽鵺无须公开即可选择遵从或无视，但「南无三」对所有人都只有 `obey`，
只向递卡者发送含角色身份的私有 `revealed`，不会因此公开收卡者。

`views[player].private.klein_memory` 逐次保存本人抽到／收到的卡面：
`{seq, direction, card_id, text, judgment?, held?}`。`direction` 为 `drawn` 或 `received`。
`drawn` 记录的 `held` 明确表示该次抽取的副本是否仍在本人手牌中；
直接抽牌交付、已交付、自留装备及死亡弃牌为 `false`，`received` 不带该字段。
手牌区可据此隐藏仍在手中的同次抽牌记录，而不误隐藏以前收到的同名牌。
收卡者回应后，递卡者和收卡者的本次记录都会补齐
`judgment: {seq, giver, receiver, declaration}`；`declaration` 只记录实际宣言
`obey`／`nothing`，**不表示隐藏身份、真实条件命中或宣言真假**。
未交付、待回应和自留装备等没有宣言的记录不带 `judgment`。重复抽到同一卡牌会保留独立历史，
序列化／重连后仍可查询；内部待处理选择保存本次抽牌和收牌记录的索引，
同名手牌按抽取顺序消费，宣言补入对应实例。内部索引不进入客户端协议，
第三人和旁观者拿不到他人的私有记录。

`pending.private_info.held` 明确表示当前答复者正在操作的卡是否仍属于其持久手牌。
从手牌打出、尚未选定交付对象或装备时为 `true`；直接抽牌与收卡者的待处理牌为 `false`，
即使本人另持同名卡也不复用旧实例。该标记随 pending 保存的来源投影，不随其他动作的 seq 改变，
刷新或重连后仍一致；只给答复者，不公开内部来源、抽牌或收牌索引。


### 掷骰与后续选择

- `dice_rolled` 是公开的实际掷骰事件，载荷为 `{player, cause, d4?, d6?, sum, card_id?, ability?}`。
  `cause` 为 `move`、`setup`（开局落位）、`attack`（包括反击与追加攻击）、
  `card`（地底蔷薇，附已公开的 `card_id`）或 `ability`（核反应失控，附 `ability`）。
  每次实际投掷只发布一次，先于选择、反应或伤害；火鸟仅掷四面骰，没有 `d6`。
- 开局合计 7 可任选起点。移动合计 7 或连续 20 次掷回原地时任选非原地，保留末次真实骰面；
  每次掷回原地都发 `reroll`。灵摆独立投两组，按首次出现的目的地去重，单格直接移动，多格才问
  `choose_place`。回答沿用已掷骰目，不重掷。
- 灵梦可以 `pass` 放弃改骰且不扣次数；改骰本身不发新 `dice_rolled`，后续伤害用最终骰面。
  空的「核反应失控」无参发动，掷一次、记一次，即使落空也公布骰目。随后在 `context.reason=post_roll`
  的询问中用 `respond` 选 `apply` 或 `prevent`；不接受客户端预填 `params.d4`、`d6` 或 `option`。
- `move`、`reroll`、`damage` 仍保留原有骰目字段以支持日志与上下文，不代表新的投掷，
  客户端不得用它们重复播放已收到的 `dice_rolled`。
- 地底蔷薇抽到后通过 `pending.kind = "roll_dice"` 等待持有者主动掷骰：
  `options` 只有布尔 `true`，`allow_pass = false`，提交
  `{"type":"respond","prompt_id":"当前询问 ID","value":true}`。
  等待期间不消耗骰子随机数或造成伤害；合法回应才掷一次，随后按原规则结算。
  合计 7 或对应场所无人时仍公开骰目，但不造成伤害，也不询问目的地；
  这两种情况及命中者全部免疫时，改用新的 `prompt_id` 等待抽卡者确认弃牌。
  这不是 `choose_dice`，玩家不能指定骰目；错误玩家、过期 ID、`false` 或 `pass` 按既有校验拒绝。
- 卡牌续接的 `card`、`owner`、`handler` 保存在内部询问上下文中；对外沿用
  `pending.private_info.card` 给答复者定位卡牌，不公开内部续接参数或隐藏身份。
- 场所抽到的待选择卡在询问期间保留，所有续接完成后才舍弃并发送 `card_resolved`；
  人类村落选择神社卡组时也遵循同一流程。

### 未生效的神社卡

博丽神社、守矢神社及人类村落选取这两副牌时，先公开 `card_drawn`。没有可接收装备的玩家、
无人可治疗、伤害值已是指定值、未满足阵营／HP／公开条件、全部免疫或投骰落空等情形，
由抽卡者收到 `pending.kind = "discard_card"`。`text` 说明本次未生效的原因，
`private_info.card` 是这张牌的 `{id, text}`，`held: false`；它暂留在场所行动中，
不加入持久手牌或弃牌堆。旁人只能看到公开抽卡和等待信息。

唯一选项是 `{"value":"discard","label":"弃牌"}`，`allow_pass: false`。玩家、机器人和超时托管
都用 `{"type":"respond","prompt_id":"当前询问 ID","value":"discard"}`，不能用 `pass`、
`reveal` 或 `play_card` 代替。查询和重连保留同一询问；合法答复才把牌放入原牌堆的弃牌区，
公开一次 `card_resolved` 并结束场所行动，不重抽、不重掷、不重新执行效果。
此时事件仅以 `data.reason = "ineffective"` 标明未生效，不公开具体原因。「刨冰」「异变解决」「异变发生」
选择不公开也产生相同的公开记录，避免旁观者反推身份。永远亭的治疗只要实际掷骰，即使未生效也公开该次六面骰结果。

已装备、至少一个效果实际生效（例如只回复自己）、主动拒绝可选效果，或正常处理命莲寺卡，
均不追加此询问。空牌堆且禁止补堆时没有抽到牌，也不产生待弃牌。

## 可见性不变量

正常模式下，`state` 在对局中不含隐藏身份、私有卡牌或询问正文；`finished` 公开全员角色摘要，
**不公开手牌、私有记录或随机流**。私密局的随机状态只存于 Core 存档，不写入响应、事件、错误或日志。

`state.decks[id].discard_cards` 仅在 `discard_visible` 为 `true` 且弃牌堆非空时提供。
卡号按进入弃牌堆的先后排列，保留重复副本；补堆后原弃牌记录清空，只展示当前堆内的牌。
命莲寺不提供弃牌内容。

`Handle` 的 `action.since_seq` 默认是 `0`，只取 `seq > since_seq` 的事件，省略时通常是整局历史。
`HandlePlayer` 自动使用提交前的 `seq`。同一操作可能有多条同号事件，必须按顺序全部处理，不能按 `seq` 去重。

- 单人查询：用 `{"type":"state","viewer":"p1","since_seq":3}` 指定视角。玩家只收到自己的 `views` 项和可见事件，卡号已按收件人处理。非玩家为观战者，`views` 为空且只有公开事件。
- `viewer` 非空但并非答复者时，`pending` 只标明 `prompt_id`、`player`、`kind` 等等待信息，`text` 为空、`options` 为 `[]`，没有 `context` 或 `private_info`。答复者的 `context` 按需含 `ability`、`reason`、`player`、`amount`、`effect`、`targets`、`attack_all` 及已掷出的 `d4`、`d6`、`move_rolls`，不含内部处理器和任意参数。
- **空 `viewer` 是给 Server 的广播视图，不是观战。** `HandlePlayer` 也返回这种视图。Server 只能向本人下发 `views[id].private`；完整 `pending` 只发给 `pending.player`，其他人只见 `waiting_for`。
- 广播事件逐条按游标及可见性过滤，`visibility:"private"` 仅给 `to` 中的玩家。再用该事件在**本批原始 `events` 数组中的零起始下标**查 `views[id].event_overrides`，命中时用完整替换项代替原事件。不能用 `seq`、过滤后的下标或卡号匹配，也不追加第二条宣言或转发替换表。

## 规则与内容

- 卡牌定义：`internal/content/cards.go`
- 角色定义：`internal/content/roles.go`
- 协议 DTO：`internal/proto/`
- 状态模型：`internal/model/`
- 动作执行与合法性：`internal/engine/`
- 规则细节：`internal/rules/`
- 输入场景：`test/scenarios/`

已审核的 45 张卡均可完整结算；两张带 `Pending` 的历史测试夹具不会进入可发牌集合。

### 发牌与移动

基础、普通与困难按[人数分配表](../internal/content/deal.go)从各阵营无放回抽样；
3、4 人先排除小町与永琳。困难多抽一名野次马，整池洗牌后留下最后一张，留下的未必是野次马。
极难先抽一名 BOSS、一名自机，再从所有剩余角色混池抽足，3 人时排除小町。
牌堆按卡面副本数洗牌，补堆时同名副本都保留；`no_deck_refill` 禁止补堆。
骰子及洗牌使用无偏抽取，不排除同点、连号或连续相同结果。

### 攻击、死亡与胜负

- 第一轮即可攻击。普通攻击以 `|d4-d6|` 为基础，火鸟以 `d4` 为基础，再叠加装备修正，最后逐目标计算免疫与承伤。同点基础为 0，三件 +1 装备各自有效、可叠至 +3；冈格尼尔 +2 仍限已公开的自机或蕾米莉亚。负修正和减伤可以降至 0。妖梦裸反击不使用装备。
- 普通攻击只填一名 `targets`。装备 Master Spark 另可选 `attack_all:true`，须列出全部合法的其他目标，不可重复；请求顺序不限。全体共用一组骰，按座位结算其他人，最后才是自身。自伤不会触发对自己的反击，也不计自己击杀。普通攻击和这些装备不以角色技能开启或公开为通用前提；魔理沙的同名角色技能则要求公开。
- 主动公开看**当前伤害值**，不是累计受伤或剩余体力。魂魄妖梦限 **4、5、6、8、9**，7 点或 10 点以上不行；蕾米莉亚须 **≥ 9**。即使关闭 `reveal_condition`，真人、电脑、刨冰和异变解决等可选公开也遵守这两项限制。两人都可凭装备神枪「冈格尼尔」突破限制，蕾米莉亚本回合实际受到「Servant flier」伤害也可提前公开。「觉的第三只眼睛」等强制公开不受主动限制，已公开者回复后不会重新暗置。
- 已公开、能力开启且仍存活的蕾米莉亚在攻击及反应结清后，按本次攻击**实际造成正伤害的其他玩家人数 × 2** 一次回复。免疫、全额减伤、自伤、他人反击与牌伤不计；无人受伤不发回复，致死自伤不能靠吸血复活。`heal.amount` 是技能值，`after` 是最低为 0 的剩余伤害。例如初伤 5、两人及本人各受 1，回复 4 后剩 2。
- 首具死亡不会截断同一效果。依次处理伤害、反击、濒死自救与逐人战利品，询问可跨请求续接。整批死亡及最外层攻击的吸血结清后才判胜，先于可选的小町再攻；没有未决伤害链时装备获胜仍即时生效。永远亭的镜像选择不会重复推进场所。回合玩家死亡后跳过其余步骤并取消本人的额外回合，其他存活者的额外回合仍按队列执行。
- 辉夜通常需持有至少 4 件装备；小町通常要在已有至少 `⌊人数 / 3⌋` 人死亡后再以本人攻击击杀。开启 `hime_kome_adjust` 且为 3～5 人时，改为辉夜至少 3 件、小町本人攻击击杀至少 2 人。永琳默认跟随右邻，换边后跟随左邻，均按固定座位，不跳过死者；本人 `role_card.win_condition` 随之更新。

每局只产生一种胜方。自机全灭、BOSS 全灭、第三名野次马退场同时触发时，依次取首个成立的阵营条件。
终局先计入琪露诺存活、神奈子所在场所等独立个人条件，再判断永琳的邻座。若已有个人胜者，永琳只能跟随其中的邻座同胜。例如琪露诺存活且 BOSS 全灭时，跟随自机的永琳落败；跟随琪露诺则同胜。若没有其他个人胜者，永琳跟随胜出阵营的成员时仍按个人条件独胜，不与阵营混列。
只要有野次马达标，`result.reason` 就是 `yajiuma_win`，`result.winners` 仅列出达标的野次马，可以多人同胜。
否则只列唯一获胜阵营的所有成员（含已退场者），原因分别为 `jiki_all_dead`、`boss_all_dead` 或 `yajiuma_deaths`。
困难局留给审判员的角色不参战；缺席的阵营不计全灭，也不能获胜。全员退场且没有任何阵营或个人达标时，
对局结束，`reason` 为 `no_survivors`，胜者列表为空。
胜者按座次排列，`game_over` 的原因和名单与 `result` 一致。

## 验证

```bash
go test ./...
```

重点覆盖：

- 失败动作不改变状态；
- 同版本显式种子可复现，私密局不泄露随机状态；
- `LegalActions` 返回的动作可原样交给 `HandlePlayer`；
- 私有视图与事件不会泄露给其他玩家；
- `test/scenarios/` 中的 14 组输入既可重复回放，又符合各自的行为断言。

## 目录

```text
cmd/touranki-core/   stdin/stdout 调试入口
internal/bot/        单席可见信息下的策略排序
internal/content/    卡牌与角色数据
internal/engine/     回合状态机和动作执行
internal/model/      权威状态模型
internal/proto/      JSON 编解码与 DTO
internal/rules/      规则计算
internal/rng/        私密与显式种子随机流
internal/store/      对局存储接口及内存实现
test/scenarios/      可复现的输入场景
```

## 注意事项与已知限制

- 默认内存存储，CLI 退出后对局不会保留；Core 不鉴权，调用方必须保证玩家身份真实并按收件人分发。
- CLI 走受信任的 `Handle`，默认空视角已含所有人的私有视图；`--debug` 还会在 `state` 暴露未公开身份与 HP，仅供本地调试。每行请求上限 1 MiB，日志写入 stderr。
- 当前规则集仅接入已审核的 16 名角色与 45 张基础卡；DLC 与其他未审核角色尚未接入。
- 困难 / Lunatic 的审判员机制只记录身份和卡牌，完整规则效果尚未完成；详见[进度与历史决策](PROGRESS.md)。
- `abort` 是预留动作，尚未实现，不能用来结束对局。

源码阅读见[仓库导读](READING.md)，输入剧本与测试维护见[测试指南](testing.md)。
素材与提取来源归档在 [Web 原始素材](https://github.com/HustCAteam/touranki-web/tree/main/assets/sources/)，收录不等于取得再分发或商用许可。
