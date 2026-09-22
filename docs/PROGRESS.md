# 进度与交接（touranki-core @ go_dev_core）

> 最后更新：2026-09-19 · 本地提交，未推送。配套阅读：`docs/READING.md`（仓库导读）
> 用途：记录当前进度、本轮交付、未完成清单与验证方式；也作为交给其他开发者 review 的入口。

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
| `internal/rng` | 可序列化随机流 `mulberry32-v1`（splitmix64 播种） | 无 |
| `internal/rules` | 规则求值：伤害、射程、胜利条件、公开限制 | `model` |
| `internal/content` | 内容数据与效果注册：`roles` / `cards` / `places` / `abilities*` / `cardhandlers` / `deal` / `deck` / `Set` | `model`（**不 import engine**） |
| `internal/engine` | 结算：回合步骤机、移动/场所/攻击/死亡/胜负、分辨率、prompt、能力与命莲寺流程、准备 | `content` `model` `rng` `rules` `log` |
| `internal/proto` | 协议 DTO 与编解码：请求、响应、state、views、pending、events、错误码 | `content` `model`（**不 import engine**） |
| `internal/store` | 对局存储接口、内存实现、深拷贝 | `model` |
| `internal/log`（+`logtest`） | zap 封装与测试用日志器 | — |
| `cmd/touranki-core` | JSONL CLI：stdin 一行请求 → stdout 一行响应 | 根包 |
| 根目录 `core.go` | **唯一对外门面**：`New` / `Handle`、每局锁、创建与分发、错误码映射 | 全部 internal |

**根目录的测试**：`core_test.go`（协议级行为）、`core_e2e_test.go`（14 组黄金剧本回放）、`readme_example_test.go`（README 示例逐行复现）；剧本数据在 `test/scenarios/*.in.jsonl` / `*.out.jsonl`（`test/README.md` 说明运行与固化流程）。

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

**视角语义**：`viewer` 为空是广播模式（含全部玩家的私有视图，由 Server 按收件人切分）；`viewer` 指定时只含该玩家视角（观战查询则只含公开信息）。私有信息一律不进公开 `state`。

---

## 4. 本轮交付（2026-09-19，`da86401`）：实物卡面数据入库

### 4.1 数据来源与抽取

素材在仓库外（`../资源卡/`、`../卡面和卡背/`）：

| 素材 | 数量 | 抽取方式 | 结果 |
| :--- | :--- | :--- | :--- |
| 角色卡（卡背黑色，40 张） | 40 | 逐张 OCR；HP 用「HP 标签框定位 + 局部裁剪」单独提取 | HP / 胜利条件 / 通常能力 / 特殊能力全部拿到 |
| 博丽神社卡（红卡） | 15 种 → **16 张** | PSD **文字图层**（逐字精确） | 与规则「各 16 张」吻合 |
| 守矢神社卡（绿卡） | 13 种 → **16 张** | 同上 | 吻合 |
| 命莲寺卡（白卡） | 17 种 → 20 张 | RapidOCR(3×) + tesseract(5×) 双引擎互校 | 张数不设限（按卡面标注，含 DLC） |
| DLC 卡（橙/红/绿各 8） | 24 | 同上 | 已抽取，待随卡包机制接入 |

- 卡组归属由**卡面页眉** OCR 确认：红卡 = 博丽神社、绿卡 = 守矢神社、白卡 = 命莲寺。
- 抽取产物（机器可读 + 人工核对清单 + 可复跑脚本）在 `../资源卡/_extracted/`：`cards.json`、`roles.json`、`dlc_cards.json`、`REVIEW.md`、`tools/`。
- **交叉验证**：仓库里按规则书录入的 16 个角色 HP 与卡面**逐个一致（16/16）** —— 角色数值本身不是占位，缺的是名单（见 §6）。

### 4.2 代码改动

| 文件 | 改动 |
| :--- | :--- |
| `internal/content/cards.go` | 45 张基础卡的真实数据：卡名、卡面文本、种类（`once` / `equipment`）、张数；效果未实现的卡用 `Pending` 标出 |
| `internal/content/deck.go`（新） | 发牌组合：按 `Copies` 展开、只收录 `Dealable()` 的卡、顺序确定；迁移期用占位卡补足 16 张（见 4.4） |
| `internal/content/cardhandlers.go` | 实现 7 张卡面效果 + 三张 `+1` 装备的被动 |
| `internal/model/card.go` | `Card` 新增 `Set`（卡包）、`Copies`（张数）、`Pending`（不可发牌的原因）、`Partial`（部分实现说明）+ `Dealable()` |
| `internal/content/roles.go` | handler id 常量表换成真实卡对应的 7 个 |
| `internal/content/cards_test.go` | 重写：字段完整性、卡面事实抽查、卡组归属、发牌组合、装备被动、场所号码 |
| `internal/engine/area_test.go` | 按真实卡组修正两处「占位期假设」（守矢卡不全是装备 → 用例改为钉死卡组） |
| `test/scenarios/s06_human_village.out.jsonl` | 随抽牌结果更新（24 处改动已逐路径核对，全部是「抽到的卡变了」的连锁） |

已实现的卡面效果（`cardhandlers.go`），共 **14 张**：

- 无需目标：酒（回复 2）、审判（其他玩家各受 2）、咲夜的怀表（追加一个回合）、琪露诺的刨冰（公开身份并把伤害值置 0）、觉的第三只眼睛（BOSS 除封兽鵺外必须公开）、地底蔷薇（骰目对应场所全体受 3）、异变发生（BOSS 公开并归零）；
- 需要目标（走引擎的卡牌询问）：永远亭的治疗（选一名其他玩家回复 1d6）、永远亭的医疗事故（选一名玩家把伤害值调到 7）、Servant flier（选一名玩家受 2 点、自己回复 1 点）、出现失误的小恶魔（选一名其他玩家交出一件装备；无装备则自己受 1 点）、帕秋莉的大魔法（选一名其他玩家，双方各受 2 点）、诅咒的毒人偶（选一名其他玩家，六面骰 1~4 对方受 3 / 5~6 自己受 3）、辉夜的宝物收集（选场上的一件装备据为己有）；
- 装备被动：扩展御柱 / 死神镰刀 / 绯想之剑 `+1`；凤翼天翔（强制攻击，`Partial`）、歌仙和动物（近似攻击射程内全体，`Partial`）。

配套的引擎改动（「卡牌目标询问」）：

| 文件 | 改动 |
| :--- | :--- |
| `internal/content/handler.go` | `Effects` 端口新增 `AskCardPlayer` / `AskCardEquipment`（卡牌询问与能力询问相互独立） |
| `internal/engine/resolve.go` | 实现两个询问：挂起 `choose_player` / `choose_equipment`，上下文记 `Context.Card`（回答者即效果发起者 `pending.Player`） |
| `internal/engine/prompts.go` | 新增 `applyCardChoice`：把选择作为 `target` 交回同一张卡的 handler；`choose_equipment` 按 `Context.Card` 区分卡牌询问与战利品询问 |
| `internal/engine/ability.go` | `choose_player` 回应按 `Context.Card` 分流：卡牌询问走 `applyCardChoice`，能力询问仍交回能力 |
| `internal/engine/area.go` | 区域抽到的卡**不再预选目标**（原先把抽卡者当 target 传入，导致需要目标的卡直接对自己结算） |
| `internal/engine/card_test.go`（新） | 7 张卡逐张验收：抽牌 → 出现 `choose_player` / `choose_equipment` 询问 → 回应 → 断言效果；另覆盖「唯一候选不提问」 |

当前卡组组成**完全由卡面的 `Copies` 决定，不发任何占位卡**：博丽 **8 张（7 种，效果未落的见 §6）**、守矢 **15 张（12 种）**、命莲寺 **20 张（17 种）**。卡组不足 16 张是「只发能结算的卡」的直接结果；抽空后按规则洗弃牌补充（山切れ）。

### 4.2b 规则开关的强制与门控（本轮顺带修的三个真问题）

| 问题 | 现象 | 修法 |
| :--- | :--- | :--- |
| `mode: basic` 没有关闭能力 | README 4.3 写「基础规则：无特殊能力」，但引擎只看 `abilities` 开关，`{mode: basic, abilities: true}` 会照常发放能力与回合开始询问 | `Ruleset.Normalize()` 在 `mode == basic` 时强制 `Abilities = false`（Create 时统一归一）；CLI 实测 basic 无能力、无询问，normal 有 `yes_no` 询问 |
| `hime_kome_adjust` 没有按人数门控 | 规则限定该选择规则 **3~5 人**，但胜负判定与胜利条件文本在 8 人局也照改（辉夜 3 件 / 小町 2 杀） | 新增 `Ruleset.HimeKomeApplies(playerCount)`，胜负判定（`rules/win.go`）与展示文本（`content.WinConditionText(..., playerCount)`）都用它 |
| （复核结论）引擎指针解引用 | 排查与 ruleset 同族的空指针风险：`validateMove` 已有 `action.Slot == nil` 保护，`applyChoosePlace` / `applyChooseDice` / `applyYesNo` 都有 nil 检查 —— **未发现其它同类缺陷** | 无需修改 |

### 4.3 修正了与卡面冲突的旧数据

- 删除「电锯」：卡面里不存在这张卡（占位期虚构）。
- 「咲夜的怀表」归回**博丽**（卡面为红卡），且卡面是【使用后舍弃】而不是装备。
- 「Servant flier」归回**守矢**（卡面为绿卡）。
- 「歌仙和动物」：卡面是**范围反转**（可打领域外、不能打领域内），当前近似为「攻击射程内全体」，已用 `Partial` 标注，待新射程规则实现后替换。

### 4.4 迁移期的两个临时设计（有 TODO 标注，收尾时删除）

1. ~~**占位卡补足 16 张**~~：**已删除**（见 §4.6）。迁移期用占位卡把卡组补到 16 张（保持洗牌消耗的随机数不变），但占位卡没有任何效果 —— 实测在博丽神社有一半的抽牌是「抽到但无效果」，为了能真正试玩，改成只发已实现卡面的卡（张数按 `Copies`）。
2. **夹具卡**：`moriya_pocket_watch`（规则书 Q5 的「可选装备」形态）与 `kleinji-07`（第 5.4 节协议示例的历史样例）保留给既有单元测试使用，**不参与发牌**，各自带 `Pending` 原因。README 的示例与真实流程已经改用真卡 `kleinji_a2`。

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

**规则要点（`internal/content/kleinhandlers.go` 的注释与实现一致）**：收卡者自行判断卡面条件，然后宣言「遵从指示」或「什么都不会发生」；**引擎不校验宣言与真值是否一致**——否则会泄露收卡者的阵营，封兽鵺的「撒谎」也就无法表达。因此 handler 只在「遵从」时结算，且按**卡面写的分支**（阵营 / HP 分段）取值。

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

命莲寺卡组从 16 张（占位）变成 20 张真卡后，洗牌消耗的随机数增加，**整条随机流后移**，14 组剧本与一批种子测试同时漂移。因为剧本名字本身就是「骰目 7 选点」「掷出本场所号码原地不动」这类断言，直接覆盖 golden 会把剧本意图悄悄改掉，所以处理方式是：

1. 用「语义重驱动」为每个剧本重找一个种子：逐行保持 `ok` / 错误码 / pending 种类 / **本行新增事件类型**与旧版一致；`choose_place` 的选项按**地点名**重映射（槽位号会变），行动者按「旧局面的对应玩家」重映射（`from` 会换人）；新局面多出来的询问（新卡带来的法力经典留牌询问、先手角色带来的能力窗）按固定政策消化。
2. `s27_error_cases`（错误用例）不适用上述办法（它依赖「谁不是当前回合玩家」这类细节），改为**按实时局面自适应重建**：同一个剧本里八种错误码仍然逐条触发（`BAD_REQUEST` / `UNKNOWN_GAME` / `NOT_YOUR_TURN` / `WRONG_PROMPT` / `INVALID_OPTION` / `NO_PENDING` / `ILLEGAL_ACTION` / `BAD_REQUEST`）。
3. 新种子与主要数值（§4.5.3 那一轮的）：s01=1、s02=9、s03=3、s04=26、s05=7、s06=14、s07=30、s08=3、s09=7、s10=7、s20=2、s22=2、s25=9、s27=3；**§4.6 删掉占位卡后又重选过一轮**（见该节），当前种子以 `test/scenarios/*.in.jsonl` 的 `create.seed` 为准。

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
| 代价 | 两副卡组张数变化（16→8、16→15）→ 洗牌消耗的随机数再次变化 → 14 组剧本**再次重选种子**（同一套「语义重驱动」流程，见 §4.5.3），README §6 示例与两个示例回归用例同步更新 |
| 结果 | 三副卡组都不再有占位卡：博丽 8 / 守矢 15 / 命莲寺 20；日志里不再出现 `card handler not implemented` |

### 4.7 独立 review 后的三处修复（2026-09-19）

用两个只读 reviewer 分别审 core 与 server 的近期改动，core 侧报了 3 条，全部核对为真并修掉：

| 问题 | 现象 | 修法 |
| :--- | :--- | :--- |
| **南无三在协议层丢身份**（P1） | 引擎发的私有 `revealed` 事件带 `Data.Role`，但 `proto.EventData` 没有 `role` 字段 → 投影静默丢弃，递卡者的客户端永远拿不到身份，整张卡对协议消费方等于无效果 | `proto.EventData` 增加 `Role` 并映射；`internal/proto/event_role_test.go` 守住（变异验证：删掉映射即失败） |
| 装备转移重复发事件 | `transferEquipment` 先 `GainEquipment`（已发一条 `equipment_gained`）再补发一条同名事件 → 一次转移出现两条 `equipment_gained`（旧的「出现失误的小恶魔」也有同样写法） | `Effects.GainEquipment(player, cardID, by)` 带上来源，实现只发一条事件；两个 handler 去掉补发的 Emit |
| 法力经典交付重复记抽卡 | 抽卡事件与 `klein_memory` 在「留下/交付」之前发过一次，交付路径又发一次 → 递卡者看到两条 `klein_drawn` | 抽出 `announceKleinDraw`（只在 `kleinGive` 调用一次），`kleinDeliver` 只发交付事件 |

顺带新增 `state.turn.legal_attack_targets`（公开信息：当前回合玩家能打的人）—— 见 §4.8 的 server 侧问题。

### 4.8 超时代打的两个连锁问题（server 侧，core 配合）

| 问题 | 现象 | 修法 |
| :--- | :--- | :--- |
| 候选循环把「被拒」当「成功」 | `applyAction` 在 Core 拒绝动作时返回 nil（它只把 response 回给玩家），server 的候选循环拿返回值当失败信号 → 第一个候选（`pass`）被拒后即判定成功，攻击回退**从不执行**，房间按 1 Hz 反复重试同一个被拒的 pass | `applyAction` 改为返回 `(applied bool, apiErr *Error)`；候选循环按 `applied` 判断 |
| 修复上一条后会永久卡死 | 攻击不是「任选一个目标」：持有「歌仙与动物」时必须**正好**命中射程内全体，单目标会被 Core 拒绝，而「火の鳥」又不允许 pass → 所有候选都失败，房间无限顺延时限 | core 在 `state.turn` 暴露 `legal_attack_targets`；server 的候选变成 `pass` → 逐个合法目标 → 「射程内全体」，两端各有测试（含变异验证） |

### 4.9 场地口径确认与「第一轮不能攻击」（2026-09-19）

维护者确认了场地结构：**3 个大场地，每个大场地 2 张场所卡**，同一大场地内两张卡上的玩家可以互殴 ——
这正是引擎现有的 `Ranges`（3 组、每组两张互为射程内，见 `rules/range.go` 的 `InRange`），
因此**结构不用改**；仍是占位值的是**配对关系**（哪两张卡属于同一大场地）与**卡面骰目号码**（见 §6 第 6 条）。

同时按维护者口径补上一条缺失的规则：**第一轮不能攻击**（放置与相认的回合）。

| 项 | 内容 |
| :--- | :--- |
| 实现 | 新增 `rules.AttacksAllowed(g)`（`g.Round > 1`）作为**唯一判据**：`validateAttack` 拒绝第一轮攻击；`validatePass` 的「必须攻击」判定也带上它；`state.turn.legal_attack_targets` 在第一轮为空 |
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

**仍在占位、需要实物确认的两项**：

1. **相邻关系**（`rules.Adjacent`，八云紫/博丽灵梦的相邻移动能力用）仍是「6 格成环」的占位；
   测评未说明，需要实物棋盘或规则书。
2. 测评的设置段还给出两条与我们**当前实现不同**的规则，留待实物核对：
   - 开局：每人先掷一次骰子，**掷出的场所就是其起始位置**（7 则任选），而不是像现在这样「开局未落位、第一轮自己走上去」；
   - 移动：骰数总和等于**自己所在场所**的号码时，测评写的是「必須重新再擲一次骰子直到移動為止（不可以待在同一個場所）」，而当前实现是允许原地（`stay`，剧本 s04）。
   （这两条一旦确认，会改动 `setup`/`move` 与 s04 剧本，属下一轮的事。）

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

### 4.12 第一轮攻击与命莲寺手牌流程（2026-09-19）

维护者进一步确认：第一轮允许攻击；命莲寺必须先让抽卡者看到实体卡，再选择交给谁。

| 项 | 改正后的实现 |
| :--- | :--- |
| 第一轮攻击 | 删除 `rules.AttacksAllowed` 轮次门槛；`validateAttack`、强制攻击的 `pass` 判定与 `state.turn.legal_attack_targets` 从第一轮起使用同一套射程规则 |
| 命莲寺场所行动 | `area` 不再接收 `target`；先抽卡并发私有 `klein_drawn`，再向抽卡者挂起带卡面的 `choose_player`，选定收卡者后才进入 `klein_resolve` |
| 人类村落选择命莲寺牌组 | 与命莲寺场所使用同一条先抽牌、后选人的流程 |
| 回归 | 第一轮攻击单元测试、命莲寺抽牌/交付测试、README 可执行会话与相关 JSONL golden 全部按新协议更新 |

---

## 5. 验证方式

```bash
# 静态检查
gofmt -l .                      # 应无输出
go vet ./...

# 全量测试（含 14 组黄金剧本、README 示例回放）
go test -race ./...

# 回归用例（本轮修复）
go test -run TestHandle_CreateWithoutRuleset -v .
go test -run TestSetup_DeterministicAcrossRuns -v ./internal/engine/

# 单个剧本
go test -run "TestScenarios/s06_area_human_village" -count=1 .

# 手工回放（与 .out.jsonl 逐行对照）
go run ./cmd/touranki-core < test/scenarios/s02_readme_walkthrough.in.jsonl
```

---

## 6. 未完成清单（按依赖顺序）

| # | 事项 | 说明 |
| :--- | :--- | :--- |
| 1 | ~~卡牌目标询问~~ | **已完成**（见 §4.2）：7 张卡全部转正，卡组真卡数从 8/14 提升到 8/15（另有 2 张 Partial） |
| 2 | **命莲寺判定模型扩展** | 现有 `KleinEffect` 只支持「单阵营 + HP 区间 + 固定伤害/回复」；真实卡面有**多阵营**（「自机或BOSS」）、**按 HP 分段给不同回复值**（【2】/【1】）、「伤害为 0 则改为受 1 点」、**装备转移**（E1–E3）、**强制公开**（南无三）、**装备型命莲寺卡**（法力经典） |
| 3 | **新机制** | 免伤（三月精 / 异变解决 / 蛙与蛇的发饰 / 博丽神社的赛钱箱，含按卡组或按卡名免疫）、范围反转（歌仙和动物）、攻击射程内全体且自身受伤（魔炮）、攻击伤害改为 1d4（凤翼天翔）、移动重掷（灵摆）、击杀掠夺装备（白楼剑）、公开限制豁免与条件加成（神枪）、受到攻击伤害 −1（外界の****） |
| 5 | **角色名单补全** | 仓库现有 16 个角色，真实为 **40 个**（BOSS 14 / 自机 14 / 野次马 12），缺 24 个；HP、胜利条件与能力文本已从卡面抽出，待录入并实现能力 |
| 6 | **场所卡（OPEN-2）** | 6 张场所卡的骰目号码与相邻/射程配对仍是占位默认值；目前没有场所卡实物图片 |
| 7 | **迁移期收尾** | 删除占位补足与夹具卡（见 4.4） |
| 8 | **审判员机制不完整** | 困难 / Lunatic 模式会给死亡玩家打 `is_judge`、把多发的角色卡记进 `Game.JudgeCards`，但 `JudgeCards` **从未下发**给任何人，`is_judge` 也没有对应的规则效果（事件类型 `judge_check` 已定义但流程未实现）。属于功能缺口而非崩溃 |

### 将来计划（暂不排期）

| 事项 | 说明 |
| :--- | :--- |
| **DLC 卡包** | 24 张 DLC 卡（橙/红/绿各 8）已抽取在 `../资源卡/_extracted/dlc_cards.json`；`Card.Set` 字段与卡包概念已就位，待排期接入 |
| 观战与回放通道 | Core 协议已预留观战查询语义（`viewer` 非对局玩家 → 只返回公开信息） |

---

## 7. 已修与仍待处理的问题

### 已修

0. **规则开关的强制与门控**（`mode: basic` 关闭能力、`hime_kome_adjust` 按 3~5 人门控）—— 见 §4.2b。
1. **`create` 缺少 `ruleset` 的空指针 panic** —— `core.go` 里 `decoded.Action.Ruleset.Ruleset()`
   在判空之前被求值。已改为先判空再取值（省略 / `null` / `{}` 都归一为 `mode: basic`）。
   回归用例：`TestHandle_CreateWithoutRuleset`（root，三种取值 + 建局后必须能 `start`）。
2. **Lunatic 模式发牌不确定** —— `internal/engine/setup.go` 用 `for range map` 洗各阵营池，
   随机流的消费顺序随 map 迭代顺序变化（R-5 违规）。已改为按 `boss → jiki → yajiuma`
   固定顺序洗牌。回归用例：`TestSetup_DeterministicAcrossRuns`（四种模式 × 每种重复 5 次对照角色/棋盘/牌序/先手）。
   两处修复都用「还原注入」验证过：还原后用例分别 panic 与报「角色分配不同」，恢复后全绿。

### 仍然存在

3. 迁移期状态（占位补足、夹具卡）是**临时**的，收尾前不要把卡组组成当作最终值。
4. 角色名单只录了 16/40（见 §6 第 5 条）。
5. 场所卡的骰目号码与射程配对仍是占位值（见 §6 第 6 条，缺实物图）。
6. 困难 / Lunatic 的审判员机制未完成（见 §6 第 8 条）。

---

## 8. 评审要点（给接手的人）

- **依赖方向**：`content` 是否仍然不 import `engine`？handler 是否只通过 `Effects` 改世界？
- **数据出处**：每张卡的 `Text` 应能在卡面上逐字找到；`Copies` 应与卡面张数标注一致；`Deck` 应与卡面页眉一致。
- **`Pending` / `Partial` 的语义**：`Pending` 非空的卡绝不进入发牌（避免「抽到但无效果」）；`Partial` 表示「已实现的部分可用，仍缺的部分写在注释里」。
- **命莲寺卡不是「能力」**：它的判定由收卡者自己按卡面判断并宣言，引擎不校验宣言与真值是否一致（否则会泄露阵营）。因此 `kleinhandlers.go` 里的 handler 只在「遵从」时结算，读代码时不要期望它在 handler 里做一致性校验。
- **阵营配额未实现**：角色按池随机发出，没有按人数/模式规定自机与 BOSS 的数量（7 人局可能出现自机偏少）。角色数据只有 16/40，配额与名单一起做。
- **卡牌询问的判据**：`PromptContext.Card` 非空 ⇒ 这条 `choose_player` / `choose_equipment` 属于**卡牌效果**（回交 `applyCardChoice`），否则属于能力或战利品；新增询问时不要绕过这条判据。
- **确定性**：新增的遍历是否都排序？新增的随机消费是否只在 RNG 流上（不得用 `map` 迭代顺序、时间或全局状态）。
- **私有信息**：新增的 prompt / 事件是否只在应当看到的人视角里出现（`views[player].private`、`events[].to`）。
- **测试**：改动数据后，受影响的剧本 golden 必须**逐路径核对**后再固化（`test/README.md` 的固化流程）。
