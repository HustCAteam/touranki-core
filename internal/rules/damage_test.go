package rules_test

import (
	"testing"

	"touranki-core/internal/rules"
)

func TestDamage(t *testing.T) {
	tests := []struct {
		name string
		d4   int
		d6   int
		want int
	}{
		{name: "same_dice_fails", d4: 4, d6: 4, want: 0},
		{name: "d6_bigger", d4: 2, d6: 5, want: 3},
		{name: "d4_bigger", d4: 6, d6: 1, want: 5},
		{name: "minimal_diff", d4: 3, d6: 4, want: 1},
		{name: "extremes", d4: 4, d6: 1, want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rules.Damage(tt.d4, tt.d6); got != tt.want {
				t.Errorf("Damage(%d, %d) = %d, want %d", tt.d4, tt.d6, got, tt.want)
			}
		})
	}
}

func TestApplyBonus(t *testing.T) {
	tests := []struct {
		name   string
		damage int
		bonus  int
		want   int
	}{
		{name: "no_bonus", damage: 3, bonus: 0, want: 3},
		{name: "single_equipment", damage: 3, bonus: 1, want: 4},
		{name: "stacked_equipment", damage: 3, bonus: 3, want: 6},
		{name: "negative_bonus_ignored", damage: 2, bonus: -1, want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rules.ApplyBonus(tt.damage, tt.bonus); got != tt.want {
				t.Errorf("ApplyBonus(%d, %d) = %d, want %d", tt.damage, tt.bonus, got, tt.want)
			}
		})
	}
}

func TestHeal(t *testing.T) {
	tests := []struct {
		name   string
		damage int
		amount int
		want   int
	}{
		{name: "clamp_to_zero", damage: 3, amount: 5, want: 0},
		{name: "exact", damage: 3, amount: 3, want: 0},
		{name: "partial", damage: 5, amount: 2, want: 3},
		{name: "unharmed_is_noop", damage: 0, amount: 3, want: 0},
		{name: "zero_amount_is_noop", damage: 4, amount: 0, want: 4},
		{name: "negative_amount_is_noop", damage: 4, amount: -2, want: 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rules.Heal(tt.damage, tt.amount); got != tt.want {
				t.Errorf("Heal(%d, %d) = %d, want %d", tt.damage, tt.amount, got, tt.want)
			}
		})
	}
}

func TestRerollHeal(t *testing.T) {
	tests := []struct {
		name string
		d4   int
		d6   int
		want int
	}{
		{name: "same_dice_no_heal", d4: 2, d6: 2, want: 0},
		{name: "diff_one_no_heal", d4: 3, d6: 4, want: 0},
		{name: "diff_five", d4: 1, d6: 6, want: 4},
		{name: "diff_three", d4: 4, d6: 1, want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rules.RerollHeal(tt.d4, tt.d6); got != tt.want {
				t.Errorf("RerollHeal(%d, %d) = %d, want %d", tt.d4, tt.d6, got, tt.want)
			}
		})
	}
}
