package engine_test

import (
	"errors"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// prepareAttack 建立一局并推进到回合玩家的攻击步骤；回合玩家被放到场所格 slot，
// 目标玩家需要自行 setSlot 到射程内的场所格（同格或射程配对）。
func prepareAttack(t *testing.T, e *engine.Engine, seed int64, players int, slot int, rs model.Ruleset) *model.Game {
	t.Helper()
	g := startGame(t, e, seed, players, rs)
	clearPending(t, e, g)
	playMove(t, e, g)
	setSlot(t, g, g.Turn.Player, slot)
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
	if g.Turn.Step != model.StepAttack {
		t.Fatalf("step = %q, want attack", g.Turn.Step)
	}

	// 第一轮不能攻击（rules.AttacksAllowed）→ 先走完放置回合，再从第二轮开打。
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
	runTruceRound(t, e, g)
	playMove(t, e, g)
	setSlot(t, g, g.Turn.Player, slot)
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
	if g.Turn.Step != model.StepAttack {
		t.Fatalf("step = %q, want attack（第二轮）", g.Turn.Step)
	}
	return g
}

// areaPartner 返回与 slot 同区域（互为射程内）的另一个槽位；夹具不要写死槽位号。
func areaPartner(t *testing.T, slot int) int {
	t.Helper()
	for _, pair := range content.Ranges() {
		if pair[0] == slot {
			return pair[1]
		}
		if pair[1] == slot {
			return pair[0]
		}
	}
	t.Fatalf("槽位 %d 不在任何区域里（ranges=%v）", slot, content.Ranges())
	return -1
}

// outsideArea 返回一个与 slot 不同区域的槽位（用于「射程内没有其他玩家」的夹具）。
func outsideArea(t *testing.T, slot int) int {
	t.Helper()
	partner := areaPartner(t, slot)
	for candidate := range len(content.Places()) {
		if candidate != slot && candidate != partner {
			return candidate
		}
	}
	t.Fatalf("找不到与槽位 %d 不同区域的槽位", slot)
	return -1
}

// runTruceRound 走完第一轮（放置回合：不能攻击），让对局进入第二轮并停在先手的移动步骤。
//
// 用途：攻击类剧本都要从第二轮开始 —— 第一轮按规则不允许攻击（rules.AttacksAllowed）。
// 位置由调用方随后用 setSlot 指定，因此沿途的移动结果无关紧要。
func runTruceRound(t *testing.T, e *engine.Engine, g *model.Game) {
	t.Helper()
	first := g.Turn.Player
	for guard := 0; g.Round < 2 || g.Turn.Player != first; guard++ {
		if guard > 40 {
			t.Fatalf("无法把回合推进到第二轮（round=%d turn=%q）", g.Round, g.Turn.Player)
		}
		clearPending(t, e, g)
		if g.Round >= 2 && g.Turn.Player == first {
			break
		}
		if g.Turn.Step == model.StepMove {
			playMove(t, e, g)
		}
		doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
		doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
	}
	clearPending(t, e, g)
	if g.Turn.Step != model.StepMove {
		t.Fatalf("step = %q, want move（第二轮先手的放置步骤）", g.Turn.Step)
	}
}

func TestAttack_DamageOrFailure(t *testing.T) {
	sawDamage, sawFailure := false, false

	for seed := int64(1); seed <= 30 && !(sawDamage && sawFailure); seed++ {
		e := newEngine()
		g := prepareAttack(t, e, seed, 3, 0, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
		turn := g.Turn.Player
		target := otherPlayer(g)
		forceRole(g, turn, model.RoleReimu)
		forceRole(g, target, model.RoleRemilia)
		setSlot(t, g, target, 0)
		before := 0

		events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{target}})
		damage, ok := findEvent(events, model.EventDamage)
		if !ok {
			t.Fatalf("seed %d: no damage event in %v", seed, eventTypes(events))
		}
		amount := 0
		if damage.Data.Amount != nil {
			amount = *damage.Data.Amount
		}
		got := playerByID(g, target).Damage
		if got != before+amount {
			t.Errorf("seed %d: target damage = %d, want %d", seed, got, before+amount)
		}

		if damage.Data.D4 == damage.Data.D6 {
			if amount != 0 {
				t.Errorf("seed %d: equal dice must deal 0 damage, got %d", seed, amount)
			}
			sawFailure = true
			continue
		}
		want := damage.Data.D4 - damage.Data.D6
		if want < 0 {
			want = -want
		}
		if amount != want {
			t.Errorf("seed %d: damage = %d, want |%d-%d| = %d", seed, amount, damage.Data.D4, damage.Data.D6, want)
		}
		if damage.Data.Sum != damage.Data.D4+damage.Data.D6 {
			t.Errorf("seed %d: sum = %d, want %d", seed, damage.Data.Sum, damage.Data.D4+damage.Data.D6)
		}
		sawDamage = true
	}

	if !sawDamage || !sawFailure {
		t.Errorf("expected both a successful attack and a failed attack (damage=%v failure=%v)", sawDamage, sawFailure)
	}
}

func TestAttack_OutOfRangeIsRejected(t *testing.T) {
	e := newEngine()
	g := prepareAttack(t, e, 11, 3, 0, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	turn := g.Turn.Player
	target := otherPlayer(g)
	setSlot(t, g, target, 4) // 固定棋盘射程为 {0,1} {2,3} {4,5}

	seq := g.Seq
	if _, err := e.Do(g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{target}}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Fatalf("error = %v, want ErrIllegalAction", err)
	}
	if g.Seq != seq {
		t.Errorf("失败请求改变了版本号: %d → %d", seq, g.Seq)
	}
	if g.Turn.Step != model.StepAttack {
		t.Errorf("step = %q, want attack (失败后仍停留在攻击步骤)", g.Turn.Step)
	}
}

func TestAttack_MultiTargetWithEquipment(t *testing.T) {
	e := newEngine()
	g := prepareAttack(t, e, 13, 4, 0, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	turn := g.Turn.Player
	others := otherPlayers(g, turn)

	// 歌仙与动物：必须攻击射程内全体；火鸟 + 死神之镰：伤害 = d4 + 1（Q1）。
	playerByID(g, turn).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe", "moriya_poet_and_animal"}
	setSlot(t, g, others[0], areaPartner(t, 0)) // 同区域
	setSlot(t, g, others[1], 0)                 // 同场所
	setSlot(t, g, others[2], outsideArea(t, 0)) // 不同区域

	// 只指定部分目标时被拒。
	if _, err := e.Do(g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{others[0]}}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Fatalf("partial targets error = %v, want ErrIllegalAction", err)
	}

	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionAttack, From: turn,
		Targets: []string{others[0], others[1]},
	})

	damages := damageAmounts(events)
	if len(damages) != 2 {
		t.Fatalf("damage events = %v, want 2", eventTypes(events))
	}
	if damages[0] != damages[1] {
		t.Errorf("multi-target damage = %v, want the same dice result for all targets", damages)
	}
	d4 := diceOf(events)
	if damages[0] != d4+1 {
		t.Errorf("damage = %d, want d4+1 = %d (+死神之镰, Q1)", damages[0], d4+1)
	}
	if got := playerByID(g, others[2]).Damage; got != 0 {
		t.Errorf("out-of-range player damage = %d, want 0", got)
	}
}

func TestDeath_LootAndJudge(t *testing.T) {
	t.Run("killer_picks_one", func(t *testing.T) {
		e := newEngine()
		g := prepareAttack(t, e, 17, 3, 0, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
		turn := g.Turn.Player
		victim := otherPlayer(g)

		forceRole(g, turn, model.RoleReimu)
		forceRole(g, victim, model.RoleParsee)
		playerByID(g, turn).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}
		setDamage(t, g, victim, 10) // HP 11：任意伤害致死（帕露希没有濒死归零能力）
		playerByID(g, victim).Equipment = []string{"moriya_pocket_watch", model.CardExpandedOnbashira}
		setSlot(t, g, victim, 0)

		events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{victim}})
		if _, ok := findEvent(events, model.EventDied); !ok {
			t.Fatalf("missing died in %v", eventTypes(events))
		}
		if playerByID(g, victim).Alive {
			t.Error("victim is still alive")
		}
		if !playerByID(g, victim).Revealed {
			t.Error("dead player must reveal their role")
		}

		pending := g.Pending
		if pending == nil || pending.Kind != model.PromptChooseEquipment {
			t.Fatalf("pending = %+v, want choose_equipment for the killer", pending)
		}
		if pending.Player != turn {
			t.Errorf("pending player = %q, want the killer %q", pending.Player, turn)
		}
		if len(pending.Options) != 2 {
			t.Fatalf("loot options = %v, want the victim's 2 equipment", pending.Options)
		}

		chosen := pending.Options[0].Value.Str
		doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: turn,
			PromptID: pending.ID, Value: pending.Options[0].Value,
		})

		if !playerByID(g, turn).HasEquipment(chosen) {
			t.Errorf("killer did not gain %q", chosen)
		}
		if got := len(playerByID(g, victim).Equipment); got != 0 {
			t.Errorf("victim still holds %d equipment", got)
		}
		if got := len(g.Decks[model.DeckMoriya].Discard); got != 1 {
			t.Errorf("moriya discard = %d, want 1 (剩余的装备进弃牌堆)", got)
		}
	})

	t.Run("kaguya_takes_all", func(t *testing.T) {
		e := newEngine()
		g := prepareAttack(t, e, 19, 3, 0, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
		turn := g.Turn.Player
		victim := otherPlayer(g)

		forceRole(g, turn, model.RoleKaguya)
		forceRole(g, victim, model.RoleParsee)
		playerByID(g, turn).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}
		setDamage(t, g, victim, 10)
		playerByID(g, victim).Equipment = []string{"moriya_pocket_watch", model.CardExpandedOnbashira}
		setSlot(t, g, victim, 0)

		doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{victim}})

		if g.Pending != nil {
			t.Fatalf("pending = %+v, want nil (辉夜全拿，无需选择)", g.Pending)
		}
		for _, cardID := range []string{"moriya_pocket_watch", model.CardExpandedOnbashira} {
			if !playerByID(g, turn).HasEquipment(cardID) {
				t.Errorf("kaguya did not take %q", cardID)
			}
		}
		if got := len(playerByID(g, victim).Equipment); got != 0 {
			t.Errorf("victim still holds %d equipment", got)
		}
	})

	t.Run("hard_mode_judge", func(t *testing.T) {
		e := newEngine()
		g := prepareAttack(t, e, 23, 4, 0, model.Ruleset{Mode: model.ModeHard, Abilities: true})
		turn := g.Turn.Player
		victim := otherPlayer(g)

		forceRole(g, victim, model.RoleParsee)
		playerByID(g, turn).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}
		setDamage(t, g, victim, 10)
		setSlot(t, g, victim, 0)

		events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{victim}})

		if !playerByID(g, victim).IsJudge {
			t.Error("dead player in hard mode must become a judge")
		}
		if _, ok := findEvent(events, model.EventJudgeCheck); !ok {
			t.Errorf("missing judge_check in %v", eventTypes(events))
		}
	})
}

func TestGameOver_BossWinsAllJikiDead(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 31, 3, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	runTruceRound(t, e, g) // 第一轮不能攻击：先走完放置回合

	boss := g.Turn.Player
	jiki := otherPlayers(g, boss)
	forceRole(g, boss, model.RoleRemilia)
	forceRole(g, jiki[0], model.RoleReimu)
	forceRole(g, jiki[1], model.RoleMarisa)
	playerByID(g, boss).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}

	slot := slotOfPlace(g, model.PlaceKleinji)
	for _, p := range g.Players {
		setSlot(t, g, p.ID, slot)
	}
	setDamage(t, g, jiki[0], 10) // HP 11
	setDamage(t, g, jiki[1], 11) // HP 12

	// 第二轮：BOSS 击杀第一名自机（尚未全灭）。
	playMove(t, e, g)
	setSlot(t, g, boss, slot)
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: boss})
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: boss, Targets: []string{jiki[0]}})
	if g.Phase != model.PhaseRunning {
		t.Fatalf("phase = %q, want running (还有一名自机存活)", g.Phase)
	}

	// 接下来：存活的自机走完自己的回合。
	if g.Turn.Player != jiki[1] {
		t.Fatalf("turn player = %q, want %q", g.Turn.Player, jiki[1])
	}
	playMove(t, e, g)
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})

	// 第 3 回合：BOSS 击杀最后一名自机 → 自机全灭，BOSS 阵营获胜。
	if g.Turn.Player != boss {
		t.Fatalf("turn player = %q, want %q", g.Turn.Player, boss)
	}
	playMove(t, e, g)
	setSlot(t, g, boss, playerByID(g, jiki[1]).Slot)
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: boss})
	events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: boss, Targets: []string{jiki[1]}})

	if _, ok := findEvent(events, model.EventGameOver); !ok {
		t.Fatalf("missing game_over in %v", eventTypes(events))
	}
	if g.Phase != model.PhaseFinished {
		t.Fatalf("phase = %q, want finished", g.Phase)
	}
	if g.Result == nil {
		t.Fatal("result is nil")
	}
	if g.Result.Reason != model.ReasonBossAllDead {
		t.Errorf("reason = %q, want %q", g.Result.Reason, model.ReasonBossAllDead)
	}
	if len(g.Result.Winners) != 1 || g.Result.Winners[0].Player != boss {
		t.Errorf("winners = %+v, want only the boss %q", g.Result.Winners, boss)
	}
	if len(g.Stack) != 0 || g.Pending != nil {
		t.Errorf("stack/pending not cleared after the game ended: %+v / %+v", g.Stack, g.Pending)
	}
	if _, err := e.Do(g, engine.Action{Type: engine.ActionMove, From: boss, MoveMode: engine.MoveDice}); !errors.Is(err, engine.ErrGameFinished) {
		t.Errorf("action after finish error = %v, want ErrGameFinished", err)
	}
}

func TestGameOver_CirnoSurvivesAsCoWinner(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 41, 4, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	runTruceRound(t, e, g) // 第一轮不能攻击：先走完放置回合

	boss := g.Turn.Player
	rest := otherPlayers(g, boss)
	forceRole(g, boss, model.RoleRemilia)
	forceRole(g, rest[0], model.RoleReimu)
	forceRole(g, rest[1], model.RoleMarisa)
	forceRole(g, rest[2], model.RoleCirno)
	playerByID(g, boss).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}

	setDamage(t, g, rest[0], 10) // HP 11 → 任意伤害致死
	setDamage(t, g, rest[1], 11) // HP 12 → 任意伤害致死

	// 逐个击杀两名自机（每次击杀后把回合走完，直到又轮到 BOSS）。
	for i := 0; i < 2; i++ {
		killTurnViaAttack(t, e, g, boss, rest[i])
		for g.Phase == model.PhaseRunning && g.Turn.Player != boss {
			playMove(t, e, g)
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
			doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: g.Turn.Player})
		}
	}

	if g.Phase != model.PhaseFinished {
		t.Fatalf("phase = %q, want finished", g.Phase)
	}
	if g.Result.Reason != model.ReasonBossAllDead {
		t.Errorf("reason = %q, want %q", g.Result.Reason, model.ReasonBossAllDead)
	}

	// 终局检查点同时计入「活到游戏结束」的条件（琪露诺存活，歧义 8）。
	winners := map[string]bool{}
	for _, w := range g.Result.Winners {
		winners[w.Player] = true
	}
	if !winners[boss] {
		t.Errorf("winners = %+v, want the boss %q", g.Result.Winners, boss)
	}
	if !winners[rest[2]] {
		t.Errorf("winners = %+v, want the surviving cirno %q", g.Result.Winners, rest[2])
	}
}

// killTurnViaAttack 在 attacker 的回合里用一次必定成功的攻击击杀 target。
//
// 前置：attacker 持有火鸟与死神之镰（伤害 = d4 + 1，恒大于 0），target 的伤害已设为 HP-1。
func killTurnViaAttack(t *testing.T, e *engine.Engine, g *model.Game, attacker, target string) {
	t.Helper()
	if g.Turn.Player != attacker {
		t.Fatalf("turn player = %q, want the attacker %q", g.Turn.Player, attacker)
	}
	playMove(t, e, g)
	setSlot(t, g, attacker, 0)
	setSlot(t, g, target, 0)
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: attacker})
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: attacker, Targets: []string{target}})

	for g.Pending != nil {
		doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: g.Pending.Player,
			PromptID: g.Pending.ID, Value: g.Pending.Options[0].Value,
		})
	}
}

// forceRole 直接改写玩家角色（测试专用：构造确定性剧本）。
func forceRole(g *model.Game, id, roleID string) {
	playerByID(g, id).Role = roleID
}

// otherPlayers 返回除 id 之外的玩家 id，按座位顺序。
func otherPlayers(g *model.Game, id string) []string {
	ids := make([]string, 0, len(g.Players))
	for _, p := range g.Players {
		if p.ID != id {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// damageAmounts 返回事件列表中所有伤害事件的数值。
func damageAmounts(events []model.Event) []int {
	amounts := make([]int, 0, len(events))
	for _, event := range events {
		if event.Type == model.EventDamage && event.Data.Amount != nil {
			amounts = append(amounts, *event.Data.Amount)
		}
	}
	return amounts
}

// diceOf 返回事件列表中第一条伤害事件的四面骰骰目。
func diceOf(events []model.Event) int {
	for _, event := range events {
		if event.Type == model.EventDamage {
			return event.Data.D4
		}
	}
	return 0
}

// TestAttack_FirstRoundRejected 验收「第一轮不能攻击」：这一轮是放置与相认的回合。
func TestAttack_FirstRoundRejected(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 7, 3, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	clearPending(t, e, g)
	playMove(t, e, g)
	turn := g.Turn.Player
	target := otherPlayer(g)
	setSlot(t, g, turn, 0)
	setSlot(t, g, target, areaPartner(t, 0)) // 同一区域（否则「射程内没人」也会拒绝）
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: turn})
	if g.Turn.Step != model.StepAttack || g.Round != 1 {
		t.Fatalf("round=%d step=%q, want round 1 / attack", g.Round, g.Turn.Step)
	}

	seq := g.Seq
	if _, err := e.Do(g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{target}}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Fatalf("第一轮攻击 error = %v, want ErrIllegalAction", err)
	}
	if g.Seq != seq || playerByID(g, target).Damage != 0 {
		t.Errorf("被拒的第一轮攻击改变了状态：seq %d→%d, damage=%d", seq, g.Seq, playerByID(g, target).Damage)
	}
	// 射程内确实有人，所以这条拒绝只可能来自「第一轮不能攻击」。
	if targets := rules.LegalAttackTargets(g, turn); len(targets) == 0 {
		t.Fatal("测试前提不成立：射程内没有目标")
	}
	if rules.AttacksAllowed(g) {
		t.Error("AttacksAllowed 在第一轮应为 false")
	}
}

// TestAttack_ForcedAttackCanPassInFirstRound 验收「必须攻击」在第一轮不会变成死角。
//
// 持有「火の鳥」的玩家只要有可能就必须攻击，但第一轮不允许攻击 —— 如果 pass 判定不看这一点，
// 这位玩家在第一轮就无法通过任何动作结束回合（也不会被超时代打救出来）。
func TestAttack_ForcedAttackCanPassInFirstRound(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 8, 3, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	clearPending(t, e, g)
	playMove(t, e, g)
	turn := g.Turn.Player
	target := otherPlayer(g)
	playerByID(g, turn).Equipment = []string{"moriya_phoenix"} // 火の鳥：强制攻击
	setSlot(t, g, turn, 0)
	setSlot(t, g, target, areaPartner(t, 0)) // 同区域有人，因此「必须攻击」的条件本身成立
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: turn})
	if g.Turn.Step != model.StepAttack {
		t.Fatalf("step = %q, want attack", g.Turn.Step)
	}

	if _, err := e.Do(g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{target}}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Fatalf("第一轮攻击 error = %v, want ErrIllegalAction", err)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: turn})
	if g.Turn.Player == turn {
		t.Error("pass 之后回合没有结束（强制攻击 + 第一轮不能攻击 时也不能卡住）")
	}
}
