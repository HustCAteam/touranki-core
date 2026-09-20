package content

import "touranki-core/internal/model"

// placeSlotCount 是场所格总数；与 rules.SlotCount 保持一致，但 content 不 import rules（避免多余的横向依赖）。
const placeSlotCount = 6

// Places 返回 6 张场所卡，顺序即默认棋盘上的摆放顺序。
//
// 数据来源：《幻想郷闘乱記》中文测评（巴哈姆特 2012，逐卡列出「到達場所骰子數」与三大區域）：
// 博麗神社 6 / 守矢神社 8 / 命蓮寺 2、3 / 人間之里（人类村落）4、5 / 魔法森林 10 / 永遠亭 9。
// 号码合计仍是 2..10 去掉 7（7 为自由选择），与引擎既有假设一致。
//
// 注意事项：OPEN-2 只完成了「号码」这一半 —— 卡面实物仍未入库，若日后拿到实物请复核号码；
// 测试把这份号码写成了回归断言（TestKnownPlaces），改数据必须同时改测试。
func Places() []model.Place {
	return []model.Place{
		{ID: model.PlaceHumanVillage, Name: "人类村落", Numbers: []int{4, 5}},
		{ID: model.PlaceHakurei, Name: "博丽神社", Numbers: []int{6}},
		{ID: model.PlaceKleinji, Name: "命莲寺", Numbers: []int{2, 3}},
		{ID: model.PlaceMoriya, Name: "守矢神社", Numbers: []int{8}},
		{ID: model.PlaceEientei, Name: "永远亭", Numbers: []int{9}},
		{ID: model.PlaceMagicForest, Name: "魔法之森", Numbers: []int{10}},
	}
}

// Ranges 返回射程配对：每组的两个场所格互为射程内（规则里叫「同一個區域」）。
//
// 数据来源：同上测评的设置段「三大區域解說：守矢神社與命蓮寺院、永遠亭與博麗神社、人間之里與魔法之森」。
// 槽位对应 Places 的顺序（0 人类村落 / 1 博丽神社 / 2 命莲寺 / 3 守矢神社 / 4 永远亭 / 5 魔法之森）。
//
// 注意事项：攻擊只能宣告「同區域」的玩家（規則），因此这份配对既决定射程也决定前端的分区画法。
func Ranges() [3][2]int {
	return [3][2]int{
		{2, 3}, // 命莲寺 - 守矢神社
		{1, 4}, // 博丽神社 - 永远亭
		{0, 5}, // 人类村落 - 魔法之森
	}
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
