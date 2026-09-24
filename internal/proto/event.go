package proto

import (
	"touranki-core/internal/model"
)

// Event 是事件 DTO（docs/engine.md）。
//
// 成员：
//   - Seq：产生该事件的状态版本号（与响应 seq 同源）。
//   - Type：事件种类。
//   - Visibility：public / private；private 一定带 To。
//   - Data：事件载荷。
type Event struct {
	Seq        int64     `json:"seq"`
	Type       string    `json:"type"`
	Visibility string    `json:"visibility"`
	To         []string  `json:"to,omitempty"`
	Data       EventData `json:"data"`
}

// EventData 是事件载荷 DTO。
//
// 注意事项：与 model.EventData 字段一一对应，但作为协议契约独立定义（J-2）：
// 模型内部字段调整不应直接改变对外协议。
type EventData struct {
	Player    string     `json:"player,omitempty"`
	Target    string     `json:"target,omitempty"`
	By        string     `json:"by,omitempty"`
	Cause     string     `json:"cause,omitempty"`
	Place     string     `json:"place,omitempty"`
	Deck      string     `json:"deck,omitempty"`
	Ability   string     `json:"ability,omitempty"`
	D4        int        `json:"d4,omitempty"`
	D6        int        `json:"d6,omitempty"`
	Sum       int        `json:"sum,omitempty"`
	FromSlot  *int       `json:"from_slot,omitempty"`
	ToSlot    *int       `json:"to_slot,omitempty"`
	Slot      *int       `json:"slot,omitempty"`
	Amount    *int       `json:"amount,omitempty"`
	After     *int       `json:"after,omitempty"`
	Card      *CardBrief `json:"card,omitempty"`
	CardID    string     `json:"card_id,omitempty"`
	Cards     []string   `json:"cards,omitempty"`
	Direction string     `json:"direction,omitempty"`
	// Role 是角色 id：私有 revealed 事件（南无三把角色卡交给递卡者）靠它传达身份。
	Role    string        `json:"role,omitempty"`
	Reason  string        `json:"reason,omitempty"`
	Winners []WinnerState `json:"winners,omitempty"`
	Judge   string        `json:"judge,omitempty"`
	Round   int           `json:"round,omitempty"`
	Seed    *int64        `json:"seed,omitempty"`
}

// CardBrief 是卡牌引用 DTO：id + 卡面文本。
type CardBrief struct {
	ID   string `json:"id"`
	Text string `json:"text,omitempty"`
}

// EventVisibility 决定事件日志的过滤策略（docs/engine.md 的视角过滤）。
type EventVisibility int

// 事件可见性取值。
const (
	// EventsAll：广播模式（viewer 为空）：返回全部事件，由 Server 按 to 逐人过滤后分发。
	EventsAll EventVisibility = iota
	// EventsVisibleTo：玩家视角：公开事件 + to 含目标玩家的事件（docs/engine.md）。
	EventsVisibleTo
	// EventsPublicOnly：观战查询：仅公开事件（docs/engine.md）。
	EventsPublicOnly
)

// BuildEvents 过滤事件日志。
//
// 参数：
//   - g *model.Game：对局状态，只读。
//   - sinceSeq int64：只返回 seq 大于该值的事件（0 表示全部）。
//   - visibility EventVisibility：过滤策略，见 EventsAll 等取值。
func BuildEvents(g *model.Game, sinceSeq int64, visibility EventVisibility) []Event {
	events := make([]Event, 0, len(g.Events))
	for _, event := range g.Events {
		if event.Seq <= sinceSeq {
			continue
		}
		if !eventVisible(event, visibility) {
			continue
		}
		events = append(events, buildEvent(event))
	}
	return events
}

// eventVisible 报告事件在给定策略下是否可见。
//
// 注意事项：visibleFor 仅在玩家视角下使用；其余策略与玩家 id 无关。
func eventVisible(event model.Event, visibility EventVisibility, visibleFor ...string) bool {
	if event.Visibility == model.VisibilityPublic {
		return true
	}
	switch visibility {
	case EventsAll:
		return true
	case EventsVisibleTo:
		for _, playerID := range visibleFor {
			for _, to := range event.To {
				if to == playerID {
					return true
				}
			}
		}
		return false
	default: // EventsPublicOnly
		return false
	}
}

// buildEvent 转换单条事件。
func buildEvent(event model.Event) Event {
	built := Event{
		Seq:        event.Seq,
		Type:       string(event.Type),
		Visibility: string(event.Visibility),
		Data:       buildEventData(event.Data),
	}
	if len(event.To) > 0 {
		built.To = append([]string{}, event.To...)
	}
	return built
}

// buildEventData 转换事件载荷。
func buildEventData(data model.EventData) EventData {
	built := EventData{
		Player:    data.Player,
		Target:    data.Target,
		By:        data.By,
		Cause:     data.Cause,
		Place:     data.Place,
		Deck:      string(data.Deck),
		Ability:   data.Ability,
		D4:        data.D4,
		D6:        data.D6,
		Sum:       data.Sum,
		FromSlot:  data.FromSlot,
		ToSlot:    data.ToSlot,
		Slot:      data.Slot,
		Amount:    data.Amount,
		After:     data.After,
		CardID:    data.CardID,
		Direction: data.Direction,
		Role:      data.Role,
		Reason:    data.Reason,
		Judge:     data.Judge,
		Round:     data.Round,
		Seed:      data.Seed,
	}
	if data.Card != nil {
		built.Card = &CardBrief{ID: data.Card.ID, Text: data.Card.Text}
	}
	if len(data.Cards) > 0 {
		built.Cards = append([]string{}, data.Cards...)
	}
	for _, winner := range data.Winners {
		built.Winners = append(built.Winners, WinnerState{Player: winner.Player, Camp: string(winner.Camp)})
	}
	return built
}

// 关于角色信息：公开的 revealed 事件不带角色 id（角色信息从 state 读取，避免投影层两处漂移）；
// 只有**私有** revealed 事件（南无三，发给递卡者与收卡者本人）才带 Role —— 它是这张卡的唯一
// 交付途径，收卡者不会因此变成公开状态（见 engine.ShowRoleTo）。
