package rules_test

import (
	"reflect"
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

func TestInRange(t *testing.T) {
	board := fixedBoard()
	tests := []struct {
		name string
		from int
		to   int
		want bool
	}{
		// 三大區域：命莲寺-守矢神社（2-3）、博丽神社-永远亭（1-4）、人类村落-魔法之森（0-5）。
		{name: "same_slot", from: 2, to: 2, want: true},
		{name: "pair_kleinji_moriya", from: 2, to: 3, want: true},
		{name: "pair_kleinji_moriya_reversed", from: 3, to: 2, want: true},
		{name: "pair_hakurei_eientei", from: 1, to: 4, want: true},
		{name: "pair_village_forest", from: 5, to: 0, want: true},
		{name: "outside_range", from: 0, to: 2, want: false},
		{name: "outside_range_2", from: 1, to: 2, want: false},
		{name: "negative_slot", from: -1, to: 0, want: false},
		{name: "too_large_slot", from: 0, to: 6, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rules.InRange(board, tt.from, tt.to); got != tt.want {
				t.Errorf("InRange(%d, %d) = %v, want %v", tt.from, tt.to, got, tt.want)
			}
		})
	}
}

func TestAdjacent(t *testing.T) {
	board := fixedBoard()
	tests := []struct {
		name string
		from int
		to   int
		want bool
	}{
		// 相邻 = 同一區域的另一张场所卡（维护者口径）：相邻关系与射程共用同一组配对。
		{name: "same_area", from: 0, to: 5, want: true},
		{name: "same_area_reverse", from: 5, to: 0, want: true},
		{name: "other_area", from: 0, to: 2, want: false},
		{name: "same_slot", from: 3, to: 3, want: false},
		{name: "invalid", from: -1, to: 0, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rules.Adjacent(board, tt.from, tt.to); got != tt.want {
				t.Errorf("Adjacent(%d, %d) = %v, want %v", tt.from, tt.to, got, tt.want)
			}
		})
	}
}

func TestLegalAttackTargets(t *testing.T) {
	tests := []struct {
		name     string
		attacker *model.Player
		others   []*model.Player
		want     []string
	}{
		{
			name:     "range_pair_and_same_slot",
			attacker: newPlayer("p-1", model.RoleReimu, 0, 2),
			others: []*model.Player{
				newPlayer("p-2", model.RoleRemilia, 1, 3), // 射程内（配对 2-3）
				newPlayer("p-3", model.RoleYukari, 2, 2),  // 射程内（同场所）
				newPlayer("p-4", model.RoleMarisa, 3, 0),  // 射程外
				newPlayer("p-5", model.RoleYuyuko, 4, 4),  // 射程外
			},
			want: []string{"p-2", "p-3"},
		},
		{
			name:     "skips_dead_players",
			attacker: newPlayer("p-1", model.RoleReimu, 0, 2),
			others: []*model.Player{
				{ID: "p-2", Seat: 1, Alive: false, Role: model.RoleRemilia, Slot: 3},
				newPlayer("p-3", model.RoleYukari, 2, 3),
			},
			want: []string{"p-3"},
		},
		{
			name:     "no_target_in_range",
			attacker: newPlayer("p-1", model.RoleReimu, 0, 2),
			others:   []*model.Player{newPlayer("p-2", model.RoleRemilia, 1, 4)},
			want:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			players := append([]*model.Player{tt.attacker}, tt.others...)
			got := rules.LegalAttackTargets(newGame(players...), tt.attacker.ID)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("LegalAttackTargets = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLegalAttackTargets_UnknownAttacker(t *testing.T) {
	game := newGame(newPlayer("p-1", model.RoleReimu, 0, 2))
	if got := rules.LegalAttackTargets(game, "p-9"); got != nil {
		t.Errorf("LegalAttackTargets(unknown) = %v, want nil", got)
	}
	if got := rules.LegalAttackTargets(nil, "p-1"); got != nil {
		t.Errorf("LegalAttackTargets(nil game) = %v, want nil", got)
	}
}
