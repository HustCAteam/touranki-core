package proto

import (
	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// View 是单个玩家的自包含视图（docs/engine.md）：Server 直接转发即可。
type View struct {
	Public  State   `json:"public"`
	Private Private `json:"private"`
}

// Private 是玩家私有信息。
type Private struct {
	RoleCard    *RoleCard          `json:"role_card,omitempty"`
	Hand        []CardBrief        `json:"hand,omitempty"`
	KleinMemory []KleinMemoryEntry `json:"klein_memory,omitempty"`
	Abilities   []AbilityState     `json:"abilities,omitempty"`
}

// RoleCard 是自己的角色卡全文。
type RoleCard struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Camp         string `json:"camp"`
	HP           int    `json:"hp"`
	WinCondition string `json:"win_condition"`
	Revealed     bool   `json:"revealed"`
}

// KleinMemoryEntry 是自己见过的命莲寺卡（不可外传）。
type KleinMemoryEntry struct {
	Seq       int64          `json:"seq"`
	Direction string         `json:"direction"`
	CardID    string         `json:"card_id"`
	Text      string         `json:"text"`
	Judgment  *KleinJudgment `json:"judgment,omitempty"`
	Held      *bool          `json:"held,omitempty"` // drawn 实例是否仍在本人手牌；false 也明确输出
}

// KleinJudgment 是实际公开宣言，不表示收卡者是否满足卡面条件。
type KleinJudgment struct {
	Seq         int64  `json:"seq"`
	Giver       string `json:"giver"`
	Receiver    string `json:"receiver"`
	Declaration string `json:"declaration"`
}

// AbilityState 是能力当前的可用状态。
//
// 注意事项：usable 表示「此刻能否主动使用」（含公开要求、次数与时机窗口）；引擎钩子型
// 与纯被动型恒为 false（docs/engine.md），求值见 content.AbilityUsableNow。
type AbilityState struct {
	ID       string `json:"id"`
	Usable   bool   `json:"usable"`
	Used     bool   `json:"used"`
	Uses     int    `json:"uses,omitempty"`
	Progress int    `json:"progress,omitempty"`
}

// ViewOptions 控制一次响应构造。
//
// 成员：
//   - Viewer：视角玩家 id；空表示构造全部玩家的视图。
//   - SinceSeq：只返回该版本号之后的事件（0 表示全部）。
//   - Debug：输出真值（仅本地调试，P-6）。
type ViewOptions struct {
	Viewer   string
	SinceSeq int64
	Debug    bool
}

// Build 把对局过滤成响应所需的三部分：公开状态、玩家视图与事件。
//
// 参数：
//   - g *model.Game：对局状态，只读。
//   - set *content.Set：内容集合。
//   - opts ViewOptions：视角与裁剪选项。
//
// 返回值：
//   - State：公开状态（等同 views[*].public）。
//   - map[string]View：按玩家 id 索引的视图；观战查询为空对象。
//   - []Event：事件增量；可见性按视角过滤（docs/engine.md）。
//
// 注意事项：viewer 不是对局玩家时视为观战查询（docs/engine.md）：只出公开状态与公开事件，
// views 为空且不含任何 private 信息。viewer 为对局玩家时（重连场景）响应直接面向该玩家，
// 事件与 pending 的私有信息都按其视角裁剪；viewer 为空是广播模式，返回全部事件，
// 由 Server 按 to / pending.player / views[player_id] 逐人分发。
func Build(g *model.Game, set *content.Set, opts ViewOptions) (State, map[string]View, []Event) {
	state := BuildState(g, set, opts.Debug)
	views := map[string]View{}

	var events []Event
	switch {
	case opts.Viewer == "":
		for _, p := range g.Players {
			if p == nil {
				continue
			}
			views[p.ID] = View{Public: state, Private: buildPrivate(g, set, p)}
		}
		events = BuildEvents(g, opts.SinceSeq, EventsAll)
	case findPlayer(g, opts.Viewer) != nil:
		viewer := findPlayer(g, opts.Viewer)
		views[opts.Viewer] = View{Public: state, Private: buildPrivate(g, set, viewer)}
		events = BuildEventsVisibleTo(g, opts.SinceSeq, opts.Viewer)
	default:
		// 观战：只公开信息。
		events = BuildEvents(g, opts.SinceSeq, EventsPublicOnly)
	}
	return state, views, events
}

// BuildEventsVisibleTo 过滤出某玩家可见的事件：公开事件 + to 含该玩家的事件（docs/engine.md）。
func BuildEventsVisibleTo(g *model.Game, sinceSeq int64, playerID string) []Event {
	events := make([]Event, 0, len(g.Events))
	for _, event := range g.Events {
		if event.Seq <= sinceSeq {
			continue
		}
		if !eventVisible(event, EventsVisibleTo, playerID) {
			continue
		}
		events = append(events, buildEvent(event))
	}
	return events
}

// buildPrivate 组装一名玩家的私有信息。
func buildPrivate(g *model.Game, set *content.Set, p *model.Player) Private {
	if p == nil {
		return Private{}
	}

	private := Private{}
	for _, cardID := range p.Hand {
		card, ok := set.Card(cardID)
		if !ok {
			continue
		}
		private.Hand = append(private.Hand, CardBrief{ID: card.ID, Text: card.Text})
	}
	if role, ok := set.Role(p.Role); ok {
		private.RoleCard = &RoleCard{
			ID:           role.ID,
			Name:         role.Name,
			Camp:         string(role.Camp),
			HP:           role.HP,
			WinCondition: content.WinConditionText(role.ID, g.Ruleset, len(g.Players)),
			Revealed:     p.Revealed,
		}
	}
	for _, record := range p.KleinMemory {
		entry := KleinMemoryEntry{
			Seq:       record.Seq,
			Direction: record.Direction,
			CardID:    record.CardID,
			Text:      record.Text,
		}
		if record.Direction == model.KleinDirectionDrawn {
			held := record.Held
			entry.Held = &held
		}
		if judgment := record.Judgment; judgment != nil {
			entry.Judgment = &KleinJudgment{
				Seq:         judgment.Seq,
				Giver:       judgment.Giver,
				Receiver:    judgment.Receiver,
				Declaration: judgment.Declaration,
			}
		}
		private.KleinMemory = append(private.KleinMemory, entry)
	}
	if role, ok := set.Role(p.Role); ok {
		for _, abilityID := range role.Abilities {
			private.Abilities = append(private.Abilities, AbilityState{
				ID:       abilityID,
				Usable:   content.AbilityUsableNow(g, set, p.ID, abilityID),
				Used:     p.Uses(abilityID) > 0,
				Uses:     p.Uses(abilityID),
				Progress: p.Progress(abilityID),
			})
		}
	}
	return private
}

// findPlayer 返回玩家指针；不存在时返回 nil。
func findPlayer(g *model.Game, id string) *model.Player {
	if g == nil {
		return nil
	}
	for _, p := range g.Players {
		if p != nil && p.ID == id {
			return p
		}
	}
	return nil
}
