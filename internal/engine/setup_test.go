package engine_test

import (
	"reflect"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
)

// startGame 建立并开始一局 n 人（给定规则）的对局。
func startGame(t *testing.T, e *engine.Engine, seed int64, players int, rs model.Ruleset) *model.Game {
	t.Helper()
	g, err := e.Create(engine.CreateSpec{
		GameID:       "g-1",
		Players:      testPlayers(players),
		Ruleset:      rs,
		Seed:         seed,
		SeedProvided: true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionStart})
	settlePlacement(t, e, g)
	return g
}

// settlePlacement 把开局落位帧走完：掷骰落位是自动的，掷出 7 的玩家由测试替他选第一个场所。
func settlePlacement(t *testing.T, e *engine.Engine, g *model.Game) {
	t.Helper()
	for guard := 0; guard < 32 && g.Pending != nil && g.Pending.Kind == model.PromptChoosePlace; guard++ {
		doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: g.Pending.Player,
			PromptID: g.Pending.ID, Value: g.Pending.Options[0].Value,
		})
	}
}

func TestSetup_DeterministicAcrossRuns(t *testing.T) {
	// 回归背景：Lunatic 的乱序池曾用 `for range map` 洗牌，随机流的消费顺序随 map 迭代
	// 顺序变化，同一种子在不同进程里会发出不同角色（R-5）。因此这里覆盖全部模式，并且每种
	// 模式重复多次 —— 单次对照可能恰好一致，重复才能稳定暴露顺序依赖。
	build := func(mode model.Mode) *model.Game {
		e := newEngine()
		return startGame(t, e, 98765, 5, model.Ruleset{Mode: mode, Abilities: mode != model.ModeBasic})
	}

	for _, mode := range []model.Mode{model.ModeBasic, model.ModeNormal, model.ModeHard, model.ModeLunatic} {
		t.Run(string(mode), func(t *testing.T) {
			first := build(mode)
			for attempt := range 5 {
				again := build(mode)
				if !reflect.DeepEqual(rolesOf(first), rolesOf(again)) {
					t.Fatalf("第 %d 次重复的角色分配不同：%v vs %v", attempt+1, rolesOf(first), rolesOf(again))
				}
				if !reflect.DeepEqual(first.Board, again.Board) {
					t.Fatalf("第 %d 次重复的棋盘不同", attempt+1)
				}
				if !reflect.DeepEqual(deckCards(first), deckCards(again)) {
					t.Fatalf("第 %d 次重复的牌序不同", attempt+1)
				}
				if first.Turn.Player != again.Turn.Player {
					t.Fatalf("第 %d 次重复的先手不同：%q vs %q", attempt+1, first.Turn.Player, again.Turn.Player)
				}
			}
		})
	}
}

func TestSetup_Modes(t *testing.T) {
	tests := []struct {
		name        string
		mode        model.Mode
		players     int
		wantJudge   int
		wantBossMin int
		wantJikiMin int
	}{
		{name: "basic_3p", mode: model.ModeBasic, players: 3, wantJudge: 0, wantBossMin: 1, wantJikiMin: 1},
		{name: "normal_4p", mode: model.ModeNormal, players: 4, wantJudge: 0, wantBossMin: 1, wantJikiMin: 1},
		{name: "normal_8p", mode: model.ModeNormal, players: 8, wantJudge: 0, wantBossMin: 3, wantJikiMin: 3},
		{name: "hard_6p", mode: model.ModeHard, players: 6, wantJudge: 1, wantBossMin: 2, wantJikiMin: 2},
		// 注意事项：阵营配额（按人数/模式规定自机与 BOSS 的数量）尚未实现，角色池只有 16 张
		// 真实角色（全量 40 张），因此这里只断言「都有人」；配额与角色数据落地后收紧（见 docs/PROGRESS.md）。
		{name: "hard_7p", mode: model.ModeHard, players: 7, wantJudge: 1, wantBossMin: 1, wantJikiMin: 1},
		{name: "lunatic_5p", mode: model.ModeLunatic, players: 5, wantJudge: 0, wantBossMin: 1, wantJikiMin: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEngine()
			g := startGame(t, e, 4242, tt.players, model.Ruleset{Mode: tt.mode, Abilities: tt.mode != model.ModeBasic})

			if got := len(g.JudgeCards); got != tt.wantJudge {
				t.Errorf("judge cards = %d, want %d", got, tt.wantJudge)
			}
			counts := campCountsOf(g)
			if counts[model.CampBoss] < tt.wantBossMin {
				t.Errorf("boss count = %d, want >= %d (%v)", counts[model.CampBoss], tt.wantBossMin, rolesOf(g))
			}
			if counts[model.CampJiki] < tt.wantJikiMin {
				t.Errorf("jiki count = %d, want >= %d (%v)", counts[model.CampJiki], tt.wantJikiMin, rolesOf(g))
			}
			if dup := duplicateRole(g); dup != "" {
				t.Errorf("role %q was dealt twice", dup)
			}
			if g.Phase != model.PhaseRunning {
				t.Errorf("phase = %q, want running", g.Phase)
			}
		})
	}
}

func TestSetup_SmallGamesExcludeKomachiAndEirin(t *testing.T) {
	for players := 3; players <= 4; players++ {
		for seed := int64(1); seed <= 20; seed++ {
			e := newEngine()
			g := startGame(t, e, seed, players, model.Ruleset{Mode: model.ModeNormal, Abilities: true})

			for _, p := range g.Players {
				if p.Role == model.RoleKomachi || p.Role == model.RoleEirin {
					t.Fatalf("%d players, seed %d: dealt excluded role %q", players, seed, p.Role)
				}
			}
		}
	}
}

func TestSetup_ShortTimeRound(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 777, 6, model.Ruleset{Mode: model.ModeNormal, Abilities: true, ShortTime: true})

	pending := g.Pending
	if pending == nil {
		t.Fatal("short time round must start with a klein_resolve prompt")
	}
	if pending.Kind != model.PromptKleinResolve {
		t.Fatalf("pending kind = %q, want %q", pending.Kind, model.PromptKleinResolve)
	}

	first := g.Turn.Player
	left := leftNeighborOf(g, first)
	if pending.Player != left {
		t.Errorf("prompt player = %q, want the left neighbor %q of the first player %q", pending.Player, left, first)
	}
	if g.Stack[len(g.Stack)-1].Kind != model.FrameShortTime {
		t.Errorf("top frame = %+v, want a short time frame", g.Stack[len(g.Stack)-1])
	}
	// 命莲寺卡组共 20 张（kleinji_a1/a2/a3 各 2 张，其余 14 种各 1 张），短时间回合先抽走 1 张。
	if got := g.Decks[model.DeckKleinji].Remaining(); got != 19 {
		t.Errorf("kleinji deck remaining = %d, want 19", got)
	}

	// 全部 6 人各用一次之后才进入正式回合。
	for i := 0; i < 6; i++ {
		if g.Pending == nil {
			t.Fatalf("round %d: expected a klein prompt", i)
		}
		doOK(t, e, g, engine.Action{
			Type:     engine.ActionRespond,
			From:     g.Pending.Player,
			PromptID: g.Pending.ID,
			Value:    model.OptionValue{Str: "nothing"},
		})
	}

	if g.Pending != nil {
		t.Fatalf("short time round left a pending: %+v", g.Pending)
	}
	if g.Turn.Player != first {
		t.Errorf("turn player = %q, want the first player %q", g.Turn.Player, first)
	}
	if g.Turn.Step != model.StepMove {
		t.Errorf("step = %q, want move", g.Turn.Step)
	}
}

// rolesOf 返回按座位顺序的角色 id。
func rolesOf(g *model.Game) []string {
	ids := make([]string, 0, len(g.Players))
	for _, p := range g.Players {
		ids = append(ids, p.Role)
	}
	return ids
}

// deckCards 返回三副卡组的剩余牌序快照。
func deckCards(g *model.Game) map[model.DeckID][]string {
	snapshot := make(map[model.DeckID][]string, len(g.Decks))
	for id, deck := range g.Decks {
		if deck == nil {
			continue
		}
		snapshot[id] = append([]string(nil), deck.Cards...)
	}
	return snapshot
}

// campCountsOf 统计手牌（已发出的角色卡）各阵营数量。
func campCountsOf(g *model.Game) map[model.Camp]int {
	roles := content.Roles()
	counts := map[model.Camp]int{}
	for _, p := range g.Players {
		counts[roles[p.Role].Camp]++
	}
	return counts
}

// duplicateRole 返回被重复发出的角色 id；没有重复时返回空串。
func duplicateRole(g *model.Game) string {
	seen := map[string]bool{}
	for _, p := range g.Players {
		if seen[p.Role] {
			return p.Role
		}
		seen[p.Role] = true
	}
	return ""
}

// leftNeighborOf 返回按座位顺序排在某玩家之后的存活玩家 id（左侧邻座）。
func leftNeighborOf(g *model.Game, id string) string {
	index := 0
	for i, p := range g.Players {
		if p.ID == id {
			index = i
		}
	}
	for step := 1; step <= len(g.Players); step++ {
		p := g.Players[(index+step)%len(g.Players)]
		if p.Alive && p.ID != id {
			return p.ID
		}
	}
	return ""
}
