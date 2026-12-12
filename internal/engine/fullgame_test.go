package engine_test

import (
	"fmt"
	"testing"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
	"touranki-core/internal/rules"
)

// TestFullGame 打完整局（S23 / S24 的验证价值在这里实现）。
//
// 为什么不固化成 test/scenarios 里的 JSONL：整局要上百条请求，每条响应都含全量 state 与
// 全部玩家视图（3~5 人 × 20~40KB），归档会膨胀到数 MB；而整局的断言点只有「能正常走到终局、
// 终局结果合法、困难模式出现审判员公示」，用可执行测试表达更合适（协议层流程已由 S01~S27 覆盖）。
func TestFullGame(t *testing.T) {
	tests := []struct {
		name      string
		players   int
		ruleset   model.Ruleset
		wantJudge bool // 是否要求出现过 judge_check（困难 / Lunatic 的审判员公示）
	}{
		{
			name:      "3p_normal",
			players:   3,
			ruleset:   model.Ruleset{Mode: model.ModeNormal, Abilities: true},
			wantJudge: false,
		},
		{
			name:      "5p_hard",
			players:   5,
			ruleset:   model.Ruleset{Mode: model.ModeHard, Abilities: true},
			wantJudge: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			finished := 0
			for seed := int64(1); seed <= 20; seed++ {
				result, judgeSeen, ok := playGame(t, seed, tt.players, tt.ruleset)
				if !ok {
					continue
				}
				finished++
				if tt.wantJudge && !judgeSeen {
					t.Errorf("seed %d: hard mode finished without a judge_check event", seed)
				}
				if result == nil || result.Reason == "" {
					t.Fatalf("seed %d: finished without a reason", seed)
				}
				if len(result.Winners) == 0 {
					t.Fatalf("seed %d: finished without winners", seed)
				}
				for _, winner := range result.Winners {
					if winner.Player == "" || winner.Camp == "" || winner.Camp != result.Winners[0].Camp ||
						(winner.Camp == model.CampYajiuma) != (result.Reason == model.ReasonYajiumaWin) {
						t.Errorf("seed %d: inconsistent winners %+v", seed, result)
					}
				}
				if finished >= 3 {
					return // 至少 3 个种子能打完就够
				}
			}
			t.Fatalf("only %d of 20 seeds reached a finished game", finished)
		})
	}
}

// playGame 用「能打就打、其余一律放弃」的策略打一整局。
//
// 返回值：终局结果、是否出现过 judge_check、是否在预算内打到 finished。
func playGame(t *testing.T, seed int64, players int, rs model.Ruleset) (*model.Result, bool, bool) {
	t.Helper()
	run := engine.New(engine.Options{Content: content.Default(), Logger: zap.NewNop()})

	specs := make([]engine.PlayerSpec, 0, players)
	for i := 0; i < players; i++ {
		id := fmt.Sprintf("p-%d", i+1)
		specs = append(specs, engine.PlayerSpec{ID: id, Name: id, Seat: i})
	}

	game, err := run.Create(engine.CreateSpec{
		GameID:  "g-1",
		Players: specs,
		Ruleset: rs,
		RNG:     rng.New(seed).State(),
	})
	if err != nil {
		return nil, false, false
	}

	judgeSeen := false
	track := func(events []model.Event) {
		for _, event := range events {
			if event.Type == model.EventJudgeCheck {
				judgeSeen = true
			}
		}
	}

	events, err := run.Do(game, engine.Action{Type: engine.ActionStart})
	if err != nil {
		return nil, false, false
	}
	track(events)

	// settle 回应所有待处理选择：是非询问一律「不使用」，其余取第一个选项。
	settle := func() bool {
		for guard := 0; game.Pending != nil; guard++ {
			if guard > 12 {
				return false
			}
			pending := game.Pending
			option := pending.Options[0]
			if pending.Kind == model.PromptYesNo {
				option = pending.Options[len(pending.Options)-1]
			}
			events, err := run.Do(game, engine.Action{
				Type:     engine.ActionRespond,
				From:     pending.Player,
				PromptID: pending.ID,
				Value:    option.Value,
			})
			if err != nil {
				return false
			}
			track(events)
		}
		return true
	}

	for turn := 0; turn < 200 && game.Phase == model.PhaseRunning; turn++ {
		if !settle() {
			t.Logf("seed %d turn %d: settle failed (pending=%+v)", seed, turn, game.Pending)
			return nil, judgeSeen, false
		}
		if game.Turn.Step != model.StepMove {
			t.Logf("seed %d turn %d: step = %q (phase=%q)", seed, turn, game.Turn.Step, game.Phase)
			return nil, judgeSeen, false
		}
		from := game.Turn.Player

		events, err := run.Do(game, engine.Action{Type: engine.ActionMove, From: from, MoveMode: engine.MoveDice})
		if err != nil {
			t.Logf("seed %d turn %d: move failed: %v", seed, turn, err)
			return nil, judgeSeen, false
		}
		track(events)
		if !settle() {
			t.Logf("seed %d turn %d: settle after move failed (pending=%+v)", seed, turn, game.Pending)
			return nil, judgeSeen, false
		}
		if game.Phase != model.PhaseRunning {
			break
		}

		// 场所行动一律放弃。
		events, err = run.Do(game, engine.Action{Type: engine.ActionPass, From: from})
		if err != nil {
			t.Logf("seed %d turn %d: area pass failed: %v", seed, turn, err)
			return nil, judgeSeen, false
		}
		track(events)
		if game.Phase != model.PhaseRunning {
			break
		}

		// 能打就打第一个合法目标；攻击动作本身就会结束回合（攻击帧结束时推进到 turn_end）。
		targets := rules.LegalAttackTargets(game, from)
		if len(targets) > 0 {
			events, err = run.Do(game, engine.Action{
				Type: engine.ActionAttack, From: from, Targets: []string{targets[0]},
			})
			if err != nil {
				t.Logf("seed %d turn %d: attack failed: %v", seed, turn, err)
				return nil, judgeSeen, false
			}
			track(events)
			if !settle() {
				t.Logf("seed %d turn %d: settle after attack failed (pending=%+v)", seed, turn, game.Pending)
				return nil, judgeSeen, false
			}
			continue
		}

		// 没有目标时放弃攻击步骤，回合结束。
		if _, err := run.Do(game, engine.Action{Type: engine.ActionPass, From: from}); err != nil {
			t.Logf("seed %d turn %d: attack-step pass failed: %v (step=%q)", seed, turn, err, game.Turn.Step)
			return nil, judgeSeen, false
		}
	}

	if game.Phase != model.PhaseFinished {
		alive, damage := 0, 0
		for _, p := range game.Players {
			if p.Alive {
				alive++
			}
			damage += p.Damage
		}
		t.Logf("seed %d: phase=%q alive=%d total_damage=%d turn=%s step=%q",
			seed, game.Phase, alive, damage, game.Turn.Player, game.Turn.Step)
		return nil, judgeSeen, false
	}
	return game.Result, judgeSeen, true
}
