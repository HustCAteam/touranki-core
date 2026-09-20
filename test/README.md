# test/ 端到端剧本

> 本目录只放 **JSON 与说明文档**，不放 `.go` 文件（防止被当作 Go 包编译）。
> 对照器是仓库根目录的 `core_e2e_test.go`；包内单元测试的固定数据放在各包的 `testdata/`。

## 目录结构

```
test/
├── README.md                     # 本文件：场景清单、运行方法、固化流程
└── scenarios/
    ├── <id>_<name>.in.jsonl      # 逐行请求（create 必须显式带 seed）
    └── <id>_<name>.out.jsonl     # 期望的逐行响应（人工核对语义后固化）
```

## 运行方法

```powershell
# 全部场景（结构化对照，DeepEqual）
cd D:/HitMan/touranki-core
go test . -run TestScenarios -count=1

# 单个场景
go test . -run "TestScenarios/s02_readme_walkthrough" -count=1

# 手工复跑（把实际输出与期望逐行对照）
Get-Content test/scenarios/s02_readme_walkthrough.in.jsonl | go run ./cmd/touranki-core > tmp.out.jsonl
```

对照方式：响应用 `json.Unmarshal` 成 `any` 后做结构化 `DeepEqual`（规避字段顺序 / 空格差异）；
不一致时测试会打印**首个差异路径**（例如 `state.round (实际 1 != 期望 9)`）。

## 固化流程（新增 / 修改场景时必须走完）

1. **写输入**：先列出该场景要凑成的局面（种子、骰目、卡牌、位置），再写 `.in.jsonl`；
   `create` 必须显式写 `seed`（P-1：同种子 ⇒ 同结果）。
2. **探索种子**：用 CLI 跑一遍，从响应的公开事件（`move` 带 d4/d6、`card_drawn` 带卡 id）读实际走向；
   不满足剧本就换 seed 重跑。
3. **人工核对**：逐条对照下方「核对要点」与规则书原文确认**语义正确**——这一步不允许省略，
   否则会把 bug 输出固化为「正确答案」。
4. **固化输出**：把核对通过的实际输出写入同名 `.out.jsonl`（行数与输入一致，**UTF-8 无 BOM**）。
5. **登记**：更新本文件的场景表。

> **种子重选（2026-09，命莲寺真卡落地）**：命莲寺卡组由 16 张占位改为 20 张真卡后，洗牌
> 消耗的随机数增加，整条随机流后移，14 组剧本的台词/骰目全部漂移。因为剧本名本身就是
> 「骰目 7 选点」这类断言，直接重刷 golden 会把意图改掉，所以按**语义重驱动**重选种子：
> 逐行保持 `ok` / 错误码 / pending 种类 / 本行新增事件类型与旧版一致；`choose_place` 按
> **地点名**重映射选项、行动者按「旧局面的对应玩家」重映射 `from`；新局面多出来的询问
> （法力经典留牌、先手角色的能力窗）按固定政策消化。`s27_error_cases` 改为按实时局面
> 自适应重建（八种错误码仍然逐条触发）。
>
> **又一轮（三条规则改正，`docs/PROGRESS.md` §4.11）**：相邻关系＝同區域另一张卡、移动不再原地
> 而是**重掷**（多出 `reroll` 事件）、**开局落位**（`start` 里多出每人一条 `cause: "setup"` 的 move 事件，
> 掷出 7 会弹 choose_place），随机流与事件流都变了，同一套流程再重选一次。
> **当前种子以各 `.in.jsonl` 的 `create.seed` 为准**：s01=2、s02=55、s03=24、s04=2、s05=112、s06=82、s07=61、s08=79、s09=144、s10=144、s20=30、s22=5、s25=18、s27=55。
6. **回归**：`go test ./...` 全绿后提交（`test: add scenario sXX ...`）。

> **剧本意图由测试兜住**：`scenario_intents_test.go` 按剧本名逐条断言「这个剧本还在演它名字
> 说的那件事」（例如 s04 必须出现 `stay`、s08 必须越界被拒且状态不变、s20 必须结算 6 张
> 命莲寺卡）。golden 只能证明输出与固化时一致，证明不了行为还在；重新选种子（数据变化、
> 卡组张数调整）之后必须跑这个测试。

## 场景清单

状态：✅ 已固化并对照通过；☐ 待补。

### P0：协议与基础流程

| 编号 | 场景 | 验证内容（引用） | 状态 |
| :---: | :--- | :--- | :---: |
| S01 | `s01_setup_3p_normal` | create→start：发牌私有可见、场所洗定、先手、`phase=running`；观战查询（`viewer=p-9`）只出公开信息且 views 为空（README 4.9；规则 §二·准备） | ✅ |
| S02 | `s02_readme_walkthrough` | README §6 示例会话原样复刻：骰目 7 → `choose_place` → 应招 → 命莲寺交付链（`pending.player` 变为接收者） | ✅ |
| S03 | `s03_move_sum7_choose` | 骰目合计 7 → 弹 `choose_place`；respond 后落位并推进到 `area`；`pass`/`pass` 结束回合；`state` 不改 `seq`（规则 §二·移动） | ✅ |
| S04 | `s04_move_stay` | 骰目合计 = 当前场所号码 → `stay` 原地（规则 §二·移动；种子 33，由探针扫出） | ✅ |
| S05 | `s05_area_eientei` | 永远亭 `damage 2`（`heal 1` 分支见 `internal/engine` 的剧本测试；本场景用 `respond` 选场所把玩家送到永远亭 —— 永远亭的骰子是 9） | ✅ |
| S06 | `s06_area_human_village` | 人类村落选守矢卡组 → 抽到装备并持有（规则 §二·人类村落） | ✅ |
| S07 | `s07_attack_basic` | 同区域攻击、骰差伤害（种子 61，**发生于第二轮**：第一轮是放置回合、不能攻击）；同骰失败 0 伤的分支与「第一轮攻击被拒」「强制攻击在第一轮仍可 pass」由 `internal/engine` 的剧本测试覆盖 | ✅ |
| S08 | `s08_attack_out_of_range` | 射程内无合法目标 → `ILLEGAL_ACTION` 且 `seq` 不变（README 5.6） | ✅ |

### P0/P1：规则深度

| 编号 | 场景 | 验证内容（引用） | 状态 |
| :---: | :--- | :--- | :---: |
| S09 | `s09_klein_obey` | 命莲寺卡交给接收者（种子 257，抽到的卡与接收者身份以 golden 为准）→ 遵从 → 按卡面结算、卡入弃牌堆（规则 §二·命莲寺卡） | ✅ |
| S10 | `s10_klein_lie` | 同样的卡与接收者，但宣言「什么都不会发生」→ **无伤害**（撒谎；引擎不校验一致性以免泄露阵营） | ✅ |
| S11 | `klein_refill` | 卡组耗尽洗弃牌补充 + `no_deck_refill` 不补充（规则 §三·山切れ；歧义 10） | 由 `TestArea_KleinjiDeckRefill` 覆盖（可注入 1 张卡组） |
| S12 | `area_magic_forest` | 夺装备 + 全场无装备空转视为已执行（规则 §二·魔法之森；Q3） | 由 `TestArea_MagicForest` 覆盖 |
| S13 | `equip_bonus_and_multi` | 死神之镰 +1、歌仙多目标一骰（Q1） | 由 `TestAttack_MultiTargetWithEquipment` + `TestEquipmentComboQ1` 覆盖 |
| S14 | `death_loot` | 死亡→公开→击杀者挑 1→其余弃牌→Q4 多尸各 1 件 | 由 `TestDeath_LootAndJudge` + `TestEquipmentComboQ1` 覆盖 |
| S15 | `cirno_freeze` | 琪露诺 ≥9 濒死公开归零（规则 §四·琪露诺） | 由 `TestAbilityCirnoFreezeAtmosphere` 覆盖 |
| S16 | `youmu_counter` | 妖梦受击反击、可越射程、致死先于死亡（规则 §四·妖梦） | 由 `TestAbilityYoumuSatelliteSlash` 覆盖 |
| S17 | `yuyuko_extra_turn` | 幽幽子按死亡数追加回合（规则 §四·幽幽子） | 由 `TestAbilityYuyukoBloom` 覆盖 |
| S18 | `sanae_reroll` | 早苗失败重掷、按骰差−1 回复、可选询问（规则 §四·早苗；歧义 4） | 由 `TestAbilitySanaeMiracleFruit` 覆盖 |
| S19 | `komachi_second_strike` | 小町自伤 2 再攻同目标；自伤致死则不再攻（规则 §四·小町；歧义 6） | 由 `TestAbilityKomachiHiganRetour*` 覆盖 |
| S20 | `s20_short_time_round` | 时间缩短规则：6 人开局各用一次命莲寺卡（接收者依次为左邻、最后一位对最初行动者），之后才进正式回合（规则 §三·时间缩短） | ✅ |
| S21 | `win_checks` | BOSS 两分支 / 自机 / 野次马个人（帕露希）胜利（规则 §一·阵营、§四） | 由 `internal/rules` 的 16 角色正反例覆盖，并将在 S23/S24 整局场景重现 |
| S22 | `s22_ability_windows` | 未公开就用能力 → `ILLEGAL_ACTION`；公开后但不在「回合开始」窗口用回合开始专用能力 → 再次 `ILLEGAL_ACTION`（规则 §三·公开条件与 §四 的使用时机） | ✅ |

### P0：整局与专项

| 编号 | 场景 | 验证内容（引用） | 状态 |
| :---: | :--- | :--- | :---: |
| S23 | `full_game_3p` | 3 人整局到 `finished` + `result.winners` 合法性 | ✅ 由 `internal/engine` 的 `TestFullGame/3p_normal` 覆盖（整局上百条请求会让归档膨胀到数 MB，改用可执行测试表达） |
| S24 | `full_game_5p_hard` | 5 人困难模式整局 + `judge_check` | ✅ 由 `TestFullGame/5p_hard` 覆盖（同样不固化归档） |
| S25 | `s25_privacy_views` | 多 viewer 查询：`views` 只含该 viewer、他人 private 不泄漏、命莲寺弃牌 `discard_visible=false`、观战 `views` 为空且只含公开事件（DESIGN 4.7；README 4.9） | ✅ |
| S26 | `determinism_replay` | 同一输入跑三遍逐行一致（P-1） | ✅ 由 `TestScenarioDeterminism` 覆盖（对每个场景用 3 个全新 Core 实例回放比对） |
| S27 | `s27_error_cases` | 七种错误码各一条：`BAD_REQUEST` / `UNKNOWN_GAME` / `NOT_YOUR_TURN` / `WRONG_PROMPT` / `INVALID_OPTION` / `ILLEGAL_ACTION` / `NO_PENDING`；`GAME_FINISHED` 需整局结束（S23/S24 覆盖），`INTERNAL` 不对外可触发（设计如此，README 5.6） | ✅ |

## 与单元测试的分工

- 需要**注入局面 / 固定棋盘 / 强制角色**才能验证的规则（例如「已落位玩家掷出 7 时选项排除当前场所」），
  由包内剧本测试覆盖：`internal/engine/*_test.go`、`internal/rules/*_test.go`、`internal/content/abilities_*_test.go`；
- 本目录只覆盖**能通过 JSON 协议完整走通**的场景（协议形状、seq 语义、隐私过滤、端到端流程）。
