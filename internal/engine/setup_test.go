package engine_test

import (
	"reflect"
	"slices"
	"strconv"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
)

// startGame 建立并开始一局 n 人（给定规则）的对局。
func startGame(t *testing.T, e *engine.Engine, seed int64, players int, rs model.Ruleset) *model.Game {
	t.Helper()
	return startWithPlayers(t, e, rng.New(seed).State(), testPlayers(players), rs)
}

func startWithPlayers(t *testing.T, e *engine.Engine, state rng.State, players []engine.PlayerSpec, rs model.Ruleset) *model.Game {
	t.Helper()
	g, err := e.Create(engine.CreateSpec{
		GameID:  "g-1",
		Players: players,
		Ruleset: rs,
		RNG:     state,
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
				if !slices.Equal(rolesOf(first), rolesOf(again)) || !slices.Equal(first.JudgeCards, again.JudgeCards) {
					t.Fatalf("第 %d 次重复的角色分配不同：%v vs %v", attempt+1, rolesOf(first), rolesOf(again))
				}
				if !reflect.DeepEqual(first.Board, again.Board) {
					t.Fatalf("第 %d 次重复的棋盘不同", attempt+1)
				}
				if !reflect.DeepEqual(first.Decks, again.Decks) {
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
	e := newEngine()
	for _, mode := range []model.Mode{model.ModeBasic, model.ModeNormal, model.ModeHard, model.ModeLunatic} {
		for players := 3; players <= 8; players++ {
			t.Run(string(mode)+"/"+strconv.Itoa(players), func(t *testing.T) {
				checkSetupDeals(t, e, mode, players)
			})
		}
	}
}

func checkSetupDeals(t *testing.T, e *engine.Engine, mode model.Mode, players int) {
	t.Helper()
	roles := e.Content().Roles
	excluded := map[string]bool{}
	if mode == model.ModeLunatic {
		if players == 3 {
			excluded[model.RoleKomachi] = true
		}
	} else if players <= 4 {
		excluded[model.RoleKomachi] = true
		excluded[model.RoleEirin] = true
	}
	boss, jiki, yajiuma, _ := content.DealCounts(players)
	wantJudge := 0
	if mode == model.ModeHard {
		wantJudge = 1
		yajiuma++
	}

	dealt := map[string]bool{}
	first := map[string]bool{}
	judgeCamps := map[model.Camp]bool{}
	rs := model.Ruleset{Mode: mode, Abilities: mode != model.ModeBasic}
	for seed := int64(0); seed < 128; seed++ {
		g := startGame(t, e, seed, players, rs)
		if g.Phase != model.PhaseRunning || len(g.Players) != players || len(g.JudgeCards) != wantJudge {
			t.Fatalf("seed %d: phase=%s, players=%d, judge cards=%v", seed, g.Phase, len(g.Players), g.JudgeCards)
		}
		if playerByID(g, g.Turn.Player) == nil {
			t.Fatalf("seed %d: unknown first player %q", seed, g.Turn.Player)
		}
		first[g.Turn.Player] = true

		counts := map[model.Camp]int{}
		seen := map[string]bool{}
		add := func(id string) {
			role, ok := roles[id]
			if !ok || excluded[id] || seen[id] {
				t.Fatalf("seed %d: invalid or repeated role %q (players=%v, judge=%v)", seed, id, rolesOf(g), g.JudgeCards)
			}
			seen[id] = true
			counts[role.Camp]++
		}
		for _, p := range g.Players {
			add(p.Role)
			dealt[p.Role] = true
		}
		for _, id := range g.JudgeCards {
			add(id)
			judgeCamps[roles[id].Camp] = true
		}
		if mode == model.ModeLunatic {
			if counts[model.CampBoss] == 0 || counts[model.CampJiki] == 0 {
				t.Fatalf("seed %d: missing guaranteed camp: %v", seed, counts)
			}
		} else if counts[model.CampBoss] != boss || counts[model.CampJiki] != jiki || counts[model.CampYajiuma] != yajiuma {
			t.Fatalf("seed %d: total camp counts = %v, want %d/%d/%d", seed, counts, boss, jiki, yajiuma)
		}
	}

	// 只算实际发给玩家的角色；留给审判员的卡不能代替发牌覆盖。
	for id := range roles {
		if !excluded[id] && !dealt[id] {
			t.Errorf("eligible role %q was never dealt", id)
		}
	}
	if len(first) != players {
		t.Errorf("not all seats can act first: %v", first)
	}
	if mode == model.ModeHard && len(judgeCamps) != 3 {
		t.Errorf("judge card did not cover all camps: %v", judgeCamps)
	}
}

func TestSetup_SeatOrder(t *testing.T) {
	players := testPlayers(6)
	// 让 id 的字典序、请求顺序与座次都不同。
	players[0].ID, players[2].ID = players[2].ID, players[0].ID
	rs := model.Ruleset{Mode: model.ModeHard, ShortTime: true}
	state := rng.New(-7).State()
	want := startWithPlayers(t, newEngine(), state, players, rs)
	slices.Reverse(players)
	got := startWithPlayers(t, newEngine(), state, players, rs)
	for seat, p := range got.Players {
		if p.Seat != seat || p.ID != players[len(players)-1-seat].ID {
			t.Fatalf("seat %d: got player %s at seat %d", seat, p.ID, p.Seat)
		}
	}
	if !reflect.DeepEqual(got.Players, want.Players) || !slices.Equal(got.JudgeCards, want.JudgeCards) ||
		!reflect.DeepEqual(got.Events, want.Events) || got.RNG != want.RNG {
		t.Fatal("input order changed role assignment, placement or short-time card draw")
	}
	if got.Turn.Player != want.Turn.Player || got.Pending == nil || got.Pending.Player != leftNeighborOf(want, want.Turn.Player) {
		t.Fatalf("first player = %q, pending = %+v; want %q followed by its left neighbor", got.Turn.Player, got.Pending, want.Turn.Player)
	}
}

func TestSetup_SeededPoolDoesNotShiftPlay(t *testing.T) {
	full, minimal := newEngine(), newEngine()
	// 对照组每次只剩一个候选，选池不耗随机数；两组最终都洗三张牌。
	roles := minimal.Content().Roles
	minimal.Content().Roles = map[string]model.Role{
		model.RoleRemilia: roles[model.RoleRemilia],
		model.RoleReimu:   roles[model.RoleReimu],
		model.RoleCirno:   roles[model.RoleCirno],
	}
	for _, mode := range []model.Mode{model.ModeNormal, model.ModeLunatic} {
		for _, seed := range []int64{0, -7, 98765} {
			rs := model.Ruleset{Mode: mode}
			want := startGame(t, minimal, seed, 3, rs)
			got := startGame(t, full, seed, 3, rs)
			if got.Turn.Player != want.Turn.Player || !reflect.DeepEqual(got.Events, want.Events) || got.RNG != want.RNG {
				t.Fatalf("%s seed %d: pool selection shifted first player, placement or subsequent draws", mode, seed)
			}
		}
	}
}

func TestSetup_PrivateShuffleAndDeal(t *testing.T) {
	e := newEngine()
	source := rng.NewChaCha8([32]byte{1, 2, 3})
	g := startWithPlayers(t, e, source.State(), testPlayers(5), model.Ruleset{Mode: model.ModeHard})
	places := content.Places()
	source.Shuffle(len(places), func(i, j int) { places[i], places[j] = places[j], places[i] })
	if !reflect.DeepEqual(g.Board.Places[:], places) {
		t.Fatal("board does not match the private stream")
	}
	for _, id := range []model.DeckID{model.DeckHakurei, model.DeckMoriya, model.DeckKleinji} {
		want := e.Content().DeckCards(id)
		source.Shuffle(len(want), func(i, j int) { want[i], want[j] = want[j], want[i] })
		if deck := g.Decks[id]; deck == nil || !slices.Equal(deck.Cards, want) {
			t.Fatalf("deck %s: got %+v, want all shuffled copies %v", id, deck, want)
		}
	}

	// 私密局的选池和最终洗座共用主流，最后一张才留给审判员。
	pool, err := content.DealPool(e.Content().Roles, 5, true, source)
	if err != nil {
		t.Fatal(err)
	}
	source.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if !slices.Equal(rolesOf(g), pool[:5]) || !slices.Equal(g.JudgeCards, pool[5:]) {
		t.Fatalf("dealt %v, judge %v; want shuffled pool %v", rolesOf(g), g.JudgeCards, pool)
	}
	if want := g.Players[source.Intn(5)].ID; g.Turn.Player != want {
		t.Errorf("first player = %q, want %q", g.Turn.Player, want)
	}
}

func TestSetup_DeckRefillCopies(t *testing.T) {
	for _, noRefill := range []bool{false, true} {
		t.Run("no_refill="+strconv.FormatBool(noRefill), func(t *testing.T) {
			e := newEngine()
			g := prepareTurn(t, e, 5, 3, model.PlaceKleinji, model.Ruleset{Mode: model.ModeBasic, NoDeckRefill: noRefill})
			p := playerByID(g, g.Turn.Player)
			deck := g.Decks[model.DeckKleinji]
			deck.Cards = nil
			deck.Discard = []string{"kleinji_a1", "kleinji_a2", "kleinji_a1", "kleinji_a3"}
			want := slices.Clone(deck.Discard)
			source, err := rng.FromState(g.RNG)
			if err != nil {
				t.Fatal(err)
			}
			doOK(t, e, g, engine.Action{Type: engine.ActionArea, From: p.ID, Place: model.PlaceKleinji})
			if noRefill {
				if len(p.Hand) != 0 || len(deck.Cards) != 0 || !slices.Equal(deck.Discard, want) || g.Turn.Step != model.StepAttack {
					t.Fatalf("forbidden refill: hand=%v, deck=%+v, step=%s", p.Hand, deck, g.Turn.Step)
				}
			} else {
				source.Shuffle(len(want), func(i, j int) { want[i], want[j] = want[j], want[i] })
				if !slices.Equal(p.Hand, want[:1]) || !slices.Equal(deck.Cards, want[1:]) || len(deck.Discard) != 0 {
					t.Fatalf("hand=%v, deck=%+v, want one draw from %v", p.Hand, deck, want)
				}
			}
			if g.RNG != source.State() {
				t.Error("refill consumed the wrong number of random draws")
			}
		})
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
