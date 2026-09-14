package proto

import (
	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// View 是单个玩家的自包含视图（Core README 5.3）：Server 直接转发即可。
type View struct {
	Public  State   `json:"public"`
	Private Private `json:"private"`
}

// Private 是玩家私有信息。
type Private struct {
	RoleCard    *RoleCard          `json:"role_card,omitempty"`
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
	Seq       int64  `json:"seq"`
	Direction string `json:"direction"`
	CardID    string `json:"card_id"`
	Text      string `json:"text"`
}

// AbilityState 是能力当前的可用状态。
//
// 注意事项：TODO(Phase 7)：usable 目前恒为 false；能力落地后按时机、次数与公开条件计算
// （Core README 5.3 的 abilities[].usable）。
type AbilityState struct {
	ID     string `json:"id"`
	Usable bool   `json:"usable"`
	Used   bool   `json:"used"`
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
//   - []Event：事件增量；观战查询只含公开事件。
//
// 注意事项：viewer 不是对局玩家时视为观战查询（Core README 4.9）：只出公开状态与公开事件，
// views 为空且不含任何 private 信息。
func Build(g *model.Game, set *content.Set, opts ViewOptions) (State, map[string]View, []Event) {
	state := BuildState(g, set, opts.Debug)
	views := map[string]View{}
	publicOnly := false

	switch {
	case opts.Viewer == "":
		for _, p := range g.Players {
			if p == nil {
				continue
			}
			views[p.ID] = View{Public: state, Private: buildPrivate(g, set, p)}
		}
	case findPlayer(g, opts.Viewer) != nil:
		viewer := findPlayer(g, opts.Viewer)
		views[opts.Viewer] = View{Public: state, Private: buildPrivate(g, set, viewer)}
	default:
		// 观战：只公开信息。
		publicOnly = true
	}

	events := BuildEvents(g, opts.SinceSeq, publicOnly)
	return state, views, events
}

// buildPrivate 组装一名玩家的私有信息。
func buildPrivate(g *model.Game, set *content.Set, p *model.Player) Private {
	if p == nil {
		return Private{}
	}

	private := Private{}
	if role, ok := set.Role(p.Role); ok {
		private.RoleCard = &RoleCard{
			ID:           role.ID,
			Name:         role.Name,
			Camp:         string(role.Camp),
			HP:           role.HP,
			WinCondition: content.WinConditionText(role.ID, g.Ruleset),
			Revealed:     p.Revealed,
		}
	}
	for _, record := range p.KleinMemory {
		private.KleinMemory = append(private.KleinMemory, KleinMemoryEntry{
			Seq:       record.Seq,
			Direction: record.Direction,
			CardID:    record.CardID,
			Text:      record.Text,
		})
	}
	if role, ok := set.Role(p.Role); ok {
		for _, abilityID := range role.Abilities {
			used := p.Uses(abilityID) > 0
			private.Abilities = append(private.Abilities, AbilityState{ID: abilityID, Usable: false, Used: used})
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
