package rules_test

import (
	"strconv"
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// revealGame 构造一个只用于公开条件求值的对局：p-1 为被测角色，p-2 为陪衬。
func revealGame(role string) (*model.Game, *model.Player) {
	player := newPlayer("p-1", role, 0, 0)
	game := newGame(player, newPlayer("p-2", model.RoleCirno, 1, 1))
	game.Ruleset = model.Ruleset{Mode: model.ModeNormal, Abilities: true, RevealCondition: true}
	return game, player
}

func TestCanReveal_Youmu(t *testing.T) {
	tests := []struct {
		damage int
		want   bool
	}{
		{damage: 0, want: false},
		{damage: 3, want: false},
		{damage: 4, want: true},
		{damage: 5, want: true},
		{damage: 6, want: true},
		{damage: 7, want: false},
		{damage: 8, want: true},
		{damage: 9, want: true},
		{damage: 10, want: false},
	}

	for _, tt := range tests {
		t.Run("damage_"+strconv.Itoa(tt.damage), func(t *testing.T) {
			game, youmu := revealGame(model.RoleYoumu)
			youmu.Damage = tt.damage

			for _, restricted := range []bool{false, true} {
				game.Ruleset.RevealCondition = restricted
				if got := rules.CanReveal(game, fixedRoles(), youmu.ID); got != tt.want {
					t.Errorf("reveal_condition=%t: CanReveal = %v, want %v", restricted, got, tt.want)
				}
			}
		})
	}
}

func TestCanReveal_Remilia(t *testing.T) {
	tests := []struct {
		name            string
		damage          int
		revealPermitted bool
		want            bool
	}{
		{name: "damage_3_blocked", damage: 3, want: false},
		{name: "damage_8_blocked", damage: 8, want: false},
		{name: "damage_9_allowed", damage: 9, want: true},
		{name: "damage_10_allowed", damage: 10, want: true},
		{name: "servant_fly_permission", damage: 0, revealPermitted: true, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			game, remilia := revealGame(model.RoleRemilia)
			remilia.Damage = tt.damage
			remilia.RevealPermission = tt.revealPermitted

			for _, restricted := range []bool{false, true} {
				game.Ruleset.RevealCondition = restricted
				if got := rules.CanReveal(game, fixedRoles(), "p-1"); got != tt.want {
					t.Errorf("reveal_condition=%t: CanReveal = %v, want %v", restricted, got, tt.want)
				}
			}
		})
	}
}

func TestCanReveal_YukariAndUnrestricted(t *testing.T) {
	t.Run("yukari_has_no_active_limit", func(t *testing.T) {
		game, yukari := revealGame(model.RoleYukari)
		yukari.Damage = 0

		if !rules.CanReveal(game, fixedRoles(), "p-1") {
			t.Error("CanReveal(yukari) = false, want true")
		}
	})

	t.Run("unrestricted_role", func(t *testing.T) {
		game, _ := revealGame(model.RoleReimu)

		if !rules.CanReveal(game, fixedRoles(), "p-1") {
			t.Error("CanReveal(reimu) = false, want true")
		}
	})

	t.Run("unknown_player", func(t *testing.T) {
		game, _ := revealGame(model.RoleReimu)

		if rules.CanReveal(game, fixedRoles(), "p-9") {
			t.Error("CanReveal(unknown player) = true, want false")
		}
		if rules.CanReveal(nil, fixedRoles(), "p-1") {
			t.Error("CanReveal(nil game) = true, want false")
		}
	})
}

func TestCanReveal_Kanako(t *testing.T) {
	tests := []struct {
		name      string
		player    string
		step      model.Step
		equipment []string
		want      bool
	}{
		{name: "turn_start_with_onbashira", player: "p-1", step: model.StepTurnStart, equipment: []string{model.CardExpandedOnbashira}, want: true},
		{name: "turn_start_without_onbashira", player: "p-1", step: model.StepTurnStart, want: false},
		{name: "mid_turn_with_onbashira", player: "p-1", step: model.StepAttack, equipment: []string{model.CardExpandedOnbashira}, want: false},
		{name: "other_players_turn", player: "p-2", step: model.StepTurnStart, equipment: []string{model.CardExpandedOnbashira}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			game, kanako := revealGame(model.RoleKanako)
			kanako.Equipment = tt.equipment
			game.Turn = model.TurnState{Player: tt.player, Step: tt.step}

			if got := rules.CanReveal(game, fixedRoles(), "p-1"); got != tt.want {
				t.Errorf("CanReveal = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCanReveal_YoumuGungnirException(t *testing.T) {
	game, youmu := revealGame(model.RoleYoumu)
	youmu.Damage = 7
	youmu.Equipment = []string{model.CardGungnir}
	if !rules.CanReveal(game, fixedRoles(), youmu.ID) {
		t.Fatal("Gungnir must override Youmu's damage restriction")
	}
	youmu.Equipment = nil
	if rules.CanReveal(game, fixedRoles(), youmu.ID) {
		t.Fatal("losing Gungnir must also remove the exception")
	}
}

func TestMustReveal_Yukari(t *testing.T) {
	tests := []struct {
		name     string
		damage   int
		revealed bool
		ruleSet  bool
		want     bool
	}{
		{name: "damage_8", damage: 8, ruleSet: true, want: true},
		{name: "damage_9", damage: 9, ruleSet: true, want: true},
		{name: "damage_7", damage: 7, ruleSet: true, want: false},
		{name: "damage_10", damage: 10, ruleSet: true, want: false},
		{name: "already_revealed", damage: 8, revealed: true, ruleSet: true, want: false},
		{name: "rule_disabled", damage: 8, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			game, yukari := revealGame(model.RoleYukari)
			yukari.Damage = tt.damage
			yukari.Revealed = tt.revealed
			game.Ruleset.RevealCondition = tt.ruleSet

			if got := rules.MustReveal(game, fixedRoles(), "p-1"); got != tt.want {
				t.Errorf("MustReveal = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMustReveal_Kanako(t *testing.T) {
	tests := []struct {
		name  string
		kills []model.KillRecord
		want  bool
	}{
		{name: "killed_hp12", kills: []model.KillRecord{{Player: "p-x", HP: 12}}, want: true},
		{name: "killed_hp13", kills: []model.KillRecord{{Player: "p-x", HP: 13}}, want: false},
		{name: "no_kills", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			game, kanako := revealGame(model.RoleKanako)
			kanako.Kills = tt.kills

			if got := rules.MustReveal(game, fixedRoles(), "p-1"); got != tt.want {
				t.Errorf("MustReveal = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMustReveal_OtherRoles(t *testing.T) {
	t.Run("youmu_never_forced", func(t *testing.T) {
		game, youmu := revealGame(model.RoleYoumu)
		youmu.Damage = 8

		if rules.MustReveal(game, fixedRoles(), "p-1") {
			t.Error("MustReveal(youmu) = true, want false")
		}
	})

	t.Run("unknown_player", func(t *testing.T) {
		game, _ := revealGame(model.RoleYukari)

		if rules.MustReveal(game, fixedRoles(), "p-9") {
			t.Error("MustReveal(unknown player) = true, want false")
		}
		if rules.MustReveal(nil, fixedRoles(), "p-1") {
			t.Error("MustReveal(nil game) = true, want false")
		}
	})
}
