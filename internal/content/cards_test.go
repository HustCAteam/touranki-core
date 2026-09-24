package content_test

import (
	"strings"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// 本文件验收实物卡面数据（../touranki-web/assets/sources/资源卡/ 目录抽取）与发牌组合的契约。

// TestCards_AllEntriesWellFormed 校验卡表的字段完整性与「发牌即可用」不变式。
func TestCards_AllEntriesWellFormed(t *testing.T) {
	validDecks := map[model.DeckID]bool{
		model.DeckHakurei: true, model.DeckMoriya: true, model.DeckKleinji: true,
	}
	for id, card := range content.Cards() {
		if card.ID != id {
			t.Errorf("%s: ID = %q, want the map key", id, card.ID)
		}
		if card.Name == "" || card.Text == "" {
			t.Errorf("%s: name/text must not be empty", id)
		}
		if !validDecks[card.Deck] {
			t.Errorf("%s: deck = %q", id, card.Deck)
		}
		if card.Kind != model.CardOnce && card.Kind != model.CardEquipment {
			t.Errorf("%s: kind = %q", id, card.Kind)
		}
		if card.Set == "" || card.Copies <= 0 {
			t.Errorf("%s: set = %q copies = %d", id, card.Set, card.Copies)
		}
		if card.Dealable() {
			// 可发牌的卡必须真的有效果可言，否则会出现「抽到但无效果」。
			if card.Handler == "" && card.Equip == nil && card.Klein == nil {
				t.Errorf("%s: dealable but has no handler / equip / klein effect", id)
			}
			if card.Pending != "" {
				t.Errorf("%s: dealable cards must not carry a pending reason", id)
			}
			continue
		}
		if card.Pending == "" {
			t.Errorf("%s: not dealable but no reason recorded", id)
		}
	}
}

// TestCards_MatchCardFaces 抽查若干张卡的卡面事实（卡名、种类、张数、关键文本）。
func TestCards_MatchCardFaces(t *testing.T) {
	cards := content.Cards()
	cases := []struct {
		id     string
		name   string
		kind   model.CardKind
		copies int
		text   string
	}{
		{id: "hakurei_sake", name: "酒", kind: model.CardOnce, copies: 2, text: "回复【2】点伤害值"},
		{id: "hakurei_pocket_watch", name: "咲夜的怀表", kind: model.CardOnce, copies: 1, text: "额外的回合"},
		{id: "hakurei_last_judgement", name: "审判「Last Judgement」", kind: model.CardOnce, copies: 1, text: "【2】点伤害"},
		{id: "hakurei_sangetsu_hideout", name: "三月精的隐蔽处", kind: model.CardOnce, copies: 1, text: "不受攻击造成的伤害"},
		{id: "expanded_onbashira", name: "扩展御柱", kind: model.CardEquipment, copies: 1, text: "【+1】"},
		{id: "moriya_hisou_sword", name: "绯想之剑", kind: model.CardEquipment, copies: 1, text: "【+1】"},
		{id: "moriya_servant_flier", name: "Servant flier", kind: model.CardOnce, copies: 3, text: "2点伤害"},
		{id: "moriya_kaguya_treasure", name: "辉夜的宝物收集", kind: model.CardOnce, copies: 2, text: "获得场上的一件装备"},
		{id: "moriya_underground_rose", name: "地底蔷薇", kind: model.CardOnce, copies: 1, text: "【3】点伤害"},
	}
	for _, testCase := range cases {
		card, ok := cards[testCase.id]
		if !ok {
			t.Errorf("%s: missing from the card table", testCase.id)
			continue
		}
		if card.Name != testCase.name {
			t.Errorf("%s: name = %q, want %q", testCase.id, card.Name, testCase.name)
		}
		if card.Kind != testCase.kind {
			t.Errorf("%s: kind = %q, want %q", testCase.id, card.Kind, testCase.kind)
		}
		if card.Copies != testCase.copies {
			t.Errorf("%s: copies = %d, want %d（卡面张数标注）", testCase.id, card.Copies, testCase.copies)
		}
		if !strings.Contains(card.Text, testCase.text) {
			t.Errorf("%s: text %q does not contain %q", testCase.id, card.Text, testCase.text)
		}
	}
}

// TestCards_DeckAssignmentMatchesCardHeader 校验卡组归属来自卡面页眉（博丽神社 / 守矢神社 / 命莲寺）。
func TestCards_DeckAssignmentMatchesCardHeader(t *testing.T) {
	cards := content.Cards()
	// 抽掉电锯（占位期虚构的卡，卡面中不存在），并把怀表归回博丽（卡面为红卡）。
	if _, ok := cards["moriya_chainsaw"]; ok {
		t.Error("moriya_chainsaw must not exist: no such card face in ../touranki-web/assets/sources/资源卡/")
	}
	for _, id := range []string{"hakurei_pocket_watch", "moriya_servant_flier"} {
		card, ok := cards[id]
		if !ok {
			t.Fatalf("%s missing", id)
		}
		want := model.DeckHakurei
		if id == "moriya_servant_flier" {
			want = model.DeckMoriya
		}
		if card.Deck != want {
			t.Errorf("%s: deck = %q, want %q（卡面页眉）", id, card.Deck, want)
		}
	}
}

// TestDeckCards_ComposeFromCardData 校验发牌组合：张数来自 Copies、顺序确定、只有可发牌的卡。
func TestDeckCards_ComposeFromCardData(t *testing.T) {
	cards := content.Cards()
	for _, deck := range []model.DeckID{model.DeckHakurei, model.DeckMoriya, model.DeckKleinji} {
		first := content.DeckCards(cards, deck)
		second := content.DeckCards(cards, deck)
		if len(first) == 0 {
			t.Fatalf("%s: empty deck", deck)
		}
		if strings.Join(first, ",") != strings.Join(second, ",") {
			t.Errorf("%s: deck order is not deterministic（R-5）", deck)
		}
		for _, id := range first {
			card, ok := cards[id]
			if !ok {
				t.Fatalf("%s: unknown card %q in deck", deck, id)
			}
			if card.Deck != deck {
				t.Errorf("%s: card %q belongs to %q", deck, id, card.Deck)
			}
			if card.Pending != "" {
				t.Errorf("%s: pending card %q entered the dealable deck", deck, id)
			}
		}
	}

	// Copies 生效：酒在博丽卡组里出现 2 次。
	count := 0
	for _, id := range content.DeckCards(cards, model.DeckHakurei) {
		if id == "hakurei_sake" {
			count++
		}
	}
	if count != 2 {
		t.Errorf("酒 appears %d times, want 2（卡面标注 ×2）", count)
	}

	// 已审核卡牌必须进入对应牌库；仅迁移期夹具可保持 Pending。
	for _, cardID := range []string{
		model.CardMasterSpark,
		model.CardPendulum,
		model.CardOfferingBox,
		model.CardSangetsuHideout,
		model.CardHakurouken,
		model.CardGungnir,
		model.CardFrogSnakeOrnament,
	} {
		card := cards[cardID]
		if !card.Dealable() {
			t.Errorf("reviewed card %q must be dealable", cardID)
		}
	}
}

// TestSet_Accessors 校验内容集合的查询入口。
func TestSet_Accessors(t *testing.T) {
	set := content.Default()
	if _, ok := set.Card("hakurei_sake"); !ok {
		t.Error("Default().Card(hakurei_sake) not found")
	}
	if _, ok := set.CardHandler(content.HandlerHakureiSake); !ok {
		t.Error("Default().CardHandler(酒) not found")
	}
	if _, ok := set.CardHandler(content.HandlerMoriyaUndergroundRose); !ok {
		t.Error("Default().CardHandler(地底蔷薇) not found")
	}
}

// TestSet_EquipmentEffects 校验装备的被动效果（卡面数值）。
func TestSet_EquipmentEffects(t *testing.T) {
	set := content.Default()
	stacked := &model.Player{Equipment: []string{"moriya_reaper_scythe", "moriya_hisou_sword", model.CardExpandedOnbashira}}
	if bonus := set.EquipmentBonus(stacked); bonus != 3 {
		t.Errorf("equipment bonus = %d, want 3（三张 +1 装备叠加）", bonus)
	}
	if !set.EquipmentForcesAttack(&model.Player{Equipment: []string{"moriya_phoenix"}}) {
		t.Error("凤翼天翔 must force attacks")
	}
	if !set.EquipmentInvertsRange(&model.Player{Equipment: []string{model.CardPoetAndAnimal}}) {
		t.Error("歌仙与动物 must restrict attacks to targets outside normal range")
	}
	if !set.EquipmentAttacksAllInRange(&model.Player{Equipment: []string{model.CardMasterSpark}}) {
		t.Error("Master Spark must enable the explicit all-target attack mode")
	}
	if bonus := set.EquipmentBonus(&model.Player{Equipment: []string{"unknown_card"}}); bonus != 0 {
		t.Errorf("unknown equipment must contribute 0, got %d", bonus)
	}
}

// TestSet_DeckContainsOnlyKnownCards 校验默认内容集合的三副卡组都能组成。
func TestSet_DeckContainsOnlyKnownCards(t *testing.T) {
	set := content.Default()
	for _, deck := range []model.DeckID{model.DeckHakurei, model.DeckMoriya, model.DeckKleinji} {
		ids := set.DeckCards(deck)
		if len(ids) == 0 {
			t.Errorf("%s: empty deck", deck)
		}
		for _, id := range ids {
			if _, ok := set.Card(id); !ok {
				t.Errorf("%s: unknown card %q", deck, id)
			}
		}
	}
}

// TestKnownPlaces 把「已核对的场所数据」写成回归断言：号码与三大区域来自 2012 年的中文测评
// （逐卡列出骰子数、并明确三大區域的配对），改动这张表必须同时改这里。
func TestKnownPlaces(t *testing.T) {
	wantNumbers := map[model.PlaceID][]int{
		model.PlaceHumanVillage: {4, 5},
		model.PlaceHakurei:      {6},
		model.PlaceKleinji:      {2, 3},
		model.PlaceMoriya:       {8},
		model.PlaceEientei:      {9},
		model.PlaceMagicForest:  {10},
	}
	for _, place := range content.Places() {
		want, ok := wantNumbers[place.ID]
		if !ok {
			t.Errorf("场所 %q 不在已核对的数据里", place.ID)
			continue
		}
		if len(place.Numbers) != len(want) {
			t.Errorf("%s 号码 = %v, want %v", place.ID, place.Numbers, want)
			continue
		}
		for i := range want {
			if place.Numbers[i] != want[i] {
				t.Errorf("%s 号码 = %v, want %v", place.ID, place.Numbers, want)
			}
		}
	}

	slotOf := map[model.PlaceID]int{}
	for slot, place := range content.Places() {
		slotOf[place.ID] = slot
	}
	wantPairs := [][2]model.PlaceID{
		{model.PlaceKleinji, model.PlaceMoriya},           // 命莲寺 - 守矢神社
		{model.PlaceHakurei, model.PlaceEientei},          // 博丽神社 - 永远亭
		{model.PlaceHumanVillage, model.PlaceMagicForest}, // 人类村落 - 魔法之森
	}
	ranges := content.Ranges()
	if len(ranges) != len(wantPairs) {
		t.Fatalf("ranges = %v, want %d 组", ranges, len(wantPairs))
	}
	for _, pair := range wantPairs {
		wantA, wantB := slotOf[pair[0]], slotOf[pair[1]]
		found := false
		for _, got := range ranges {
			if (got[0] == wantA && got[1] == wantB) || (got[0] == wantB && got[1] == wantA) {
				found = true
			}
		}
		if !found {
			t.Errorf("区域 %s-%s（槽位 %d-%d）不在 ranges %v 里", pair[0], pair[1], wantA, wantB, ranges)
		}
	}
}

// TestPlaces_BoardNumbers 校验场所卡号码的结构性约束：6 张卡、不含 7、合计 8 个号码。
func TestPlaces_BoardNumbers(t *testing.T) {
	places := content.Places()
	if len(places) != 6 {
		t.Fatalf("places = %d, want 6", len(places))
	}
	seen := map[int]bool{}
	for _, place := range places {
		for _, number := range place.Numbers {
			if number == 7 {
				t.Errorf("place %s prints 7, but 7 is the free-choice total", place.ID)
			}
			seen[number] = true
		}
	}
	if len(seen) != 8 {
		t.Errorf("numbers = %v, want 8 distinct totals", seen)
	}
}
