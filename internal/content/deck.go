package content

import (
	"sort"

	"touranki-core/internal/model"
)

// placeholderDeck 返回某卡组的占位卡 id。
//
// 注意事项：真实卡面效果尚未实现齐全时，卡组不能为空（场所行动与命莲寺流程都需要抽牌），
// 因此退回占位卡；随着各卡面效果落地，占位卡会自动让位给真实卡表。
var placeholderDeck = map[model.DeckID]string{
	model.DeckHakurei: "placeholder_hakurei",
	model.DeckMoriya:  "placeholder_moriya",
	// 命莲寺：真实卡面（kleinji_a1 …）需要多阵营 / HP 分段 / 装备转移的判定模型，
	// 迁移期用协议示例卡兜底，命莲寺流程与既有剧本保持可用。
	model.DeckKleinji: "kleinji-07",
}

// migrationDeckSize 是迁移期的卡组张数：真实卡面效果尚未全部落地时，用占位卡补足到该张数。
//
// 注意事项：张数固定保证洗牌消耗的随机数不变，既有剧本与 golden 在数据迁移期间保持有效；
// 全部卡面效果落地后取消本常量，改用卡面标注的张数（Copies）。
const migrationDeckSize = 16

// DeckCards 返回某卡组的卡牌 id 列表（未洗牌，顺序确定）。
//
// 参数：
//   - cards map[string]model.Card：卡牌表。
//   - deck model.DeckID：卡组。
//
// 返回值：卡牌 id 列表；按卡牌 id 升序展开 Copies 张，再按需用占位卡补足。
//
// 注意事项（R-5：顺序必须确定）：
//   - 只收录 Dealable() 的卡：卡面效果尚未实现的卡不参与发牌，避免「抽到但无效果」。
//   - 张数由卡面的 Copies 决定；DLC 追加卡牌时只需给卡加数据。
//   - 迁移期：已实现卡不足 migrationDeckSize 张时用该卡组的占位卡补足（见 migrationDeckSize）。
func DeckCards(cards map[string]model.Card, deck model.DeckID) []string {
	known := make([]string, 0, len(cards))
	for id, card := range cards {
		if card.Deck == deck && card.Dealable() && card.Copies > 0 {
			known = append(known, id)
		}
	}
	sort.Strings(known)

	ids := make([]string, 0, migrationDeckSize)
	for _, id := range known {
		for range cards[id].Copies {
			ids = append(ids, id)
		}
	}

	placeholder := placeholderDeck[deck]
	if len(ids) < migrationDeckSize {
		if _, ok := cards[placeholder]; !ok {
			return ids
		}
		for len(ids) < migrationDeckSize {
			ids = append(ids, placeholder)
		}
	}
	return ids
}

// PlaceholderCards 返回三张占位卡（真实卡面效果落地前的兜底发牌）。
func PlaceholderCards() map[string]model.Card {
	text := "（占位卡：该卡组的真实卡面效果实现后自动替换，见 DeckCards）"
	return map[string]model.Card{
		"placeholder_hakurei": {
			ID: "placeholder_hakurei", Name: "博丽神社卡（占位）", Deck: model.DeckHakurei,
			Kind: model.CardOnce, Set: model.SetBase, Copies: 16, Text: text, Pending: "占位卡",
		},
		"placeholder_moriya": {
			ID: "placeholder_moriya", Name: "守矢神社卡（占位）", Deck: model.DeckMoriya,
			Kind: model.CardOnce, Set: model.SetBase, Copies: 16, Text: text, Pending: "占位卡",
		},
	}
}
