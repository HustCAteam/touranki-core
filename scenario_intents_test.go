package tourankicore_test

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件按剧本名断言**剧本意图**仍然成立（对照 docs/testing.md 的场景表）。
//
// 为什么单独有这一层：确定性重放只能证明同一输入产生同一输出，证明不了「这个剧本还在演它名字
// 说的那件事」。种子一旦因为卡组或规则变化而重选，s08 可能已经不再越界，确定性检查仍会通过。
// 所以每个剧本在这里写一条「名字声明的事实」检查：只断言消费者可观察的行为契约。

// scenarioRow 是一行剧本记录（输入或输出）的宽松表示。
type scenarioRow = map[string]any

// scenarioIntent 是一个剧本的意图检查：返回空串表示成立，否则返回失败原因。
type scenarioIntent struct {
	name    string
	check   func(inputs, outputs []scenarioRow) string
	comment string
}

// loadRows 读取剧本输入，并用当前 Core 实际回放得到输出。
//
// 场景只固化玩家动作；断言观察行为，不保存整份响应快照。这样卡组内容或协议增加派生字段时，
// 不会因随机流漂移而把无关的骰目、角色与事件全文重新固化为实现细节。
func loadRows(t *testing.T, name string) (inputs, outputs []scenarioRow) {
	t.Helper()
	parse := func(lines []string) []scenarioRow {
		rows := make([]scenarioRow, 0, len(lines))
		for _, line := range lines {
			var row scenarioRow
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				t.Fatalf("%s: unmarshal %q: %v", name, line, err)
			}
			rows = append(rows, row)
		}
		return rows
	}
	requests := readLines(t, filepath.Join(scenarioDir, name+".in.jsonl"))
	return parse(requests), parse(replayAll(t, requests))
}

// TestScenarioIntents 逐剧本核对「行为是否还符合剧本名声明的事实」。
func TestScenarioIntents(t *testing.T) {
	for _, intent := range scenarioIntents() {
		t.Run(intent.name, func(t *testing.T) {
			inputs, outputs := loadRows(t, intent.name)
			if len(inputs) != len(outputs) {
				t.Fatalf("剧本行数不一致：输入 %d 行、输出 %d 行", len(inputs), len(outputs))
			}
			if reason := intent.check(inputs, outputs); reason != "" {
				t.Errorf("剧本意图不成立（%s）：%s", intent.comment, reason)
			}
		})
	}
}

func scenarioIntents() []scenarioIntent {
	return []scenarioIntent{
		{
			name:    "s01_setup_3p_normal",
			comment: "建局→开局：发牌私有可见、进入 running、观战只出公开信息",
			check: func(inputs, outputs []scenarioRow) string {
				if phase(outputs[0], "state", "phase") != "waiting" {
					return "建局后 phase 不是 waiting"
				}
				views := viewsOf(outputs[1])
				if len(views) != 3 {
					return fmt.Sprintf("开局后 views 有 %d 个玩家视角, want 3", len(views))
				}
				for id, view := range views {
					private, _ := view["private"].(map[string]any)
					if _, ok := private["role_card"].(map[string]any); !ok {
						return fmt.Sprintf("玩家 %s 的私有视角里没有角色卡", id)
					}
				}
				spectator := outputs[len(outputs)-1]
				if len(viewsOf(spectator)) != 0 {
					return "观战查询（viewer=p-9）不该有玩家视角"
				}
				return ""
			},
		},
		{
			name:    "s02_readme_walkthrough",
			comment: "历史 README 示例（现见 docs/testing.md）：骰目 7 → 选点 → 命莲寺抽牌入手 → 主动打出 → 收卡者宣言",
			check: func(inputs, outputs []scenarioRow) string {
				if !hasPendingKind(outputs, "choose_place") {
					return "没有出现 choose_place（骰目 7）"
				}
				given := lastEvent(outputs, "klein_given")
				resolved := lastEvent(outputs, "klein_resolved")
				if given == nil || resolved == nil {
					return "没有出现命莲寺交付链（klein_given / klein_resolved）"
				}
				if dataString(resolved, "player") != dataString(given, "target") {
					return "宣言者不是收卡者"
				}
				return ""
			},
		},
		{
			name:    "s03_move_sum7_choose",
			comment: "骰目 7 弹选点（未落位 6 个选项）、落位推进到 area、两次 pass 结束回合、state 不改 seq",
			check: func(inputs, outputs []scenarioRow) string {
				pending := moveStepPlacePrompt(outputs)
				if pending == nil {
					return "移动步骤没有弹出 choose_place"
				}
				// 开局落位之后玩家一定有位置，所以「掷出 7」的目的地选项排除当前场所 → 5 个。
				if len(options(pending)) != 5 {
					return fmt.Sprintf("目的地选项 = %d 个, want 5（排除当前场所）", len(options(pending)))
				}
				if !hasEvent(outputs, "move") {
					return "respond 之后没有落位事件（move）"
				}
				if !hasEvent(outputs, "turn_ended") {
					return "两次 pass 没有结束回合（缺 turn_ended）"
				}
				for index, row := range inputs {
					action, _ := row["action"].(map[string]any)
					if action["type"] != "state" || index == 0 {
						continue
					}
					if seqOf(outputs[index]) != seqOf(outputs[index-1]) {
						return "state 查询改变了 seq"
					}
				}
				return ""
			},
		},
		{
			name:    "s04_move_reroll",
			comment: "骰目落回自己所在场所 → 那一次作废（reroll）并重掷，最终落到别处",
			check: func(inputs, outputs []scenarioRow) string {
				reroll := lastEvent(outputs, "reroll")
				if reroll == nil {
					return "没有出现 reroll（骰回原场所应当重掷）"
				}
				after := lastEvent(outputs, "move")
				if after == nil {
					return "重掷之后没有出现 move"
				}
				data, _ := after["data"].(map[string]any)
				if data["from_slot"] == data["to_slot"] {
					return fmt.Sprintf("重掷之后仍停在原地：%v", data)
				}
				return ""
			},
		},
		{
			name:    "s05_area_eientei",
			comment: "永远亭造成 2 点伤害",
			check: func(inputs, outputs []scenarioRow) string {
				damage := lastEventWhere(outputs, "damage", func(data map[string]any) bool { return true })
				if damage == nil {
					return "永远亭没有造成伤害"
				}
				data, _ := damage["data"].(map[string]any)
				if amount, _ := data["amount"].(float64); amount != 2 {
					return fmt.Sprintf("伤害 = %v, want 2", data["amount"])
				}
				return ""
			},
		},
		{
			name:    "s06_area_human_village",
			comment: "人类村落选守矢卡组 → 抽到卡并持有",
			check: func(inputs, outputs []scenarioRow) string {
				drawn := lastEvent(outputs, "card_drawn")
				if drawn == nil {
					return "没有抽牌事件"
				}
				if deck := dataString(drawn, "deck"); deck != "moriya" {
					return fmt.Sprintf("抽的是 %s 卡组, want moriya", deck)
				}
				if !hasEvent(outputs, "equipment_gained") {
					return "抽到装备后没有持有事件（equipment_gained）"
				}
				return ""
			},
		},
		{
			name:    "s07_attack_basic",
			comment: "射程内攻击：伤害等于骰差",
			check: func(inputs, outputs []scenarioRow) string {
				damage := lastEventWhere(outputs, "damage", func(data map[string]any) bool {
					return data["cause"] == "attack"
				})
				if damage == nil {
					return "攻击没有造成伤害"
				}
				data, _ := damage["data"].(map[string]any)
				d4, _ := data["d4"].(float64)
				d6, _ := data["d6"].(float64)
				amount, _ := data["amount"].(float64)
				if gap := math.Abs(d4 - d6); gap != amount {
					return fmt.Sprintf("伤害 %v 与骰差 %v 不等：%v", amount, gap, data)
				}
				return ""
			},
		},
		{
			name:    "s08_attack_out_of_range",
			comment: "指定射程外目标 → ILLEGAL_ACTION，且状态未被改变",
			check: func(inputs, outputs []scenarioRow) string {
				index := indexOfAction(inputs, "attack")
				if index < 0 {
					return "没有攻击请求"
				}
				if ok, _ := outputs[index]["ok"].(bool); ok {
					return "越界攻击没有被拒"
				}
				if code := errorCode(outputs[index]); code != "ILLEGAL_ACTION" {
					return fmt.Sprintf("错误码 = %q, want ILLEGAL_ACTION", code)
				}
				// 失败响应本身不带状态（seq=0）；用随后最近一次带状态的响应确认 seq 没变。
				before := lastSeqBefore(outputs, index)
				if after := seqOf(outputs[index+1]); after != before {
					return fmt.Sprintf("失败请求改变了状态：seq %v → %v", before, after)
				}
				return ""
			},
		},
		{
			name:    "s09_klein_obey",
			comment: "命莲寺卡：遵从指示 → 按卡面结算伤害",
			check:   kleinDeclared("obey", true),
		},
		{
			name:    "s10_klein_lie",
			comment: "暗置鵺宣言「什么都不会发生」→ 无视本应造成伤害的命莲寺指示",
			check:   kleinDeclared("nothing", false),
		},
		{
			name:    "s20_short_time_round",
			comment: "时间缩短：每位玩家各用一次命莲寺卡，之后才进入正式回合",
			check: func(inputs, outputs []scenarioRow) string {
				receivers := make(map[string]bool)
				for _, event := range eventsOf(outputs[len(outputs)-1]) {
					switch event["type"] {
					case "klein_resolved":
						player := dataString(event, "player")
						if player == "" || receivers[player] {
							return fmt.Sprintf("收卡者缺失或重复：%q", player)
						}
						receivers[player] = true
					case "turn_started":
						if len(receivers) != 6 {
							return fmt.Sprintf("正式回合前只有 %d 人结算了命莲寺卡, want 6", len(receivers))
						}
						return ""
					}
				}
				return "时间缩短之后没有进入正式回合"
			},
		},
		{
			name:    "s22_ability_windows",
			comment: "能力时机：未公开 / 不在窗口时使用 → ILLEGAL_ACTION；公开会留下事件",
			check: func(inputs, outputs []scenarioRow) string {
				checked := 0
				for index, row := range inputs {
					action, _ := row["action"].(map[string]any)
					if action["type"] != "ability" {
						continue
					}
					player, _ := row["from"].(string)
					before := outputs[index-1]
					role := dig(before, "views", player, "private", "role_card")
					turn := dig(before, "state", "turn")
					if role["id"] != "marisa" || role["revealed"] != (checked > 0) || turn["player"] != player || turn["step"] != "move" {
						return fmt.Sprintf("第 %d 行不是魔理沙在自己的移动步骤按公开前后顺序尝试能力", index+1)
					}
					checked++
					if code := errorCode(outputs[index]); code != "ILLEGAL_ACTION" {
						return fmt.Sprintf("第 %d 行的能力错误码 = %q, want ILLEGAL_ACTION", index, code)
					}
				}
				if checked < 2 {
					return fmt.Sprintf("只核对到 %d 次能力使用, want >= 2", checked)
				}
				if !hasEvent(outputs, "revealed") {
					return "没有公开身份的事件（revealed）"
				}
				return ""
			},
		},
		{
			name:    "s25_privacy_views",
			comment: "多视角查询：views 只含该 viewer、观战只有公开事件、命莲寺弃牌不可见",
			check: func(inputs, outputs []scenarioRow) string {
				play := indexOfAction(inputs, "play_card")
				if play < 0 {
					return "没有主动打出命莲寺手牌"
				}
				card := dig(inputs[play], "action")["card"]
				for index, row := range inputs {
					output := outputs[index]
					if output["ok"] != true {
						return fmt.Sprintf("第 %d 行失败：%s", index+1, errorCode(output))
					}
					deck := dig(output, "state", "decks", "kleinji")
					if deck["discard_visible"] == true {
						return "命莲寺的弃牌可见性应为 false"
					}
					action := dig(row, "action")
					if action["type"] != "state" {
						continue
					}
					viewer, _ := action["viewer"].(string)
					views := viewsOf(output)
					if viewer == "p-9" {
						if len(views) != 0 {
							return "观战者取得了私有视角"
						}
					} else if len(views) != 1 || views[viewer] == nil {
						return fmt.Sprintf("第 %d 行的 views 应当只含 %q 自己", index+1, viewer)
					}
					if index < play {
						continue
					}
					if deck["discard"] != float64(1) || deck["discard_visible"] != false || countEvents(outputs[:index+1], "klein_resolved") != 1 {
						return fmt.Sprintf("%q 未看到一次宣言和一张暗置弃牌", viewer)
					}
					if viewer == "p-1" || viewer == "p-3" {
						resolved := lastEvent(outputs[:index+1], "klein_resolved")
						if dataString(resolved, "card_id") != card {
							return fmt.Sprintf("当事人 %q 未看到结算卡号", viewer)
						}
					} else {
						for _, event := range eventsOf(output) {
							if event["type"] == "klein_resolved" {
								if _, leaked := dig(event, "data")["card_id"]; leaked {
									return fmt.Sprintf("旁人 %q 看到结算卡号", viewer)
								}
							}
							if event["visibility"] != "public" {
								return fmt.Sprintf("旁人 %q 看到私有事件 %v", viewer, event["type"])
							}
						}
					}
				}
				return ""
			},
		},
		{
			name:    "s27_error_cases",
			comment: "七种错误码各出现一次",
			check: func(inputs, outputs []scenarioRow) string {
				seen := make(map[string]bool, 8)
				for _, output := range outputs {
					if ok, _ := output["ok"].(bool); ok {
						continue
					}
					seen[errorCode(output)] = true
				}
				want := []string{
					"BAD_REQUEST", "UNKNOWN_GAME", "NOT_YOUR_TURN", "WRONG_PROMPT",
					"INVALID_OPTION", "NO_PENDING", "ILLEGAL_ACTION",
				}
				missing := make([]string, 0, len(want))
				for _, code := range want {
					if !seen[code] {
						missing = append(missing, code)
					}
				}
				if len(missing) > 0 {
					return fmt.Sprintf("缺少错误码 %s", strings.Join(missing, "、"))
				}
				return ""
			},
		},
	}
}

// moveStepPlacePrompt 返回「移动步骤」（而不是开局落位）里弹出的 choose_place 询问。
//
// 注意事项：开局落位掷出 7 也会弹同一种询问，但那时玩家还没有位置，选项是 6 个。
func moveStepPlacePrompt(outputs []scenarioRow) map[string]any {
	for _, output := range outputs {
		pending, ok := output["pending"].(map[string]any)
		if !ok || pending["kind"] != "choose_place" {
			continue
		}
		if dig(output, "state", "turn")["step"] == "move" {
			return pending
		}
	}
	return nil
}

// kleinDeclared 返回「命莲寺卡宣言 + 是否结算伤害」的检查函数。
func kleinDeclared(direction string, wantDamage bool) func(inputs, outputs []scenarioRow) string {
	return func(inputs, outputs []scenarioRow) string {
		resolved := lastEvent(outputs, "klein_resolved")
		if resolved == nil {
			return "没有出现 klein_resolved"
		}
		if got := dataString(resolved, "direction"); got != direction {
			return fmt.Sprintf("宣言 = %q, want %q", got, direction)
		}
		// S09/S10 让暗置鵺收到同一张对 BOSS 造成伤害的卡；仅宣言不同。
		// 卡面取自交付时的当事人事件，而不是公开宣言。
		receiver := dataString(resolved, "player")
		prompt := indexOfAction(inputs, "play_card")
		if prompt < 0 || prompt+1 >= len(outputs) {
			return "缺少出牌和交付动作"
		}
		given := lastEvent(outputs[:prompt+2], "klein_given")
		role := dig(outputs[prompt+1], "views", receiver, "private", "role_card")
		if role["id"] != "nue" || role["revealed"] != false || dataString(given, "target") != receiver || dig(given, "data", "card")["id"] != "kleinji_a1" {
			return "暗置鵺没有收到针对 BOSS 的命莲寺卡"
		}
		if dig(outputs[len(outputs)-1], "state", "decks", "kleinji")["discard"] != float64(1) {
			return "结算后命莲寺卡未进入弃牌堆"
		}
		damage := lastEventWhere(outputs, "damage", func(data map[string]any) bool {
			return data["cause"] == "card"
		})
		if wantDamage && damage == nil {
			return "遵从指示但没有结算卡面伤害"
		}
		if !wantDamage && damage != nil {
			return "宣言「什么都不会发生」却结算了伤害"
		}
		return ""
	}
}

// dig 沿路径取嵌套字段（缺失时返回空 map，便于链式比较）。
func dig(row scenarioRow, path ...string) map[string]any {
	current := row
	for _, key := range path {
		next, ok := current[key].(map[string]any)
		if !ok {
			return map[string]any{}
		}
		current = next
	}
	return current
}

// phase 读取输出行里 state 的某一路径值（字符串）。
func phase(row scenarioRow, path ...string) string {
	value, _ := dig(row, path[:len(path)-1]...)[path[len(path)-1]].(string)
	return value
}

// viewsOf 返回输出行的 views（没有时返回空 map）。
func viewsOf(row scenarioRow) map[string]map[string]any {
	raw, _ := row["views"].(map[string]any)
	views := make(map[string]map[string]any, len(raw))
	for id, view := range raw {
		if typed, ok := view.(map[string]any); ok {
			views[id] = typed
		}
	}
	return views
}

// eventsOf 返回输出行的 events（没有时返回空切片）。
func eventsOf(row scenarioRow) []map[string]any {
	raw, _ := row["events"].([]any)
	events := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if typed, ok := item.(map[string]any); ok {
			events = append(events, typed)
		}
	}
	return events
}

// hasEvent 报告全部输出行（累计事件）里是否出现过某类型事件。
func hasEvent(outputs []scenarioRow, eventType string) bool {
	for _, output := range outputs {
		for _, event := range eventsOf(output) {
			if event["type"] == eventType {
				return true
			}
		}
	}
	return false
}

// countEvents 统计某类型事件在最后一次输出里出现的次数（事件是累计的）。
func countEvents(outputs []scenarioRow, eventType string) int {
	count := 0
	for _, event := range eventsOf(outputs[len(outputs)-1]) {
		if event["type"] == eventType {
			count++
		}
	}
	return count
}

// lastEvent 返回最后一次输出里某类型事件的最后一条（没有时返回 nil）。
func lastEvent(outputs []scenarioRow, eventType string) map[string]any {
	return lastEventWhere(outputs, eventType, func(map[string]any) bool { return true })
}

// lastEventWhere 按谓词筛选事件数据。
func lastEventWhere(outputs []scenarioRow, eventType string, match func(data map[string]any) bool) map[string]any {
	var found map[string]any
	for _, event := range eventsOf(outputs[len(outputs)-1]) {
		if event["type"] != eventType {
			continue
		}
		data, _ := event["data"].(map[string]any)
		if match(data) {
			found = event
		}
	}
	return found
}

// dataString 读取事件 data 里的字符串字段。
func dataString(event map[string]any, key string) string {
	data, _ := event["data"].(map[string]any)
	value, _ := data[key].(string)
	return value
}

// hasPendingKind 报告是否出现过某类 pending。
func hasPendingKind(outputs []scenarioRow, kind string) bool {
	return firstPending(outputs, kind) != nil
}

// firstPending 返回第一次出现的指定种类 pending（没有时返回 nil）。
func firstPending(outputs []scenarioRow, kind string) map[string]any {
	for _, output := range outputs {
		pending, ok := output["pending"].(map[string]any)
		if !ok {
			continue
		}
		if pending["kind"] == kind {
			return pending
		}
	}
	return nil
}

// options 返回 pending 的选项列表。
func options(pending map[string]any) []any {
	list, _ := pending["options"].([]any)
	return list
}

// indexOfAction 返回第一条指定 action.type 的输入行号（没有时返回 -1）。
func indexOfAction(inputs []scenarioRow, actionType string) int {
	for index, row := range inputs {
		action, _ := row["action"].(map[string]any)
		if action["type"] == actionType {
			return index
		}
	}
	return -1
}

// seqOf 读取输出行的 seq（失败响应不带状态时为 0）。
func seqOf(row scenarioRow) float64 {
	value, _ := row["seq"].(float64)
	return value
}

// lastSeqBefore 返回第 index 行之前最近一次非零 seq。
func lastSeqBefore(outputs []scenarioRow, index int) float64 {
	for i := index - 1; i >= 0; i-- {
		if seq := seqOf(outputs[i]); seq != 0 {
			return seq
		}
	}
	return 0
}

// errorCode 读取输出行的错误码（成功时为 JSON null）。
func errorCode(row scenarioRow) string {
	value, _ := dig(row, "error")["code"].(string)
	return value
}
