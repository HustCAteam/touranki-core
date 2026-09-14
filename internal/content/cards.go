package content

import (
	"sort"

	"touranki-core/internal/model"
)

// deckSize 是每个卡组的张数（规则 §二・配件：博丽 / 守矢 / 命莲寺各 16 张）。
const deckSize = 16

// Cards 返回卡牌表。
//
// 注意事项：TODO(OPEN-3)：规则书未逐条列出卡组内容，这里只录入规则正文出现过的已知卡；
// 卡面文本与效果需要在实物核对后补齐，届时同步扩展 model.EquipEffect / model.KleinEffect。
func Cards() map[string]model.Card {
	return map[string]model.Card{
		// 博丽神社卡：对自机有利。
		"hakurei_sake": {
			ID: "hakurei_sake", Name: "酒", Deck: model.DeckHakurei, Kind: model.CardOnce,
			Text:    "指定一名玩家，回复其伤害；对未受伤者使用也算已使用效果（Q3）。",
			Handler: HandlerHakureiSake,
		},
		"hakurei_eientei": {
			ID: "hakurei_eientei", Name: "永遠亭", Deck: model.DeckHakurei, Kind: model.CardOnce,
			Text:    "TODO(OPEN-3): 卡面效果待补；八意永琳的「ライジングゲーム」对其免疫。",
			Handler: HandlerHakureiEientei,
		},
		"hakurei_servant_fly": {
			ID: "hakurei_servant_fly", Name: "サーヴァントフライ", Deck: model.DeckHakurei, Kind: model.CardOnce,
			Text:    "TODO(OPEN-3): 卡面效果待补；受到此卡伤害的蕾米莉亚可以向该玩家公开身份。",
			Handler: HandlerHakureiServantFly,
		},

		// 守矢神社卡：对 BOSS 有利；以下均为装备（规则 §二・装备）。
		model.CardExpandedOnbashira: {
			ID: model.CardExpandedOnbashira, Name: "エクスパンデッド・オンバシラ",
			Deck: model.DeckMoriya, Kind: model.CardEquipment,
			Text:  "TODO(OPEN-3): 卡面效果待补；八坂神奈子的公开限制与胜利条件追加会识别本卡。",
			Equip: &model.EquipEffect{},
		},
		"moriya_phoenix": {
			ID: "moriya_phoenix", Name: "不死「火の鳥 -鳳翼天翔-」", Deck: model.DeckMoriya, Kind: model.CardEquipment,
			Text:  "装备：只要有可能就必须进行攻击；该攻击的伤害为掷出的四面骰骰目加上其他装备的加算（Q1）。",
			Equip: &model.EquipEffect{ForceAttack: true},
		},
		"moriya_reaper_scythe": {
			ID: "moriya_reaper_scythe", Name: "死神之镰", Deck: model.DeckMoriya, Kind: model.CardEquipment,
			Text:  "装备：自己的攻击伤害 +1（Q1，多件可叠加）。",
			Equip: &model.EquipEffect{DamageBonus: 1},
		},
		"moriya_poet_and_animal": {
			ID: "moriya_poet_and_animal", Name: "歌仙与动物", Deck: model.DeckMoriya, Kind: model.CardEquipment,
			Text:  "装备：攻击覆盖射程内的全体玩家（Q1）。",
			Equip: &model.EquipEffect{AttackAll: true},
		},
		"moriya_chainsaw": {
			ID: "moriya_chainsaw", Name: "电锯", Deck: model.DeckMoriya, Kind: model.CardEquipment,
			Text:    "TODO(OPEN-3): 卡面效果待补。",
			Handler: HandlerMoriyaChainsaw,
			Equip:   &model.EquipEffect{},
		},
		"moriya_pocket_watch": {
			ID: "moriya_pocket_watch", Name: "怀表", Deck: model.DeckMoriya, Kind: model.CardEquipment,
			Text:    "装备：移动时可由持有人自行决定是否发动（Q5：唯一可以选择的装备）。",
			Handler: HandlerMoriyaPocketWatch,
			Equip:   &model.EquipEffect{Optional: true},
		},

		// 命莲寺卡：卡面文本见 Core README 5.4 的示例。
		"kleinji-07": {
			ID: "kleinji-07", Name: "命莲寺卡（范例）", Deck: model.DeckKleinji, Kind: model.CardOnce,
			Text:    "你其实是『ボス』吧。受到 1 点伤害。",
			Handler: HandlerKleinjiDamageOne,
			Klein:   &model.KleinEffect{Camp: model.CampBoss, Damage: 1},
		},
	}
}

// DeckCards 返回某卡组的卡牌 id 列表（未洗牌）。
//
// TODO(OPEN-3): 卡表未补齐，这里把该卡组的已知卡按 id 字典序循环补足到 16 张；
// 卡面数据齐全后改为真实卡表。调用方在发牌前必须用 rng 洗牌。
func DeckCards(cards map[string]model.Card, deck model.DeckID) []string {
	known := make([]string, 0, len(cards))
	for id, card := range cards {
		if card.Deck == deck {
			known = append(known, id)
		}
	}
	sort.Strings(known)
	if len(known) == 0 {
		return nil
	}

	ids := make([]string, 0, deckSize)
	for len(ids) < deckSize {
		for _, id := range known {
			if len(ids) == deckSize {
				break
			}
			ids = append(ids, id)
		}
	}
	return ids
}
