# 进度与交接（touranki-core @ go_dev_core）

> 最后更新：2026-09-24 · 本地提交，未推送。配套阅读：[仓库导读](READING.md)。
> 用途：记录当前进度、本轮交付、未完成清单与验证方式；也作为交给其他开发者 review 的入口。
> 本文保留历史决策；§4.9 的第一轮禁攻已由 `6d112b2` 撤销，当前第一轮允许攻击，强制攻击规则同样生效。
> 文中时间、提交、旧 README 示例与原始提取工具均为历史记录；当前协议见[引擎说明](engine.md)，当前素材与构建入口见 [Web 素材指南](https://github.com/HustCAteam/touranki-web/blob/main/docs/assets.md)。除明确链接外，代码路径和命令均相对 Core 仓库根目录。

---

## 1. 这个仓库是什么

**游戏逻辑核心**：规则、状态与内容数据。对外是 **JSON 进、JSON 出** 的 Go 库（`core.go` 的 `New` / `Handle`），也可以直接用 CLI 单独调试。

**不做**：网络与连接、房间/鉴权、UI 渲染、数据库选型 —— 那些属于 `touranki-server` 与 `touranki-web`。

原始约束（引自本仓库最初的注释）：Core 只与 Server 交互；输入是「某玩家做了某操作」，输出是「当前对局状态」；Core 自己持有对局状态（默认内存，可替换）。

---

## 2. 代码结构（分层与依赖方向）

| 包 | 职责 | 允许依赖 |
| :--- | :--- | :--- |
| `internal/model` | 纯数据结构：`Game` / `Player` / `Board` / `Card` / `Role` / `Ruleset` / `Pending` / `Event` / `Deck` | 无（最底层） |
| `internal/rng` | 私密局使用 ChaCha8，显式种子局使用 SplitMix64；随机状态只用于私有存档 | 无 |
| `internal/rules` | 规则求值：伤害、射程、胜利条件、公开限制 | `model` |
| `internal/content` | 内容数据与效果注册：`roles` / `cards` / `places` / `abilities*` / `cardhandlers` / `deal` / `deck` / `Set` | `model`（**不 import engine**） |
| `internal/engine` | 结算：回合步骤机、移动/场所/攻击/死亡/胜负、分辨率、prompt、能力与命莲寺流程、准备 | `content` `model` `rng` `rules` `log` |
| `internal/proto` | 协议 DTO 与编解码：请求、响应、state、views、pending、events、错误码 | `content` `model`（**不 import engine**） |
| `internal/store` | 对局存储接口、内存实现、深拷贝 | `model` |
| `internal/log`（+`logtest`） | zap 封装与测试用日志器 | — |
| `cmd/touranki-core` | JSONL CLI：stdin 一行请求 → stdout 一行响应 | 根包 |
| 根包 `core.go` / `bot.go` | `Handle` / `HandlePlayer`、规则校验、合法动作、按局回收及单席策略入口 | internal |

**根目录的测试**：`core_test.go`（协议级行为）、`core_e2e_test.go`（14 组输入剧本的跨实例确定性）、`scenario_intents_test.go`（剧本的可观察行为）、`legal_actions_test.go`（合法动作枚举）；剧本只保存 `test/scenarios/*.in.jsonl`（见[测试指南](testing.md)）。

### 必须守住的约束（代码注释里以编号引用）

- **D-2 / D-3**：`content` 不得 import `engine`；对外只暴露根包，实现细节留在 `internal/`。
- **G-2 / G-3 / D-5**：能力与卡牌 handler **只能**通过 `content.Effects` 接口改世界（端口声明在 `content` 侧、引擎实现它）；不得直接读写 `*model.Game`，不得自行掷骰。
- **J-2**：协议 DTO 与内部模型各自演进，不共享结构体。
- **S-2**：同一 `game_id` 串行（每局一把锁），不同对局并行。
- **E-6**：请求失败不改变任何状态（引擎在副本上工作，成功才写回）。
- **R-5**：遍历顺序必须确定 —— 发牌、事件顺序都不得依赖 map 迭代顺序。

---

## 3. 数据流

```
JSON 请求
  → proto 解码（信封 + action 校验）
  → core.go 取该 game_id 的锁（S-2）
  → engine.Do：校验 → seq++ → 执行 → run() 帧栈结算 → RNG 状态回写
  → proto.Response：state（公开）+ views[player]（自包含视图）+ pending + events
  → JSON 响应
```

**视角语义**：`viewer` 为空是广播模式（含全部玩家的私有视图，由 Server 按收件人切分）；`viewer` 指定时只含该玩家视角（观战查询则只含公开信息）。私有信息一律不进公开 `state`。玩家入口、增量事件与收件人替换规则见[引擎说明](engine.md#可见性不变量)。以下 §4 为历史记录，旧种子不作为当前版本重放依据。

---

## 4. 本轮交付（2026-09-19，`da86401`）：实物卡面数据入库

### 4.1 数据来源与抽取

历史来源是工作区的 `资源卡/`、`卡面和卡背/`；现已归档到 Web 的[资源卡原件](https://github.com/HustCAteam/touranki-web/tree/main/assets/sources/资源卡/)和[卡面和卡背原件](https://github.com/HustCAteam/touranki-web/tree/main/assets/sources/卡面和卡背/)：

| 素材 | 数量 | 抽取方式 | 结果 |
| :--- | :--- | :--- | :--- |
| 角色卡（卡背黑色，40 张） | 40 | 逐张 OCR；HP 用「HP 标签框定位 + 局部裁剪」单独提取 | HP / 胜利条件 / 通常能力 / 特殊能力全部拿到 |
| 博丽神社卡（红卡） | 15 种 → **16 张** | PSD **文字图层**（逐字精确） | 与规则「各 16 张」吻合 |
| 守矢神社卡（绿卡） | 13 种 → **16 张** | 同上 | 吻合 |
| 命莲寺卡（白卡） | 17 种 → 20 张 | RapidOCR(3×) + tesseract(5×) 双引擎互校 | 张数不设限（按卡面标注，含 DLC） |
| DLC 卡（橙/红/绿各 8） | 24 | 同上 | 已抽取，待随卡包机制接入 |

- 卡组归属由**卡面页眉** OCR 确认：红卡 = 博丽神社、绿卡 = 守矢神社、白卡 = 命莲寺。
- 历史抽取产物（机器可读 + 人工核对清单 + 可复跑脚本）曾位于工作区 `资源卡/_extracted/`：`cards.json`、`roles.json`、`dlc_cards.json`、`REVIEW.md`、`tools/`。当前 JSON 见 [Web 抽取数据](https://github.com/HustCAteam/touranki-web/tree/main/assets/sources/资源卡/_extracted/)，人工记录见[核对清单归档](https://github.com/HustCAteam/touranki-web/blob/main/docs/archive/extraction/review-checklist.md)；旧 `tools/` 名称仅用于追溯历史过程，当前重建使用 [Web 素材指南](https://github.com/HustCAteam/touranki-web/blob/main/docs/assets.md)。
- **交叉验证**：仓库里按规则书录入的 16 个角色 HP 与卡面**逐个一致（16/16）** —— 角色数值本身不是占位，缺的是名单（见 §6）。

### 4.2 代码改动

| 文件 | 改动 |
| :--- | :--- |
| `internal/content/cards.go` | 已审核的 45 张基础卡真实数据与完整效果；另保留 2 张不可发牌的历史测试夹具 |
| `internal/content/deck.go` | 按 `Copies` 展开、只收录 `Dealable()` 卡、顺序确定，不补占位卡 |
| `internal/content/cardhandlers.go` / `kleinhandlers.go` | 普通卡、装备与命莲寺卡的完整结算 |
| `internal/content/roles.go` / `abilities*.go` | 已审核 16 名角色的数据、胜利公开规则与能力 |
| `internal/content/*_test.go` / `internal/engine/*_test.go` | 卡面事实、牌库组成及卡牌/角色行为契约 |
| `test/scenarios/*.in.jsonl` | 可执行输入剧本；输出由当前 Core 重放，不保存完整响应快照 |

已审核的 45 张卡全部进入对应牌库并可完整结算；卡表不再含 `Partial`。需要目标、模式或可选
发动的卡统一走通用 `pending` / `legal_actions`，装备被动与命莲寺条件由 Core 按隐藏真值结算。

当前卡组组成完全由审核卡面的 `Copies` 决定，不发占位卡；两张 `Pending` 历史夹具不进入牌库。

### 4.2b 规则开关的强制与门控（本轮顺带修的三个真问题）

| 问题 | 现象 | 修法 |
| :--- | :--- | :--- |
| `mode: basic` 没有关闭能力 | 当时 README 写「基础规则：无特殊能力」，但引擎只看 `abilities` 开关，`{mode: basic, abilities: true}` 会照常发放能力与回合开始询问 | `Ruleset.Normalize()` 在 `mode == basic` 时强制 `Abilities = false`（Create 时统一归一）；CLI 实测 basic 无能力、无询问，normal 有 `yes_no` 询问；当前契约见[引擎说明](engine.md) |
| `hime_kome_adjust` 没有按人数门控 | 规则限定该选择规则 **3~5 人**，但胜负判定与胜利条件文本在 8 人局也照改（辉夜 3 件 / 小町 2 杀） | 新增 `Ruleset.HimeKomeApplies(playerCount)`，胜负判定（`rules/win.go`）与展示文本（`content.WinConditionText(..., playerCount)`）都用它 |
| （复核结论）引擎指针解引用 | 排查与 ruleset 同族的空指针风险：`validateMove` 已有 `action.Slot == nil` 保护，`applyChoosePlace` / `applyChooseDice` / `applyYesNo` 都有 nil 检查 —— **未发现其它同类缺陷** | 无需修改 |

### 4.3 修正了与卡面冲突的旧数据

- 删除「电锯」：卡面里不存在这张卡（占位期虚构）。
- 「咲夜的怀表」归回**博丽**（卡面为红卡），且卡面是【使用后舍弃】而不是装备。
- 「Servant flier」归回**守矢**（卡面为绿卡）。
- 「歌仙和动物」：按审核卡面实现**范围反转**（只能攻击普通射程外的目标）。

### 4.4 历史迁移设计

1. ~~**占位卡补足 16 张**~~：**已删除**（见 §4.6）。迁移期用占位卡把卡组补到 16 张（保持洗牌消耗的随机数不变），但占位卡没有任何效果 —— 实测在博丽神社有一半的抽牌是「抽到但无效果」，为了能真正试玩，改成只发已实现卡面的卡（张数按 `Copies`）。
2. **夹具卡**：`moriya_pocket_watch`（规则书 Q5 的「可选装备」形态）与 `kleinji-07`（早期协议示例的历史样例）保留给既有单元测试使用，**不参与发牌**，各自带 `Pending` 原因。当时 README 的示例与真实流程已经改用真卡 `kleinji_a2`；现存输入流程见[测试指南](testing.md)。

---

## 4.5 本轮交付（2026-09-19）：命莲寺模型的判定与指示

命莲寺卡组此前只能用协议示例卡 `kleinji-07` 兜底，因为它的模型只有「任意目标受 1 点伤害」。本轮把它换成真实的 17 种 / 20 张卡面。

### 4.5.1 模型扩展（`internal/model/card.go`）

| 字段 | 含义 |
| :--- | :--- |
| `Camps []Camp` | 卡面判定命中的阵营（`A` 系列写「自机或 BOSS 吗？」） |
| `MinHP` / `MaxHP` | 卡面判定的当前 HP 区间（含端点） |
| `Branches []KleinBranch` | 按当前 HP 分段的效果：`MaxHP` 为 0 的那条是兜底分支 |
| `Damage` / `Heal` | 无分段时的固定伤害 / 回复 |
| `ZeroDamageDamage int` | D 系列例外：当前伤害值为 0 时**不回复**，改为受这么多伤害 |
| `GiveEquipment` / `TakeEquipment` | E 系列：判定成立时交给递卡者装备（没有装备则受这么多伤害）/ 不成立时取走递卡者一件装备 |
| `RevealToGiver bool` | 南无三：把角色卡只交给递卡者看 |

`EquipEffect` 同时新增 `TurnStart`：装备卡在自己回合开始时触发的 handler id（法力经典）。
`PromptContext` 新增 `Handler`：卡牌询问的上下文里记下「回应后要回到哪个 handler」。
`EventData` 新增 `Role`（私有 `revealed` 事件里带上被看到的角色）。

**当前规则口径**：收卡者公开宣言「遵从指示」或「什么都不会发生」，但宣言不决定真值；引擎始终按隐藏阵营与当前 HP 结算卡面条件。只有封兽鵺拥有「正体不明之种」且宣言「什么都不会发生」时可以忽略指示。

### 4.5.2 卡面落地与验证

| 卡 | 效果 | 验证 |
| :--- | :--- | :--- |
| `kleinji_a1` / `a2` / `a3`（各 2 张） | 命中指定阵营 → 受 1 点 | `TestKleinji_InstructionCards`（含「阵营不匹配也照宣言结算」） |
| `kleinji_b1` / `b2` | 当前 HP ≤ 12 → 无伤 / ≤ 10 → 回复 1；否则受伤 | 同上（含边界：HP=12 无伤、HP=14 受 1） |
| `kleinji_c1` / `c2` / `c3` | 指定阵营且 HP ≤ 11 → 受 1；否则受 2 | 同上（边界 HP=11 / HP=13） |
| `kleinji_d1` ~ `d4` | 指定阵营：HP ≤ 10~11 → 回复 2，否则回复 1；**伤害值为 0 时改为受 1 点** | 同上（两条分支各一例） |
| `kleinji_e1` / `e2` / `e3` | 判定成立：交给递卡者一件装备（无装备则受 1 点）；不成立：取走递卡者一件装备 | `TestKleinji_EquipmentTransfer`（三个方向） |
| `kleinji_namusam`（南无三） | 只向递卡者公开自己的角色卡，不改变公开状态 | `TestKleinji_RevealToGiver` |
| `kleinji_hourin_scripture`（法力经典） | 装备卡：抽到时可以留在装备区（`yes_no` 询问）；在自己的回合开始时抽一张命莲寺卡并立即交付 | `TestKleinji_HourinScripture`（留下 → 回合开始挂起 `choose_player` → 交付） |

- 发牌组合由 `internal/content/deck.go` 按 `Copies` 展开：`a1/a2/a3` 各 2 张 + 其余 14 种各 1 张 = **20 张**。
- `TestKleinji_DeckIsFullyImplemented` 守住「发出去的每一张都有 handler」。
- 变异验证：把分段判定改成 `current < MaxHP`（边界错位）→ `b1`/`c1` 用例失败；把 `ZeroDamageDamage` 分支短路 → `d1` 用例失败。

### 4.5.3 连带影响：剧本种子重选

牌库或规则变化会改变 RNG 消费，因此输入剧本需要按可观察行为重新驱动，而不是覆盖完整响应快照。
当前做法分成两层：`TestScenarioDeterminism` 用多个全新 Core 验证相同输入完全可复现；
`TestScenarioIntents` 验证每个剧本名声明的行为仍然发生。当前种子以各 `.in.jsonl` 的
`create.seed` 为准。

配套的测试适配：协议层用例不再假定「先手一定是 p-2」（先手由 rng 决定，且先手角色的能力会在回合开始弹询问），改为「从 state 读先手 + 关掉能力窗再断言步骤」；`TestSetup_Modes` 的 7 人局阵营下限放宽到「都有人」（阵营配额未实现，见 §6）。

### 4.5.4 顺带修掉的真问题

| 问题 | 现象 | 修法 |
| :--- | :--- | :--- |
| 回合开始的状态机自跳 | 首版实现的判断写成 `frame.Stage == stageQueue`，而这个分支本身只在 `stageQueue` 时进入，导致 stage 在 `queue` / `turn_start_cards` 之间来回跳、`turn_started` 反复触发（`start` 直接报 `ILLEGAL_ACTION`） | 改成显式的 `switch frame.Stage`：`""` → 发事件并装队列；`queue` → 问能力；`turn_start_cards` → 触发装备卡；队列空了才 `finishStep` |
| 卡牌询问回到错的 handler | 法力经典的「回合开始」效果挂在 `EquipEffect.TurnStart`，但回应询问时引擎按**卡牌主 handler**（`kleinji_no_effect`）继续，效果静默丢失 | `PromptContext.Handler` 记录挂起询问的 handler id（`askCard` 从 runner 的当前 handler 取），`applyCardChoice` 据此回到同一个 handler；`applyCardEffect` 拆出 `applyCardHandler` 供两处复用 |

### 4.6 删除占位补位（「抽到但无效果」清零）

| 项 | 内容 |
| :--- | :--- |
| 问题 | 迁移期 `DeckCards` 会把没实现效果的卡组用占位卡补到 16 张，占位卡没有 handler → 抽到时只记一条 `card handler not implemented` 警告、什么都不发生。博丽卡组只有 8 张已实现卡，因此**一半的抽牌是空转**（试玩时直接可见） |
| 修法 | 删除 `migrationDeckSize` / `placeholderDeck` / `PlaceholderCards()`；卡组只收录 `Dealable()` 的卡，张数完全由 `Copies` 决定（含 DLC） |
| 代价 | 两副卡组张数变化（16→8、16→15）→ 洗牌消耗的随机数再次变化 → 14 组剧本**再次重选种子**（同一套「语义重驱动」流程，见 §4.5.3），当时 README 的会话示例与两个示例回归用例同步更新；当前输入剧本见[测试指南](testing.md) |
| 结果 | 三副卡组都不再有占位卡：博丽 8 / 守矢 15 / 命莲寺 20；日志里不再出现 `card handler not implemented` |

### 4.7 独立 review 后的三处修复（2026-09-19）

用两个只读 reviewer 分别审 core 与 server 的近期改动，core 侧报了 3 条，全部核对为真并修掉：

| 问题 | 现象 | 修法 |
| :--- | :--- | :--- |
| **南无三在协议层丢身份**（P1） | 引擎发的私有 `revealed` 事件带 `Data.Role`，但 `proto.EventData` 没有 `role` 字段 → 投影静默丢弃，递卡者的客户端永远拿不到身份，整张卡对协议消费方等于无效果 | `proto.EventData` 增加 `Role` 并映射；`internal/proto/event_role_test.go` 守住（变异验证：删掉映射即失败） |
| 装备转移重复发事件 | `transferEquipment` 先 `GainEquipment`（已发一条 `equipment_gained`）再补发一条同名事件 → 一次转移出现两条 `equipment_gained`（旧的「出现失误的小恶魔」也有同样写法） | `Effects.GainEquipment(player, cardID, by)` 带上来源，实现只发一条事件；两个 handler 去掉补发的 Emit |
| 法力经典交付重复记抽卡 | 抽卡事件与 `klein_memory` 在「留下/交付」之前发过一次，交付路径又发一次 → 递卡者看到两条 `klein_drawn` | 抽出 `announceKleinDraw`（只在 `kleinGive` 调用一次），`kleinDeliver` 只发交付事件 |

本轮已由收件人专属的 `legal_actions` 取代 `state.turn.legal_attack_targets`；Server 不再复制步骤、射程或能力规则。

### 4.8 超时代打的两个连锁问题（server 侧，core 配合）

| 问题 | 现象 | 修法 |
| :--- | :--- | :--- |
| 候选循环把「被拒」当「成功」 | `applyAction` 在 Core 拒绝动作时返回 nil（它只把 response 回给玩家），server 的候选循环拿返回值当失败信号 → 第一个候选（`pass`）被拒后即判定成功，攻击回退**从不执行**，房间按 1 Hz 反复重试同一个被拒的 pass | `applyAction` 改为返回 `(applied bool, apiErr *Error)`；候选循环按 `applied` 判断 |
| 修复上一条后会永久卡死 | 某些装备或能力改变攻击集合/模式，Server 自行枚举目标会遗漏合法动作 | Core 在收件人视图中返回完整 `legal_actions`；Server 超时与机器人直接选择其中动作，并原样保留 `attack_all` 等字段 |

### 4.9 场地口径确认与「第一轮不能攻击」（2026-09-19）

维护者确认了场地结构：**3 个大场地，每个大场地 2 张场所卡**，同一大场地内两张卡上的玩家可以互殴 ——
这正是引擎现有的 `Ranges`（3 组、每组两张互为射程内，见 `rules/range.go` 的 `InRange`），
因此**结构不用改**；仍是占位值的是**配对关系**（哪两张卡属于同一大场地）与**卡面骰目号码**（见 §6 第 6 条）。

同时按维护者口径补上一条缺失的规则：**第一轮不能攻击**（放置与相认的回合）。

| 项 | 内容 |
| :--- | :--- |
| 实现 | `rules.AttacksAllowed(g)`（`g.Round > 1`）仍是攻击校验的唯一判据；第一轮的 `legal_actions` 不含攻击，并允许正常结束回合 |
| 为什么要共用判据 | 否则会出现死角：持「火の鳥」的玩家「必须攻击」但第一轮不允许攻击，`attack` 与 `pass` 同时非法 → 只能等超时（而代打同样打不出动作）。现在第一轮一定允许 pass |
| 测试 | `TestAttack_FirstRoundRejected`（射程内确实有人，拒绝只可能来自轮次）、`TestAttack_ForcedAttackCanPassInFirstRound`（强制攻击 + 第一轮 → pass 合法且回合能结束）；攻击类剧本前置统一改为「先走完放置回合」（`runTruceRound` / `enterAttackStep`） |
| 剧本 | `s07_attack_basic` 重建（种子 17）：第一轮只放置，攻击发生在第二轮（伤害仍等于骰差） |

### 4.10 场所卡真实数据（号码 + 三大区域）

OPEN-2 的「骰目号码与配对是占位值」这一半结清了。**来源**：《幻想郷闘乱記》中文测评（巴哈姆特，
2012-08-15，逐卡列出「到達場所骰子數」，并在设置段写明三大區域）：

| 场所 | 骰目号码（实测数据） | 旧占位值 |
| :--- | :--- | :--- |
| 博丽神社 | **6** | 2, 8 |
| 守矢神社 | **8** | 5 |
| 命莲寺 | **2, 3** | 4 |
| 人类村落（人間之里） | **4, 5** | 3, 9 |
| 永远亭 | **9** | 6 |
| 魔法之森 | **10** | 10 |

三大區域（= 攻击射程配对，只有同區域的玩家能互相攻击）：

- **命莲寺 + 守矢神社**（旧占位是 命莲寺+守矢 ✓ 恰好一致）
- **博丽神社 + 永远亭**（旧占位 人类村落+博丽 ✗）
- **人类村落 + 魔法之森**（旧占位 永远亭+魔法之森 ✗）

改动：`internal/content/places.go` 的号码与 `Ranges` 换成真值（附来源注释）；新增
`TestKnownPlaces` 把号码与三大區域写成回归断言（改数据必须同时改测试）；14 组剧本按同一套
「语义重驱动」再选一次种子（骰目 → 场所的映射变了）；`s07_attack_basic` 用新配对重建（种子 8）。

本节记录的三项疑问均已在 §4.11 按维护者口径确认并实现：相邻关系使用同一区域配对，
开局按骰目落位，移动掷回原场所时重掷。以下 §4.11 为当前规则。

### 4.11 三条规则按来源改正（2026-09-19）

来源：维护者确认 + §4.10 的 2012 年中文测评；原作是 Shadow Hunters，可交叉印证的部分一并标注。

| 规则 | 原实现 | 改成 | 依据 |
| :--- | :--- | :--- | :--- |
| **相邻** | 「6 格成环」的占位（`diff == 1 \|\| diff == 5`） | **同一个區域里的另一张场所卡**（与射程共用配对） | 维护者口径；实物棋盘只有三大區域的分组，没有环状相邻 |
| **移动** | 骰目落在自己所在场所时**原地不动**（`stay`） | **重掷**：那一次作废（发 `reroll` 事件）并继续掷，直到落到别处；上限 20 次后交给玩家自由选 | 测评原文「必須重新再擲一次骰子直到移動為止（不可以待在同一個場所）」；原作同为「不能留在同一區域」 |
| **开局** | 所有玩家未落位（`slot = -1`），第一轮自己走上去 | **开局落位**：`start` 里按座位顺序每人掷 d4+d6，骰目对应的场所即起始位置；合计 7 由该玩家自己选（`choose_place` 询问） | 测评设置第 (5) 步「每位玩家擲一次骰子，骰數結果為玩家冒險起點（若為七則選擇任意一個場所）」；也解释了「第一轮不能攻击」 |

实现要点：

- 新增 `FramePlacement` 开局落位帧（`setup.go` 的 `stepPlacement` / `placeStartingPlayer`），落位完成后才进
  时间缩短轮或正式回合；落位事件复用 `move` 但带 `cause: "setup"`，前端可区分。
- `rollMove` 里改成「掷骰直到离开当前场所」的循环；`applyMove` 增加 `cause` 参数，`stay` 事件与
  `model.EventStay` 一并删除（协议里不再有原地停留）。
- 落位让「第一轮不能攻击」有了上下文：大家都已在场上，才需要在第一轮禁攻。
- 测试：`TestAdjacent`/`TestInRange` 换成真实配对用例；新增落位相关的 helper（`settlePlacement`）；
  `TestStart_EntersFirstTurn` 断言 `game_started → 每人一条落位 move → turn_started`；
  `fullgame` 驱动改为第一轮不攻击；s04 从「原地」改写成 `s04_move_reroll`。

---

## 4.12 卡面文字人工复核入库（2026-09-22）

来源：`touranki-web` 的卡牌文字审核台（`/card-review`）逐张校订后导出的
`touranki-card-review-2026-09-21.json`（45 张全部 `approved`；人工成果 23 张：17 张改了正文、
10 张改了换行或逐字颜色、2 条审核备注）。导入走 `scripts/build_card_review.py --accept-review <导出>`：
它拒绝缺卡、重复卡、未通过卡以及「纯文本与颜色段不自洽」的条目，写回 `public/card-review.json`
（`schema_version: 3`）。Core 只吃纯文本（`Text` / `Name`）；颜色与换行留在审核清单里供卡面渲染。

| 项 | 内容 |
| :--- | :--- |
| 文本改动 | 20 张卡的 `Text` 对齐复核结果：D 系命莲寺卡补回被 OCR 吃掉/读错的【2】与整段、【1】（`8` → 【2】）、C/E 系的换行、`…·` → `......`、`南无三——`、法力经典删掉行首杂字「1」并把「【装备】」并回正文、`1d6` 写作【1d6】、异变解决整条效果替换等 |
| 新增效果 | `hakurei_incident_resolved`（异变解决）原为「【永远亭】的伤害效果对你无效」（待实现），复核后卡面是**「如果你是自机阵营，你可以立刻公开身份并将伤害值置为【0】」** → 新增 `HandlerHakureiIncidentResolved`（与异变发生共用 `revealCampAndReset`） |
| 卡组 | 异变解决进入可发牌集合 → 博丽 **8 → 9 张**（见 §4.2 的卡组组成），洗牌消耗的随机数变化 → 14 组剧本**第三次重选种子**（当时 `test/README.md` 记录做法，现归档为[测试指南](testing.md)） |
| 引擎测试 | `internal/engine/card_test.go` 新增 `TestHakureiIncidentResolved`：自机抽到 → 公开身份且伤害归零；非自机抽到 → 不公开、伤害不变 |
| 剧本 | s01=12、s02=41、s03=5378、s04=171、s05=527、s06=2430、s07=2540、s08=269、s09=4119、s10=4119、s22=876、s25=303、s27=41；`s20_short_time_round` 改为**政策重写**（旧种子要求的组合约 1e-7 级） |
| 协议测试 | `core_test.go` 的 `createRequestSeed` 与 `cmd/touranki-core` 的会话种子换成 **41**（先手 p-3、第一次移动掷出 7，与 s02 同形） |
| 文档 | README 不再内嵌可复现会话；同一段流程由 `test/scenarios/s02_readme_walkthrough.in.jsonl`、`TestScenarioDeterminism` 与 `TestScenarioIntents` 覆盖 |

### 4.13 规则投影与客户端演出衔接（2026-09-24）

- 沿用已经提交的第一轮攻击与命莲寺先抽后选人流程，不重写这些历史提交。
- 合法动作与执行共用规则判定，Master Spark 全体攻击用显式 `attack_all` 区分；角色、装备、能力续接与胜者集合按审核规则同步。
- 每次真实投掷先发 `dice_rolled`；地底蔷薇通过 `roll_dice` 等待主动回应，卡牌的后续询问完成后才结算弃牌。
- 对外补齐能力进度、攻击免疫与额外回合队列；进行中保留私密边界，终局公开全员角色摘要。
- 剧本只保留输入，以行为意图和跨实例确定性验证；撤除完整响应 golden 与重复 README 会话测试。
- 本地 `go test ./...` 通过；对应 Server 消费权威状态，Web 只负责演出和合法对象交互。

---

## 5. 验证方式

```bash
# 静态检查
gofmt -l .                      # 应无输出
go vet ./...

# 全量测试（含 14 组输入剧本的确定性与行为意图）
go test -race ./...

# 回归用例（本轮修复）
go test -run TestHandle_CreateWithoutRuleset -v .
go test -run TestSetup_DeterministicAcrossRuns -v ./internal/engine/

# 单个剧本
go test -run "TestScenarioIntents/s06_area_human_village" -count=1 .

# 手工回放输入剧本
go run ./cmd/touranki-core < test/scenarios/s02_readme_walkthrough.in.jsonl
```

---

## 6. 已知非本轮范围

| 事项 | 说明 |
| :--- | :--- |
| 历史测试夹具 | `kleinji-07` 与 `moriya_pocket_watch` 仅用于协议/可选装备测试，带 `Pending` 且不参与发牌 |
| 审判员机制 | 困难 / Lunatic 模式会记录 `is_judge` 与 `JudgeCards`，但尚无完整规则效果；本轮审核数据没有补充该机制 |
| 其他角色与 DLC | 本轮权威审核范围是 16 名角色与 45 张基础卡；未审核内容不进入当前规则集 |

### 将来计划（暂不排期）

| 事项 | 说明 |
| :--- | :--- |
| **DLC 卡包** | 24 张 DLC 卡（橙/红/绿各 8）已抽取，现归档为 [dlc_cards.json](https://github.com/HustCAteam/touranki-web/blob/main/assets/sources/资源卡/_extracted/dlc_cards.json)；`Card.Set` 字段与卡包概念已就位，待排期接入 |
| 观战与回放通道 | Core 协议已预留观战查询语义（`viewer` 非对局玩家 → 只返回公开信息） |

---

## 7. 已修与仍待处理的问题

### 已修

0. **规则开关的强制与门控**（`mode: basic` 关闭能力、`hime_kome_adjust` 按 3~5 人门控）—— 见 §4.2b。
1. **`create` 缺少 `ruleset` 的空指针 panic** —— `core.go` 里 `decoded.Action.Ruleset.Ruleset()`
   在判空之前被求值。已改为先判空再取值（省略 / `null` / `{}` 都归一为 `mode: basic`）。
   回归用例：`TestHandle_CreateWithoutRuleset`（root，三种取值 + 建局后必须能 `start`）。
2. **Lunatic 模式发牌不确定** —— `internal/engine/setup.go` 用 `for range map` 洗各阵营池，
   随机流的消费顺序随 map 迭代顺序变化（R-5 违规）。当前从稳定分组中先各抽一名 BOSS 和自机，
   再从混合余池无放回抽样。回归用例：`TestSetup_DeterministicAcrossRuns`。
   两处修复都用「还原注入」验证过：还原后用例分别 panic 与报「角色分配不同」，恢复后全绿。

### 仍然存在

3. 当前只接入已审核的 16 名角色与 45 张基础卡；未审核内容不进入当前规则集。
4. DLC 卡面已提取，但对应规则尚未接入（见 §6）。
5. 困难 / Lunatic 的审判员机制未完成（见 §6）。

---

## 8. 评审要点（给接手的人）

- **依赖方向**：`content` 是否仍然不 import `engine`？handler 是否只通过 `Effects` 改世界？
- **数据出处**：每张卡的 `Text` 应能在卡面上逐字找到；`Copies` 应与卡面张数标注一致；`Deck` 应与卡面页眉一致。
- **`Pending` 的语义**：`Pending` 非空的卡绝不进入发牌；当前仅两张历史测试夹具保留该字段，审核卡均完整实现。
- **命莲寺真值**：公开宣言不是判定来源；引擎按隐藏阵营与当前 HP 结算。开启能力时鵺可宣言「什么都不会发生」忽略指示，但「南无三」仍须向递卡者私下展示身份。
- **阵营配额**：基础、普通与困难按人数抽样；困难整池洗后留一张，极难保证 BOSS 和自机各至少一人。见[发牌规则](engine.md#发牌与移动)。
- **卡牌询问的判据**：`PromptContext.Card` 非空 ⇒ 这条 `choose_player` / `choose_equipment` 属于**卡牌效果**（回交 `applyCardChoice`），否则属于能力或战利品；新增询问时不要绕过这条判据。
- **确定性**：新增的遍历是否都排序？新增的随机消费是否只在 RNG 流上（不得用 `map` 迭代顺序、时间或全局状态）。
- **私有信息**：询问正文、私有视图、私有事件与按人替换的事件载荷是否只对该收件人可见，终局回放是否仍遵守这一限制。
- **测试**：剧本只保存输入；规则变化后同时检查跨实例确定性与剧本声明的可观察行为，不固化完整响应快照。
