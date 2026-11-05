# 输入剧本与测试指南

[文档导航](README.md) · [测试入口](../test/README.md)

以下命令均在 `touranki-core/` 仓库根目录执行；剧本位于 [`test/scenarios/`](../test/scenarios/)。

> `test/` 目录只放 JSON 输入与说明；可执行断言在仓库根目录的
> `scenario_intents_test.go` 与 `core_e2e_test.go`。

## 目录结构

```text
test/
├── README.md
└── scenarios/
    └── <id>_<name>.in.jsonl
```

每个 `.in.jsonl` 是一组逐行提交给 Core 的真实请求。`create` 必须显式带 `seed`。
响应不保存为 golden：整份响应快照会把随机骰目、牌序、角色分配和新增派生字段固化成实现细节，
而这些值不是各剧本要维护的行为契约。

## 验证方式

```bash
# 逐个回放场景并核对其声明的观察行为
go test . -run TestScenarioIntents -count=1

# 每个场景用三个全新 Core 回放，证明同输入得到完全相同的逐行输出
go test . -run TestScenarioDeterminism -count=1

# 全量
go test ./...
```

`scenario_intents_test.go` 直接回放当前输入，再检查场景对应的外部行为，例如：

- 是否出现指定 `pending.kind` 或事件；
- 攻击伤害是否等于骰差；
- 非法动作是否返回正确错误码且不改变 `seq`；
- viewer 是否只能取得自己的私有视图；
- 同一输入是否保持确定。

## 新增或修改场景

1. 先写要证明的可观察契约，再设计请求序列。
2. 通过 CLI 探索固定 seed；按实际 `pending.player`、`prompt_id` 和选项值完成整条合法流程。
3. 在 `scenario_intents_test.go` 添加或更新针对行为的断言。禁止断言无关骰目、随机角色或完整响应文本。
4. 更新下方场景表，运行 `go test ./...`。

## 场景清单

状态：✅ 已由行为断言覆盖；☐ 待补。

### P0：协议与基础流程

| 编号 | 场景 | 验证内容（引用） | 状态 |
| :---: | :--- | :--- | :---: |
| S01 | `s01_setup_3p_normal` | create→start：发牌私有可见、场所洗定、先手、`phase=running`；观战查询（`viewer=p-9`）只出公开信息且 views 为空（[可见性契约](engine.md#可见性不变量)；规则 §二·准备） | ✅ |
| S02 | `s02_readme_walkthrough` | 骰目 7 → `choose_place` → 命莲寺抽牌保留在手 → `play_card` → 交付 → 收卡者宣言，完整走通持久手牌与多玩家 pending 链 | ✅ |
| S03 | `s03_move_sum7_choose` | 骰目合计 7 → 弹 `choose_place`；respond 后落位并推进到 `area`；`pass`/`pass` 结束回合；`state` 不改 `seq`（规则 §二·移动） | ✅ |
| S04 | `s04_move_reroll` | 骰目合计 = 当前场所号码 → 那一次作废（`reroll`）并重掷，最终落到别处（规则 §二·移动） | ✅ |
| S05 | `s05_area_eientei` | 移动到永远亭后执行 `damage 2`（`heal 1` 分支见 `internal/engine` 测试） | ✅ |
| S06 | `s06_area_human_village` | 人类村落选守矢卡组 → 抽到装备并持有（规则 §二·人类村落） | ✅ |
| S07 | `s07_attack_basic` | 同区域攻击与骰差伤害；第一轮移动完成后即可攻击，强制攻击也不能跳过，分别由 `TestAttack_FirstRoundAllowed` 与 `TestAttack_ForcedAttackRejectsPassInFirstRound` 覆盖 | 已覆盖 |
| S08 | `s08_attack_out_of_range` | 射程内无合法目标 → `ILLEGAL_ACTION` 且 `seq` 不变（[错误码](engine.md#错误码)） | ✅ |

### P0/P1：规则深度

| 编号 | 场景 | 验证内容（引用） | 状态 |
| :---: | :--- | :--- | :---: |
| S09 | `s09_klein_obey` | 命莲寺卡交给接收者 → 遵从 → 按卡面真实条件结算伤害、卡入弃牌堆 | ✅ |
| S10 | `s10_klein_lie` | 收卡者为鵺且卡面条件成立；宣言「什么都不会发生」后无视本应造成的伤害 | ✅ |
| S11 | `klein_refill` | 卡组耗尽洗弃牌补充 + `no_deck_refill` 不补充（规则 §三·山切れ；歧义 10） | 由 `TestArea_KleinjiDeckRefill` 覆盖（可注入 1 张卡组） |
| S12 | `area_magic_forest` | 夺装备 + 全场无装备空转视为已执行（规则 §二·魔法之森；Q3） | 由 `TestArea_MagicForest` 覆盖 |
| S13 | `equip_range_and_multi` | 歌仙只攻击普通射程外目标；Master Spark 保留普通攻击并增加显式全体模式，使用者也受伤 | 由 `TestLegalActions_AttackStep`、`TestAttack_MasterSparkAllTargetsAndSelf` 与 `TestEquipmentComboQ1` 覆盖 |
| S14 | `death_loot` | 死亡→公开→击杀者挑 1→其余弃牌→Q4 多尸各 1 件 | 由 `TestDeath_LootAndJudge` + `TestEquipmentComboQ1` 覆盖 |
| S15 | `cirno_freeze` | 琪露诺 ≥9 濒死公开归零（规则 §四·琪露诺） | 由 `TestAbilityCirnoFreezeAtmosphere` 覆盖 |
| S16 | `youmu_counter` | 妖梦受击反击、可越射程、致死先于死亡（规则 §四·妖梦） | 由 `TestAbilityYoumuSatelliteSlash` 覆盖 |
| S17 | `yuyuko_extra_turn` | 幽幽子按死亡数追加回合（规则 §四·幽幽子） | 由 `TestAbilityYuyukoBloom` 覆盖 |
| S18 | `sanae_heal_replacement` | 早苗在普通攻击与“回复一名玩家等于本次攻击伤害”之间选择 | 由 `TestAbilitySanaeMiracleFruit` 覆盖 |
| S19 | `komachi_second_strike` | 小町自伤 2 再攻同目标；自伤致死则不再攻（规则 §四·小町；歧义 6） | 由 `TestAbilityKomachiHiganRetour*` 覆盖 |
| S20 | `s20_short_time_round` | 时间缩短：6 人各结算一张命莲寺卡，全部完成后才进入正式回合 | ✅ |
| S21 | `win_checks` | BOSS 两分支 / 自机 / 野次马个人胜利；满足各自条件者可共同获胜，终局补算存活条件与跟随胜者 | 由 `internal/rules` 的角色正反例、独立胜者检查及 `internal/engine` 的阵营与琪露诺共同终局覆盖，并在 S23/S24 整局场景重现 |
| S22 | `s22_ability_windows` | 未公开就用能力 → `ILLEGAL_ACTION`；公开后但不在「回合开始」窗口用回合开始专用能力 → 再次 `ILLEGAL_ACTION`（规则 §三·公开条件与 §四 的使用时机） | ✅ |

### P0：整局与专项

| 编号 | 场景 | 验证内容（引用） | 状态 |
| :---: | :--- | :--- | :---: |
| S23 | `full_game_3p` | 3 人整局到 `finished` + `result.winners` 合法性 | ✅ 由 `internal/engine` 的 `TestFullGame/3p_normal` 覆盖（整局上百条请求会让归档膨胀到数 MB，改用可执行测试表达） |
| S24 | `full_game_5p_hard` | 5 人困难模式整局 + `judge_check` | ✅ 由 `TestFullGame/5p_hard` 覆盖（同样不固化归档） |
| S25 | `s25_privacy_views` | 多 viewer 查询：`views` 只含该 viewer、他人 private 不泄漏、命莲寺弃牌 `discard_visible=false`、观战 `views` 为空且只含公开事件（[可见性契约](engine.md#可见性不变量)） | ✅ |
| S26 | `determinism_replay` | 同一输入跑三遍逐行一致（P-1） | ✅ 由 `TestScenarioDeterminism` 覆盖（对每个场景用 3 个全新 Core 实例回放比对） |
| S27 | `s27_error_cases` | 七种错误码各一条：`BAD_REQUEST` / `UNKNOWN_GAME` / `NOT_YOUR_TURN` / `WRONG_PROMPT` / `INVALID_OPTION` / `ILLEGAL_ACTION` / `NO_PENDING`；`GAME_FINISHED` 需整局结束（S23/S24 覆盖），`INTERNAL` 不对外可触发（设计如此，见[错误码](engine.md#错误码)） | ✅ |

## 与单元测试的分工

- 需要**注入局面 / 固定棋盘 / 强制角色**才能验证的规则（例如「已落位玩家掷出 7 时选项排除当前场所」），
  由包内剧本测试覆盖：`internal/engine/*_test.go`、`internal/rules/*_test.go`、`internal/content/abilities_*_test.go`；
- `test/` 只覆盖**能通过 JSON 协议完整走通**的场景（协议形状、seq 语义、隐私过滤、端到端流程）。
