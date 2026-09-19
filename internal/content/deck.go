package content

import (
	"sort"

	"touranki-core/internal/model"
)

// DeckCards 返回某卡组的卡牌 id 列表（未洗牌，顺序确定）。
//
// 参数：
//   - cards map[string]model.Card：卡牌表。
//   - deck model.DeckID：卡组。
//
// 返回值：卡牌 id 列表；按卡牌 id 升序展开 Copies 张。
//
// 注意事项（R-5：顺序必须确定）：
//   - 只收录 Dealable() 的卡：卡面效果尚未实现的卡不参与发牌，避免「抽到但无效果」。
//   - 张数完全由卡面的 Copies 决定（含 DLC）：卡组因此可能少于 16 张，抽空后按规则
//     洗弃牌补充（山切れ）；落地新卡面时给卡补数据即可，不需要改这里。
func DeckCards(cards map[string]model.Card, deck model.DeckID) []string {
	known := make([]string, 0, len(cards))
	for id, card := range cards {
		if card.Deck == deck && card.Dealable() && card.Copies > 0 {
			known = append(known, id)
		}
	}
	sort.Strings(known)

	ids := make([]string, 0, 16)
	for _, id := range known {
		for range cards[id].Copies {
			ids = append(ids, id)
		}
	}

	return ids
}
