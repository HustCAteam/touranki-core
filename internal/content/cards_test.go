package content_test

import (
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

func TestCards_KnownEntries(t *testing.T) {
	cards := content.Cards()

	tests := []struct {
		id   string
		deck model.DeckID
		kind model.CardKind
	}{
		{id: "hakurei_sake", deck: model.DeckHakurei, kind: model.CardOnce},
		{id: "hakurei_eientei", deck: model.DeckHakurei, kind: model.CardOnce},
		{id: "hakurei_servant_fly", deck: model.DeckHakurei, kind: model.CardOnce},
		{id: model.CardExpandedOnbashira, deck: model.DeckMoriya, kind: model.CardEquipment},
		{id: "moriya_phoenix", deck: model.DeckMoriya, kind: model.CardEquipment},
		{id: "moriya_reaper_scythe", deck: model.DeckMoriya, kind: model.CardEquipment},
		{id: "moriya_poet_and_animal", deck: model.DeckMoriya, kind: model.CardEquipment},
		{id: "moriya_chainsaw", deck: model.DeckMoriya, kind: model.CardEquipment},
		{id: "moriya_pocket_watch", deck: model.DeckMoriya, kind: model.CardEquipment},
		{id: "kleinji-07", deck: model.DeckKleinji, kind: model.CardOnce},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			card, ok := cards[tt.id]
			if !ok {
				t.Fatalf("card %q missing", tt.id)
			}
			if card.ID != tt.id {
				t.Errorf("card %q has ID %q", tt.id, card.ID)
			}
			if card.Deck != tt.deck {
				t.Errorf("card %q deck = %q, want %q", tt.id, card.Deck, tt.deck)
			}
			if card.Kind != tt.kind {
				t.Errorf("card %q kind = %q, want %q", tt.id, card.Kind, tt.kind)
			}
			if card.Name == "" || card.Text == "" {
				t.Errorf("card %q must have name and text", tt.id)
			}
		})
	}
}

func TestCards_KleinjiSampleMatchesProtocolExample(t *testing.T) {
	card, ok := content.Cards()["kleinji-07"]
	if !ok {
		t.Fatal("kleinji-07 missing")
	}
	if card.Klein == nil {
		t.Fatal("kleinji-07 has no klein effect")
	}
	if card.Klein.Camp != model.CampBoss {
		t.Errorf("klein camp = %q, want %q", card.Klein.Camp, model.CampBoss)
	}
	if card.Klein.Damage != 1 {
		t.Errorf("klein damage = %d, want 1", card.Klein.Damage)
	}
	if card.Text != "你其实是『ボス』吧。受到 1 点伤害。" {
		t.Errorf("klein text = %q, want the Core README 5.4 example", card.Text)
	}
}

func TestCards_EquipmentMetadata(t *testing.T) {
	cards := content.Cards()

	tests := []struct {
		id    string
		check func(*model.EquipEffect) bool
		field string
	}{
		{id: "moriya_reaper_scythe", field: "damage_bonus", check: func(e *model.EquipEffect) bool { return e.DamageBonus == 1 }},
		{id: "moriya_phoenix", field: "force_attack", check: func(e *model.EquipEffect) bool { return e.ForceAttack }},
		{id: "moriya_poet_and_animal", field: "attack_all", check: func(e *model.EquipEffect) bool { return e.AttackAll }},
		{id: "moriya_pocket_watch", field: "optional", check: func(e *model.EquipEffect) bool { return e.Optional }},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			card := cards[tt.id]
			if card.Equip == nil {
				t.Fatalf("card %q has no equip effect", tt.id)
			}
			if !tt.check(card.Equip) {
				t.Errorf("card %q equip.%s = false", tt.id, tt.field)
			}
		})
	}
}

func TestDeckCards(t *testing.T) {
	cards := content.Cards()

	for _, deck := range []model.DeckID{model.DeckHakurei, model.DeckMoriya, model.DeckKleinji} {
		t.Run(string(deck), func(t *testing.T) {
			ids := content.DeckCards(cards, deck)
			if len(ids) != 16 {
				t.Fatalf("deck %q size = %d, want 16 (%v)", deck, len(ids), ids)
			}
			for _, id := range ids {
				card, ok := cards[id]
				if !ok {
					t.Fatalf("deck %q references unknown card %q", deck, id)
				}
				if card.Deck != deck {
					t.Errorf("deck %q references card %q of deck %q", deck, id, card.Deck)
				}
			}
		})
	}
}

func TestSet_Default(t *testing.T) {
	set := content.Default()

	if len(set.Roles) != 16 {
		t.Errorf("Default().Roles size = %d, want 16", len(set.Roles))
	}
	if len(set.Cards) == 0 {
		t.Error("Default().Cards is empty")
	}
	if _, ok := set.Role(model.RoleReimu); !ok {
		t.Error("Default().Role(reimu) not found")
	}
	if _, ok := set.Role("unknown"); ok {
		t.Error("Default().Role(unknown) found, want missing")
	}
	if _, ok := set.Card("kleinji-07"); !ok {
		t.Error("Default().Card(kleinji-07) not found")
	}
	if _, ok := set.Card("unknown"); ok {
		t.Error("Default().Card(unknown) found, want missing")
	}

	board := set.Board()
	if len(board.Places) != 6 {
		t.Fatalf("board has %d places, want 6", len(board.Places))
	}
	for sum := 2; sum <= 10; sum++ {
		if sum == 7 {
			if _, ok := board.DiceMap[sum]; ok {
				t.Error("dice map must not contain the free-choice sum 7")
			}
			continue
		}
		slot, ok := board.DiceMap[sum]
		if !ok {
			t.Errorf("dice map missing sum %d", sum)
			continue
		}
		if slot < 0 || slot > 5 {
			t.Errorf("dice map sum %d → slot %d out of range", sum, slot)
		}
		if !placeHasNumber(board.Places[slot], sum) {
			t.Errorf("dice map sum %d → slot %d, but that card does not print %d", sum, slot, sum)
		}
	}
}

// placeHasNumber 报告场所卡上是否印有某个骰目号码。
func placeHasNumber(card model.Place, number int) bool {
	for _, n := range card.Numbers {
		if n == number {
			return true
		}
	}
	return false
}

func TestSet_EquipmentAccessors(t *testing.T) {
	set := content.Default()

	t.Run("bonus_stacks", func(t *testing.T) {
		player := &model.Player{Equipment: []string{"moriya_reaper_scythe", "moriya_reaper_scythe"}}
		if got := set.EquipmentBonus(player); got != 2 {
			t.Errorf("EquipmentBonus = %d, want 2 (Q1: 可叠加)", got)
		}
		player.Equipment = append(player.Equipment, "moriya_phoenix")
		if got := set.EquipmentBonus(player); got != 2 {
			t.Errorf("EquipmentBonus = %d, want 2 (火鸟不加算)", got)
		}
		if got := set.EquipmentBonus(&model.Player{}); got != 0 {
			t.Errorf("EquipmentBonus(no equipment) = %d, want 0", got)
		}
		if got := set.EquipmentBonus(nil); got != 0 {
			t.Errorf("EquipmentBonus(nil) = %d, want 0", got)
		}
	})

	t.Run("forced_attack", func(t *testing.T) {
		if !set.EquipmentForcesAttack(&model.Player{Equipment: []string{"moriya_phoenix"}}) {
			t.Error("phoenix must force an attack")
		}
		if set.EquipmentForcesAttack(&model.Player{Equipment: []string{"moriya_reaper_scythe"}}) {
			t.Error("reaper scythe must not force an attack")
		}
	})

	t.Run("attacks_all_in_range", func(t *testing.T) {
		if !set.EquipmentAttacksAllInRange(&model.Player{Equipment: []string{"moriya_poet_and_animal"}}) {
			t.Error("poet and animal must hit everyone in range")
		}
		if set.EquipmentAttacksAllInRange(&model.Player{Equipment: []string{"moriya_phoenix"}}) {
			t.Error("phoenix must not hit everyone")
		}
	})

	t.Run("optional_equipment", func(t *testing.T) {
		player := &model.Player{Equipment: []string{"moriya_phoenix", "moriya_pocket_watch"}}
		optional := set.OptionalEquipment(player)
		if len(optional) != 1 || optional[0] != "moriya_pocket_watch" {
			t.Errorf("OptionalEquipment = %v, want [moriya_pocket_watch]", optional)
		}
	})

	t.Run("handler_lookup", func(t *testing.T) {
		if _, ok := set.CardHandler(content.HandlerHakureiSake); ok {
			t.Error("Phase 3 只建注册表骨架，酒的效果应尚未登记")
		}
	})
}
