package rules_test

import (
	"reflect"
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

func TestEvaluate_CampConditions(t *testing.T) {
	tests := []struct {
		name       string
		setup      func(g *model.Game)
		gameEnd    bool
		wantIDs    []string
		wantReason string
	}{
		{
			name: "boss_wins_jiki_all_dead",
			setup: func(g *model.Game) {
				kill(g, "p-2")
			},
			wantIDs:    []string{"p-1"},
			wantReason: model.ReasonBossAllDead,
		},
		{
			name: "jiki_wins_boss_all_dead",
			setup: func(g *model.Game) {
				kill(g, "p-1")
			},
			wantIDs:    []string{"p-2"},
			wantReason: model.ReasonJikiAllDead,
		},
		{
			name:       "nobody_wins_initially",
			setup:      func(g *model.Game) {},
			wantIDs:    nil,
			wantReason: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 座位：p-1 BOSS（蕾米莉亚）、p-2 自机、p-3 野次马（小町）。
			game := newGame(
				newPlayer("p-1", model.RoleRemilia, 0, 0),
				newPlayer("p-2", model.RoleReimu, 1, 1),
				newPlayer("p-3", model.RoleKomachi, 2, 2),
			)
			tt.setup(game)

			outcome, ok := rules.Evaluate(game, fixedRoles(), tt.gameEnd)
			got := winnerIDs(outcome)
			if !reflect.DeepEqual(got, tt.wantIDs) {
				t.Errorf("winners = %v, want %v", got, tt.wantIDs)
			}
			if len(tt.wantIDs) == 0 && ok {
				t.Error("ok = true, want false")
			}
			if len(tt.wantIDs) > 0 && !ok {
				t.Error("ok = false, want true")
			}
			if outcome.Reason != tt.wantReason {
				t.Errorf("reason = %q, want %q", outcome.Reason, tt.wantReason)
			}
		})
	}
}

func TestEvaluate_BossWinsByYajiumaDeaths(t *testing.T) {
	game := newGame(
		newPlayer("p-1", model.RoleRemilia, 0, 0),
		newPlayer("p-2", model.RoleReimu, 1, 1),
		newPlayer("p-3", model.RoleCirno, 2, 2),
		newPlayer("p-4", model.RoleKaguya, 3, 3),
		newPlayer("p-5", model.RoleParsee, 4, 4),
	)

	if _, ok := rules.Evaluate(game, fixedRoles(), false); ok {
		t.Fatal("two yajiuma deaths must not end the game")
	}

	kill(game, "p-3")
	kill(game, "p-4")
	kill(game, "p-5")

	outcome, ok := rules.Evaluate(game, fixedRoles(), false)
	if !ok {
		t.Fatal("three yajiuma deaths must end the game")
	}
	if outcome.Reason != model.ReasonYajiumaDeaths {
		t.Errorf("reason = %q, want %q", outcome.Reason, model.ReasonYajiumaDeaths)
	}
	want := []string{"p-1"}
	if got := winnerIDs(outcome); !reflect.DeepEqual(got, want) {
		t.Errorf("winners = %v, want %v", got, want)
	}
}

func TestEvaluate_AllRoles(t *testing.T) {
	// 每个角色一条正例（触发后获胜）与一条反例（触发前未获胜）。
	// 座位固定为：被测角色 p-1、自机 p-2、BOSS p-3、野次马 p-4、自机 p-5。
	killCondition := func(g *model.Game) {
		kill(g, "p-3") // 唯一 BOSS 退场 → 自机阵营获胜
	}
	bossCondition := func(g *model.Game) {
		kill(g, "p-2")
		kill(g, "p-5") // 两名自机全部退场 → BOSS 阵营获胜
	}

	tests := []struct {
		name    string
		role    string
		trigger func(g *model.Game, p *model.Player)
	}{
		{name: "reimu", role: model.RoleReimu, trigger: func(g *model.Game, p *model.Player) { killCondition(g) }},
		{name: "marisa", role: model.RoleMarisa, trigger: func(g *model.Game, p *model.Player) { killCondition(g) }},
		{name: "sakuya", role: model.RoleSakuya, trigger: func(g *model.Game, p *model.Player) { killCondition(g) }},
		{name: "youmu", role: model.RoleYoumu, trigger: func(g *model.Game, p *model.Player) { killCondition(g) }},
		{name: "sanae", role: model.RoleSanae, trigger: func(g *model.Game, p *model.Player) { killCondition(g) }},
		{
			name: "remilia", role: model.RoleRemilia,
			trigger: func(g *model.Game, p *model.Player) { bossCondition(g) },
		},
		{
			name: "yuyuko", role: model.RoleYuyuko,
			trigger: func(g *model.Game, p *model.Player) { bossCondition(g) },
		},
		{
			name: "yukari", role: model.RoleYukari,
			trigger: func(g *model.Game, p *model.Player) { bossCondition(g) },
		},
		{
			name: "utsuho", role: model.RoleUtsuho,
			trigger: func(g *model.Game, p *model.Player) { bossCondition(g) },
		},
		{
			name: "nue", role: model.RoleNue,
			trigger: func(g *model.Game, p *model.Player) { bossCondition(g) },
		},
		{
			name: "kaguya", role: model.RoleKaguya,
			trigger: func(g *model.Game, p *model.Player) {
				p.Equipment = []string{"a", "b", "c", "d"}
			},
		},
		{
			name: "komachi", role: model.RoleKomachi,
			trigger: func(g *model.Game, p *model.Player) {
				p.Kills = []model.KillRecord{{Player: "p-4", HP: 9}, {Player: "p-3", HP: 13}, {Player: "p-2", HP: 11}}
			},
		},
		{
			name: "eirin", role: model.RoleEirin,
			trigger: func(g *model.Game, p *model.Player) { killCondition(g) },
		},
		{
			name: "kanako", role: model.RoleKanako,
			trigger: func(g *model.Game, p *model.Player) {
				p.Kills = []model.KillRecord{{Player: "p-5", HP: 14}}
			},
		},
		{
			name: "parsee", role: model.RoleParsee,
			trigger: func(g *model.Game, p *model.Player) { kill(g, p.ID) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			build := func() (*model.Game, *model.Player) {
				player := newPlayer("p-1", tt.role, 0, 0)
				game := newGame(
					player,
					newPlayer("p-2", model.RoleReimu, 1, 1),
					newPlayer("p-3", model.RoleRemilia, 2, 2),
					newPlayer("p-4", model.RoleCirno, 3, 3),
					newPlayer("p-5", model.RoleMarisa, 4, 4),
				)
				return game, player
			}

			game, player := build()
			tt.trigger(game, player)

			outcome, ok := rules.Evaluate(game, fixedRoles(), false)
			if !ok {
				t.Fatalf("%s: expected a winner", tt.role)
			}
			found := false
			for _, w := range outcome.Winners {
				if w.Player == "p-1" {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: player p-1 not among winners %v", tt.role, winnerIDs(outcome))
			}

			// 反例：未触发时应无人获胜。
			negative, _ := build()
			if outcome, ok := rules.Evaluate(negative, fixedRoles(), false); ok {
				t.Errorf("%s: unexpected winners %v before the trigger", tt.role, winnerIDs(outcome))
			}
		})
	}
}

func TestEvaluate_CirnoSurvive(t *testing.T) {
	tests := []struct {
		name    string
		alive   bool
		gameEnd bool
		want    bool
	}{
		{name: "alive_at_game_end", alive: true, gameEnd: true, want: true},
		{name: "alive_mid_game", alive: true, gameEnd: false, want: false},
		{name: "dead_at_game_end", alive: false, gameEnd: true, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cirno := &model.Player{ID: "p-1", Alive: tt.alive, Role: model.RoleCirno, Slot: 0}
			game := newGame(cirno, newPlayer("p-2", model.RoleRemilia, 1, 1))

			_, ok := rules.Evaluate(game, fixedRoles(), tt.gameEnd)
			if ok != tt.want {
				t.Errorf("ok = %v, want %v", ok, tt.want)
			}
		})
	}
}

func TestEvaluate_KaguyaEquipmentThreshold(t *testing.T) {
	tests := []struct {
		name    string
		count   int
		adjust  bool
		players int
		want    bool
	}{
		{name: "four_normal", count: 4, want: true},
		{name: "three_normal", count: 3, want: false},
		{name: "three_adjusted", count: 3, adjust: true, want: true},
		{name: "two_adjusted", count: 2, adjust: true, want: false},
		{name: "duplicates_count_once", count: 4, want: false},
		// 规则 §三：该选择规则限定 3~5 人，6 人局不生效。
		{name: "three_adjusted_six_players", count: 3, adjust: true, players: 6, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kaguya := newPlayer("p-1", model.RoleKaguya, 0, 0)
			for i := 0; i < tt.count; i++ {
				id := string(rune('a' + i))
				if tt.name == "duplicates_count_once" {
					id = "a"
				}
				kaguya.Equipment = append(kaguya.Equipment, id)
			}
			game := newGame(kaguya, newPlayer("p-2", model.RoleRemilia, 1, 1), newPlayer("p-3", model.RoleReimu, 2, 2))
			for index := 3; index < tt.players; index++ {
				game.Players = append(game.Players, newPlayer("p-"+string(rune('0'+index)), model.RoleReimu, index, 2))
			}
			game.Ruleset = model.Ruleset{Mode: model.ModeNormal, HimeKomeAdjust: tt.adjust}

			_, ok := rules.Evaluate(game, fixedRoles(), false)
			if ok != tt.want {
				t.Errorf("ok = %v, want %v", ok, tt.want)
			}
		})
	}
}

func TestEvaluate_KomachiKillsThreshold(t *testing.T) {
	killRecord := model.KillRecord{Player: "p-x", HP: 11}

	tests := []struct {
		name    string
		count   int
		adjust  bool
		players int
		want    bool
	}{
		{name: "three_normal", count: 3, want: true},
		{name: "two_normal", count: 2, want: false},
		{name: "two_adjusted", count: 2, adjust: true, want: true},
		{name: "one_adjusted", count: 1, adjust: true, want: false},
		// 规则 §三：该选择规则限定 3~5 人，6 人局不生效。
		{name: "two_adjusted_six_players", count: 2, adjust: true, players: 6, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			komachi := newPlayer("p-1", model.RoleKomachi, 0, 0)
			for i := 0; i < tt.count; i++ {
				komachi.Kills = append(komachi.Kills, killRecord)
			}
			game := newGame(komachi, newPlayer("p-2", model.RoleRemilia, 1, 1), newPlayer("p-3", model.RoleReimu, 2, 2))
			// Komachi 的用例只关心「击杀数 → 阈值」，这里补足到 6 人以覆盖「6 人局不生效」。
			if tt.players > 3 {
				for index := 3; index < tt.players; index++ {
					game.Players = append(game.Players, newPlayer("p-"+string(rune('0'+index)), model.RoleReimu, index, 2))
				}
			}
			game.Ruleset = model.Ruleset{Mode: model.ModeNormal, HimeKomeAdjust: tt.adjust}

			_, ok := rules.Evaluate(game, fixedRoles(), false)
			if ok != tt.want {
				t.Errorf("ok = %v, want %v", ok, tt.want)
			}
		})
	}
}

func TestEvaluate_EirinFollow(t *testing.T) {
	// 座位 0 永琳、1 自机、2 BOSS、3 自机：永琳右手边（座位 3）是自机，右手边获胜则永琳同胜。
	build := func() (*model.Game, *model.Player) {
		eirin := newPlayer("p-1", model.RoleEirin, 0, 0)
		return newGame(
			eirin,
			newPlayer("p-2", model.RoleReimu, 1, 1),
			newPlayer("p-3", model.RoleRemilia, 2, 2),
			newPlayer("p-4", model.RoleMarisa, 3, 3),
		), eirin
	}

	t.Run("right_hand_winner", func(t *testing.T) {
		game, _ := build()
		kill(game, "p-3") // BOSS 全灭 → 自机（座位 1、3）获胜 → 永琳跟随座位 3 获胜

		outcome, ok := rules.Evaluate(game, fixedRoles(), false)
		if !ok {
			t.Fatal("expected winners")
		}
		want := []string{"p-1", "p-2", "p-4"}
		if got := winnerIDs(outcome); !reflect.DeepEqual(got, want) {
			t.Errorf("winners = %v, want %v", got, want)
		}
	})

	t.Run("left_hand_after_chuuten", func(t *testing.T) {
		game, eirin := build()
		eirin.AbilityUses = map[string]int{model.AbilityEirinChuutenNoTenchi: 1}
		kill(game, "p-3") // 自机获胜；左手边（座位 1）获胜 → 永琳同胜

		outcome, ok := rules.Evaluate(game, fixedRoles(), false)
		if !ok {
			t.Fatal("expected winners")
		}
		want := []string{"p-1", "p-2", "p-4"}
		if got := winnerIDs(outcome); !reflect.DeepEqual(got, want) {
			t.Errorf("winners = %v, want %v", got, want)
		}
	})

	t.Run("eirin_does_not_follow_losing_right_hand", func(t *testing.T) {
		game, _ := build()
		kill(game, "p-2")
		kill(game, "p-4") // BOSS 阵营获胜；永琳的右手边（座位 3 的自机）未获胜 → 永琳不胜

		outcome, ok := rules.Evaluate(game, fixedRoles(), false)
		if !ok {
			t.Fatal("expected winners")
		}
		want := []string{"p-3"}
		if got := winnerIDs(outcome); !reflect.DeepEqual(got, want) {
			t.Errorf("winners = %v, want %v", got, want)
		}
	})

	t.Run("cycle_is_safe", func(t *testing.T) {
		// 造两名「永琳」互相跟随（生产中不会出现，用于验证链式求值不会死循环）。
		game := newGame(
			newPlayer("p-1", model.RoleEirin, 0, 0),
			newPlayer("p-2", model.RoleEirin, 1, 1),
		)
		if _, ok := rules.Evaluate(game, fixedRoles(), false); ok {
			t.Error("mutual followers must not produce a winner")
		}
	})
}

func TestEvaluate_Kanako(t *testing.T) {
	// 固定棋盘：slot 3 是守矢神社，射程配对 {2,3}。
	build := func() (*model.Game, *model.Player) {
		kanako := newPlayer("p-1", model.RoleKanako, 0, 0)
		return newGame(
			kanako,
			newPlayer("p-2", model.RoleRemilia, 1, 1),
		), kanako
	}

	tests := []struct {
		name    string
		setup   func(g *model.Game, p *model.Player)
		gameEnd bool
		want    bool
	}{
		{
			name:  "kills_hp13_target",
			setup: func(g *model.Game, p *model.Player) { p.Kills = []model.KillRecord{{Player: "p-x", HP: 13}} },
			want:  true,
		},
		{
			name:  "kills_hp12_target_only",
			setup: func(g *model.Game, p *model.Player) { p.Kills = []model.KillRecord{{Player: "p-x", HP: 12}} },
			want:  false,
		},
		{
			name: "at_shrine_at_game_end",
			setup: func(g *model.Game, p *model.Player) {
				p.Slot = 3
				g.Ruleset = model.Ruleset{Mode: model.ModeNormal, Abilities: true}
			},
			gameEnd: true,
			want:    true,
		},
		{
			name: "at_shrine_at_game_end_without_abilities",
			setup: func(g *model.Game, p *model.Player) {
				p.Slot = 3
				g.Ruleset = model.Ruleset{Mode: model.ModeBasic}
			},
			gameEnd: true,
			want:    false,
		},
		{
			name: "at_shrine_mid_game",
			setup: func(g *model.Game, p *model.Player) {
				p.Slot = 3
				g.Ruleset = model.Ruleset{Mode: model.ModeNormal, Abilities: true}
			},
			gameEnd: false,
			want:    false,
		},
		{
			name: "in_range_with_onbashira",
			setup: func(g *model.Game, p *model.Player) {
				p.Slot = 2
				p.Equipment = []string{model.CardExpandedOnbashira}
				g.Ruleset = model.Ruleset{Mode: model.ModeNormal, Abilities: true}
			},
			gameEnd: true,
			want:    true,
		},
		{
			name: "in_range_without_onbashira",
			setup: func(g *model.Game, p *model.Player) {
				p.Slot = 2
				g.Ruleset = model.Ruleset{Mode: model.ModeNormal, Abilities: true}
			},
			gameEnd: true,
			want:    false,
		},
		{
			name: "in_range_with_forced_reveal",
			setup: func(g *model.Game, p *model.Player) {
				p.Slot = 2
				p.Equipment = []string{model.CardExpandedOnbashira}
				p.ForcedReveal = true
				g.Ruleset = model.Ruleset{Mode: model.ModeNormal, Abilities: true}
			},
			gameEnd: true,
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			game, kanako := build()
			tt.setup(game, kanako)

			_, ok := rules.Evaluate(game, fixedRoles(), tt.gameEnd)
			if ok != tt.want {
				t.Errorf("ok = %v, want %v", ok, tt.want)
			}
		})
	}
}

func TestEvaluate_Parsee(t *testing.T) {
	tests := []struct {
		name  string
		setup func(g *model.Game, p *model.Player)
		want  bool
	}{
		{
			name: "dies_first",
			setup: func(g *model.Game, p *model.Player) {
				kill(g, "p-1")
			},
			want: true,
		},
		{
			name: "dies_second",
			setup: func(g *model.Game, p *model.Player) {
				kill(g, "p-2")
				kill(g, "p-1")
			},
			want: false,
		},
		{
			name: "last_two_alive",
			setup: func(g *model.Game, p *model.Player) {
				kill(g, "p-2")
				kill(g, "p-3")
			},
			want: true,
		},
		{
			name: "three_alive",
			setup: func(g *model.Game, p *model.Player) {
				kill(g, "p-2")
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsee := newPlayer("p-1", model.RoleParsee, 0, 0)
			game := newGame(
				parsee,
				newPlayer("p-2", model.RoleReimu, 1, 1),
				newPlayer("p-3", model.RoleRemilia, 2, 2),
				newPlayer("p-4", model.RoleMarisa, 3, 3),
			)
			tt.setup(game, parsee)

			_, ok := rules.Evaluate(game, fixedRoles(), false)
			if ok != tt.want {
				t.Errorf("ok = %v, want %v", ok, tt.want)
			}
		})
	}
}

func TestEvaluate_DoesNotMutateGame(t *testing.T) {
	game := newGame(
		newPlayer("p-1", model.RoleKanako, 0, 0),
		newPlayer("p-2", model.RoleReimu, 1, 1),
	)
	before := model.Game{ID: game.ID, Phase: game.Phase, Round: game.Round}

	outcome, _ := rules.Evaluate(game, fixedRoles(), true)
	_ = outcome

	if game.ID != before.ID || game.Phase != before.Phase || game.Round != before.Round || len(game.Events) != 0 {
		t.Error("Evaluate mutated the game")
	}
}

func TestEvaluate_NilGame(t *testing.T) {
	if _, ok := rules.Evaluate(nil, fixedRoles(), false); ok {
		t.Error("Evaluate(nil) returned a winner")
	}
}
