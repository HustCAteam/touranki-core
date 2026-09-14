package content

import "touranki-core/internal/model"

// placeSlotCount 是场所格总数；与 rules.SlotCount 保持一致，但 content 不 import rules（避免多余的横向依赖）。
const placeSlotCount = 6

// Places 返回 6 张场所卡，顺序即默认棋盘上的摆放顺序。
//
// TODO(OPEN-2): 卡面印有的骰目号码为占位默认值（2..10 去掉 7 的 8 个号码分布在 6 张卡上），
// 实物核对后替换；测试不得依赖这些取值，应注入固定棋盘（G-7）。
func Places() []model.Place {
	return []model.Place{
		{ID: model.PlaceHumanVillage, Name: "人类村落", Numbers: []int{3, 9}},
		{ID: model.PlaceHakurei, Name: "博丽神社", Numbers: []int{2, 8}},
		{ID: model.PlaceKleinji, Name: "命莲寺", Numbers: []int{4}},
		{ID: model.PlaceMoriya, Name: "守矢神社", Numbers: []int{5}},
		{ID: model.PlaceEientei, Name: "永远亭", Numbers: []int{6}},
		{ID: model.PlaceMagicForest, Name: "魔法之森", Numbers: []int{10}},
	}
}

// Ranges 返回射程配对：每组的两个场所格互为射程内。
//
// TODO(OPEN-2): 配对为占位默认值（相邻两格成对），实物核对后替换。
func Ranges() [3][2]int {
	return [3][2]int{{0, 1}, {2, 3}, {4, 5}}
}

// DefaultBoard 返回默认棋盘：场所卡按 Places 的顺序摆放，
// 骰目分布由卡面号码推导（号码是唯一事实来源），射程取 Ranges。
//
// 注意事项：合计 7 不入表——规则规定 7 由玩家自由选择（规则 §二・移动）。
func DefaultBoard() model.Board {
	places := Places()
	var board model.Board
	for slot, card := range places {
		if slot >= placeSlotCount {
			break
		}
		board.Places[slot] = card
	}
	board.DiceMap = DiceMap(places)
	board.Ranges = Ranges()
	return board
}

// DiceMap 由场所卡上的号码推导骰目分布：合计 → 场所格编号；合计 7 不参与。
//
// 注意事项：同一号码出现多次时后者覆盖前者（占位数据不应出现重复，实物核对时会一并纠正）。
func DiceMap(places []model.Place) map[int]int {
	diceMap := make(map[int]int, len(places)*2)
	for slot, card := range places {
		if slot >= placeSlotCount {
			break
		}
		for _, number := range card.Numbers {
			diceMap[number] = slot
		}
	}
	return diceMap
}

// PlaceByID 返回场所 id 对应的场所卡；不存在时返回 false。
func PlaceByID(places []model.Place, id model.PlaceID) (model.Place, bool) {
	for _, card := range places {
		if card.ID == id {
			return card, true
		}
	}
	return model.Place{}, false
}
