package rules_test

import (
	"reflect"
	"slices"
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
			wantReason: model.ReasonJikiAllDead,
		},
		{
			name: "jiki_wins_boss_all_dead",
			setup: func(g *model.Game) {
				kill(g, "p-1")
			},
			wantIDs:    []string{"p-2"},
			wantReason: model.ReasonBossAllDead,
		},
		{
			name: "both_camps_wiped_only_boss_wins",
			setup: func(g *model.Game) {
				kill(g, "p-1")
				kill(g, "p-2")
			},
			wantIDs:    []string{"p-1"},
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

func TestEvaluate_YajiumaPriority(t *testing.T) {
	tests := []struct {
		name       string
		campWins   bool
		gameEnd    bool
		wantIDs    []string
		wantReason string
	}{
		{
			name:       "individual_triggers_without_awarding_camps",
			wantIDs:    []string{"p-1"},
			wantReason: model.ReasonYajiumaWin,
		},
		{
			name:       "individual_terminal_adds_survivor",
			gameEnd:    true,
			wantIDs:    []string{"p-1", "p-4"},
			wantReason: model.ReasonYajiumaWin,
		},
		{
			name:       "individual_excludes_winning_camp",
			campWins:   true,
			wantIDs:    []string{"p-1"},
			wantReason: model.ReasonYajiumaWin,
		},
		{
			name:       "only_qualified_individuals_share_terminal_win",
			campWins:   true,
			gameEnd:    true,
			wantIDs:    []string{"p-1", "p-4"},
			wantReason: model.ReasonYajiumaWin,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kaguya := newPlayer("p-1", model.RoleKaguya, 0, 0)
			kaguya.Equipment = []string{"a", "b", "c", "d"}
			game := newGame(
				kaguya,
				newPlayer("p-2", model.RoleReimu, 1, 1),
				newPlayer("p-3", model.RoleRemilia, 2, 2),
				newPlayer("p-4", model.RoleCirno, 3, 3),
				newPlayer("p-5", model.RoleKomachi, 4, 4),
				newPlayer("p-6", model.RoleCirno, 5, 5),
			)
			kill(game, "p-6") // 死亡琪露诺与未完成击杀条件的小町都不能自动获胜。
			if tt.campWins {
				kill(game, "p-3")
			}
			outcome, ok := rules.Evaluate(game, fixedRoles(), tt.gameEnd)
			if !ok {
				t.Fatal("expected winners")
			}
			if got := winnerIDs(outcome); !reflect.DeepEqual(got, tt.wantIDs) {
				t.Errorf("winners = %v, want %v", got, tt.wantIDs)
			}
			if outcome.Reason != tt.wantReason {
				t.Errorf("reason = %q, want %q", outcome.Reason, tt.wantReason)
			}
		})
	}
}

func TestEvaluate_ThirdYajiumaDeathConflicts(t *testing.T) {
	game := newGame(
		newPlayer("boss", model.RoleRemilia, 0, 0),
		newPlayer("jiki", model.RoleReimu, 1, 1),
		newPlayer("dead-jiki", model.RoleMarisa, 2, 1),
		newPlayer("a", model.RoleKaguya, 3, 2),
		newPlayer("b", model.RoleKomachi, 4, 3),
		newPlayer("c", model.RoleParsee, 5, 4),
		newPlayer("cirno", model.RoleCirno, 6, 5),
	)
	for _, id := range []string{"dead-jiki", "a", "b", "c", "boss"} {
		kill(game, id)
	}
	// 同一批满足 BOSS 全灭和第三名野次马死亡：只选自机，包含先前退场的队友。
	out, ok := rules.Evaluate(game, fixedRoles(), false)
	if !ok || out.Reason != model.ReasonBossAllDead || !slices.Equal(winnerIDs(out), []string{"jiki", "dead-jiki"}) {
		t.Fatalf("camp priority: %+v", out)
	}
	out, ok = rules.Evaluate(game, fixedRoles(), true)
	if !ok || out.Reason != model.ReasonYajiumaWin || !slices.Equal(winnerIDs(out), []string{"cirno"}) {
		t.Fatalf("end-only victory: %+v", out)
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
				p.Kills = []model.KillRecord{{Player: "p-4", HP: 9, PriorDeaths: 1}}
			},
		},
		{
			name: "eirin", role: model.RoleEirin,
			trigger: func(g *model.Game, p *model.Player) {
				right := g.Players[len(g.Players)-1]
				right.Role = model.RoleKaguya
				right.Equipment = []string{"a", "b", "c", "d"}
			},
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
		{name: "duplicate_instances_count", count: 4, want: true},
		// 规则 §三：该选择规则限定 3~5 人，6 人局不生效。
		{name: "three_adjusted_six_players", count: 3, adjust: true, players: 6, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kaguya := newPlayer("p-1", model.RoleKaguya, 0, 0)
			for i := 0; i < tt.count; i++ {
				id := string(rune('a' + i))
				if tt.name == "duplicate_instances_count" {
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

func TestEvaluate_KomachiKillsAfterRequiredDeaths(t *testing.T) {
	tests := []struct {
		name        string
		players     int
		adjust      bool
		priorDeaths []int
		want        bool
	}{
		{name: "three_players_none_before_kill", players: 3, priorDeaths: []int{0}},
		{name: "three_players_one_before_kill", players: 3, priorDeaths: []int{1}, want: true},
		{name: "three_adjusted_one_late_kill", players: 3, adjust: true, priorDeaths: []int{1}},
		{name: "four_adjusted_one_late_kill", players: 4, adjust: true, priorDeaths: []int{2}},
		{name: "five_players_one_before_kill", players: 5, priorDeaths: []int{1}, want: true},
		{name: "five_adjusted_one_late_kill", players: 5, adjust: true, priorDeaths: []int{2}},
		{name: "five_adjusted_two_kills", players: 5, adjust: true, priorDeaths: []int{0, 1}, want: true},
		{name: "five_adjusted_over_threshold", players: 5, adjust: true, priorDeaths: []int{0, 1, 2}, want: true},
		{name: "six_players_one_before_kill", players: 6, priorDeaths: []int{1}},
		{name: "six_players_two_before_kill", players: 6, priorDeaths: []int{2}, want: true},
		{name: "six_adjust_ignored_two_early_kills", players: 6, adjust: true, priorDeaths: []int{0, 1}},
		{name: "six_adjust_ignored_one_late_kill", players: 6, adjust: true, priorDeaths: []int{2}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			komachi := newPlayer("p-1", model.RoleKomachi, 0, 0)
			players := []*model.Player{
				komachi,
				newPlayer("p-2", model.RoleRemilia, 1, 1),
				newPlayer("p-3", model.RoleReimu, 2, 2),
				newPlayer("p-4", model.RoleMarisa, 3, 3),
				newPlayer("p-5", model.RoleYuyuko, 4, 4),
				newPlayer("p-6", model.RoleCirno, 5, 5),
			}
			game := newGame(players[:tt.players]...)
			game.Ruleset.HimeKomeAdjust = tt.adjust
			for _, prior := range tt.priorDeaths {
				komachi.Kills = append(komachi.Kills, model.KillRecord{Player: players[prior+1].ID, PriorDeaths: prior})
			}
			for _, victim := range players[1 : tt.priorDeaths[len(tt.priorDeaths)-1]+2] {
				kill(game, victim.ID)
			}

			outcome, _ := rules.Evaluate(game, fixedRoles(), false)
			if got := slices.Contains(winnerIDs(outcome), komachi.ID); got != tt.want {
				t.Errorf("winners = %v, want Komachi win = %v", winnerIDs(outcome), tt.want)
			}
		})
	}
}

func TestEvaluate_EirinFollow(t *testing.T) {
	// 座位 0 永琳；右手边是最后一席，使用壶中天地后改为左手边（座位 1）。
	build := func(rightRole string) (*model.Game, *model.Player) {
		eirin := newPlayer("p-1", model.RoleEirin, 0, 0)
		return newGame(
			eirin,
			newPlayer("p-2", model.RoleReimu, 1, 1),
			newPlayer("p-3", model.RoleRemilia, 2, 2),
			newPlayer("p-4", rightRole, 3, 3),
		), eirin
	}

	t.Run("right_hand_yajiuma_winner", func(t *testing.T) {
		game, _ := build(model.RoleKaguya)
		game.Players[3].Equipment = []string{"a", "b", "c", "d"}

		outcome, ok := rules.Evaluate(game, fixedRoles(), false)
		if !ok {
			t.Fatal("expected winners")
		}
		want := []string{"p-1", "p-4"}
		if got := winnerIDs(outcome); !reflect.DeepEqual(got, want) {
			t.Errorf("winners = %v, want %v", got, want)
		}
	})

	t.Run("left_hand_after_chuuten", func(t *testing.T) {
		game, eirin := build(model.RoleCirno)
		eirin.AbilityUses = map[string]int{model.AbilityEirinChuutenNoTenchi: 1}
		left := game.Players[1]
		left.Role = model.RoleKaguya
		left.Equipment = []string{"a", "b", "c", "d"}

		outcome, ok := rules.Evaluate(game, fixedRoles(), false)
		if !ok {
			t.Fatal("expected winners")
		}
		want := []string{"p-1", "p-2"}
		if got := winnerIDs(outcome); !reflect.DeepEqual(got, want) {
			t.Errorf("winners = %v, want %v", got, want)
		}
	})

	t.Run("eirin_follows_qualifying_camp_without_sharing_its_win", func(t *testing.T) {
		game, _ := build(model.RoleMarisa)
		kill(game, "p-3") // 右邻自机达标，永琳以个人条件获胜。

		outcome, ok := rules.Evaluate(game, fixedRoles(), false)
		if !ok {
			t.Fatal("expected winners")
		}
		if outcome.Reason != model.ReasonYajiumaWin || !slices.Equal(winnerIDs(outcome), []string{"p-1"}) {
			t.Errorf("expected only Eirin, got %+v", outcome)
		}
	})

	t.Run("left_hand_boss_loses_to_personal_winner", func(t *testing.T) {
		game, eirin := build(model.RoleKaguya)
		eirin.AddUse(model.AbilityEirinChuutenNoTenchi)
		game.Players[1].Role, game.Players[2].Role = model.RoleRemilia, model.RoleReimu
		game.Players[3].Equipment = []string{"a", "b", "c", "d"}
		kill(game, "p-3")
		outcome, ok := rules.Evaluate(game, fixedRoles(), true)
		if !ok || outcome.Reason != model.ReasonYajiumaWin || !slices.Equal(winnerIDs(outcome), []string{"p-4"}) {
			t.Fatalf("eliminating the Jiki cannot override Kaguya: %+v", outcome)
		}
	})

	t.Run("follows_cirno_only_at_game_end", func(t *testing.T) {
		game, _ := build(model.RoleCirno)
		kill(game, "p-3")
		outcome, ok := rules.Evaluate(game, fixedRoles(), true)
		if !ok || outcome.Reason != model.ReasonYajiumaWin || !slices.Equal(winnerIDs(outcome), []string{"p-1", "p-4"}) {
			t.Fatalf("Eirin must share her right neighbor Cirno's win: %+v", outcome)
		}
	})

	t.Run("dead_right_neighbor_is_not_skipped", func(t *testing.T) {
		game, _ := build(model.RoleCirno)
		kill(game, "p-4")
		kill(game, "p-2") // 下一位存活的 p-3 获胜，并非永琳的右邻。
		outcome, _ := rules.Evaluate(game, fixedRoles(), false)
		if got := winnerIDs(outcome); !reflect.DeepEqual(got, []string{"p-3"}) {
			t.Errorf("winners = %v, want only p-3", got)
		}
	})

	t.Run("switched_dead_left_neighbor_wins", func(t *testing.T) {
		game, eirin := build(model.RoleCirno)
		eirin.AddUse(model.AbilityEirinChuutenNoTenchi)
		game.Players[1].Role = model.RoleParsee
		kill(game, "p-2") // 帕露西首死获胜，左邻仍是她。
		outcome, _ := rules.Evaluate(game, fixedRoles(), false)
		if got := winnerIDs(outcome); !reflect.DeepEqual(got, []string{"p-1", "p-2"}) {
			t.Errorf("winners = %v, want p-1 and p-2", got)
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
			want:    true,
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
