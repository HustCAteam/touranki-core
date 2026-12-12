package engine_test

import (
	"errors"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/engine"
	"touranki-core/internal/model"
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

func TestAttack_RemiliaVampireFantasyHealsTwoDamage(t *testing.T) {
	e := newEngine()
	g := prepareAttack(t, e, 7, 3, 0, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	attacker := g.Turn.Player
	target := otherPlayer(g)
	forceRole(g, attacker, model.RoleRemilia)
	forceRole(g, target, model.RoleReimu)
	playerByID(g, attacker).Revealed = true
	setSlot(t, g, target, 0)
	setDamage(t, g, attacker, 5)
	playerByID(g, attacker).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}

	events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: attacker, Targets: []string{target}})
	if got := playerByID(g, attacker).Damage; got != 3 {
		t.Fatalf("Remilia damage after Vampire Fantasy = %d, want 3 (heal 2 from 5)", got)
	}
	healed, ok := findEvent(events, model.EventHeal)
	if !ok {
		t.Fatalf("missing heal event in %v", eventTypes(events))
	}
	if healed.Data.Player != attacker || healed.Data.Amount == nil || *healed.Data.Amount != 2 ||
		healed.Data.After == nil || *healed.Data.After != 3 {
		t.Errorf("Vampire Fantasy heal event = %+v, want player=%s amount=2 after=3", healed.Data, attacker)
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

func TestAttack_MasterSparkAllTargetsAndSelf(t *testing.T) {
	e := newEngine()
	g := prepareAttack(t, e, 13, 4, 0, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	turn := g.Turn.Player
	others := otherPlayers(g, turn)

	playerByID(g, turn).Equipment = []string{model.CardMasterSpark, model.CardPhoenix, "moriya_reaper_scythe"}
	setSlot(t, g, others[0], areaPartner(t, 0))
	setSlot(t, g, others[1], 0)
	setSlot(t, g, others[2], outsideArea(t, 0))

	if _, err := e.Do(g, engine.Action{
		Type: engine.ActionAttack, From: turn, AttackAll: true, Targets: []string{others[0]},
	}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Fatalf("incomplete all-target attack error = %v, want ErrIllegalAction", err)
	}

	events := doOK(t, e, g, engine.Action{
		Type: engine.ActionAttack, From: turn, AttackAll: true,
		Targets: []string{others[0], others[1]},
	})

	damages := damageAmounts(events)
	if len(damages) != 3 {
		t.Fatalf("damage events = %v, want two targets plus attacker", eventTypes(events))
	}
	d4 := diceOf(events)
	for _, amount := range damages {
		if amount != d4+1 {
			t.Errorf("damage = %d, want d4+1 = %d", amount, d4+1)
		}
	}
	if got := playerByID(g, others[2]).Damage; got != 0 {
		t.Errorf("out-of-range player damage = %d, want 0", got)
	}
	if got := playerByID(g, turn).Damage; got != d4+1 {
		t.Errorf("attacker damage = %d, want %d", got, d4+1)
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
		setDamage(t, g, victim, 10) // HP 11：任意伤害致死（帕露西没有濒死归零能力）
		playerByID(g, victim).Equipment = []string{"moriya_pocket_watch", model.CardExpandedOnbashira}
		playerByID(g, victim).Hand = []string{"kleinji_a2"}
		playerByID(g, victim).KleinMemory = []model.KleinRecord{
			{Seq: g.Seq, Direction: model.KleinDirectionDrawn, CardID: "kleinji_a2", Held: true},
		}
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
		if len(playerByID(g, victim).Hand) != 0 || playerByID(g, victim).KleinMemory[0].Held {
			t.Error("dead player's discarded card is still marked held")
		}
		if got := g.Decks[model.DeckKleinji].Discard; len(got) != 1 || got[0] != "kleinji_a2" {
			t.Errorf("dead player's hand discard = %v", got)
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
		playerByID(g, turn).Revealed = true
		forceRole(g, victim, model.RoleParsee)
		playerByID(g, turn).Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}
		setDamage(t, g, victim, 10)
		playerByID(g, victim).Equipment = []string{"moriya_pocket_watch", model.CardExpandedOnbashira}
		setSlot(t, g, victim, 0)

		doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{victim}})

		if g.Pending == nil || g.Pending.Kind != model.PromptYesNo {
			t.Fatalf("pending = %+v, want Kaguya all-loot choice", g.Pending)
		}
		doOK(t, e, g, engine.Action{
			Type: engine.ActionRespond, From: turn,
			PromptID: g.Pending.ID, Value: g.Pending.Options[0].Value,
		})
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
	clearPending(t, e, g)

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

	// 第一轮：BOSS 击杀第一名自机（尚未全灭）。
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

	// 后续回合：BOSS 击杀最后一名自机 → 自机全灭，BOSS 阵营获胜。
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
	if g.Result.Reason != model.ReasonJikiAllDead {
		t.Errorf("reason = %q, want %q", g.Result.Reason, model.ReasonJikiAllDead)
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

func TestGameOver_EirinCannotFollowJikiWhenCirnoWins(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 41, 5, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	clearPending(t, e, g)
	attacker := playerByID(g, g.Turn.Player)
	seat := func(offset int) *model.Player { return g.Players[(attacker.Seat+offset)%len(g.Players)] }
	// 永琳的固定右邻是击倒最后一个 BOSS 的灵梦。
	attacker.Role, seat(1).Role, seat(2).Role = model.RoleReimu, model.RoleEirin, model.RoleCirno
	boss := seat(3)
	boss.Role, seat(4).Role = model.RoleRemilia, model.RoleMarisa
	attacker.Equipment = []string{"moriya_phoenix", "moriya_reaper_scythe"}
	setDamage(t, g, boss.ID, 12)
	killTurnViaAttack(t, e, g, attacker.ID, boss.ID)

	want := model.Winner{Player: seat(2).ID, Camp: model.CampYajiuma}
	if boss.Alive || g.Result == nil || g.Result.Reason != model.ReasonYajiumaWin ||
		len(g.Result.Winners) != 1 || g.Result.Winners[0] != want {
		t.Fatalf("only Cirno should win, not Eirin or Jiki: %+v", g.Result)
	}
	event, ok := findEvent(g.Events, model.EventGameOver)
	if !ok || event.Data.Reason != g.Result.Reason || len(event.Data.Winners) != 1 || event.Data.Winners[0] != want {
		t.Fatalf("game_over disagrees with settlement: %+v", event)
	}
}

func TestGameOver_SurvivingCirnoOverridesCamp(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 41, 4, model.Ruleset{Mode: model.ModeNormal, Abilities: true})
	clearPending(t, e, g)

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
	want := model.Winner{Player: rest[2], Camp: model.CampYajiuma}
	if g.Result.Reason != model.ReasonYajiumaWin || len(g.Result.Winners) != 1 || g.Result.Winners[0] != want {
		t.Fatalf("expected Cirno alone, got %+v", g.Result)
	}
	event, ok := findEvent(g.Events, model.EventGameOver)
	if !ok || event.Data.Reason != g.Result.Reason || len(event.Data.Winners) != 1 || event.Data.Winners[0] != want {
		t.Fatalf("game_over disagrees with settlement: %+v", event)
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

// TestAttack_FirstRoundAllowed 验收第一轮移动完成后即可攻击。
func TestAttack_FirstRoundAllowed(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 7, 3, model.Ruleset{Mode: model.ModeNormal})
	clearPending(t, e, g)
	playMove(t, e, g)
	turn := g.Turn.Player
	target := otherPlayer(g)
	setSlot(t, g, turn, 0)
	setSlot(t, g, target, areaPartner(t, 0))
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: turn})
	if g.Turn.Step != model.StepAttack || g.Round != 1 {
		t.Fatalf("round=%d step=%q, want round 1 / attack", g.Round, g.Turn.Step)
	}

	seq := g.Seq
	events := doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{target}})
	if g.Seq != seq+1 {
		t.Errorf("第一轮攻击 seq = %d, want %d", g.Seq, seq+1)
	}
	if _, ok := findEvent(events, model.EventDamage); !ok {
		t.Errorf("第一轮攻击没有伤害判定事件：%v", eventTypes(events))
	}
}

// TestAttack_ForcedAttackRejectsPassInFirstRound 验收第一轮同样执行强制攻击。
func TestAttack_ForcedAttackRejectsPassInFirstRound(t *testing.T) {
	e := newEngine()
	g := startGame(t, e, 8, 3, model.Ruleset{Mode: model.ModeNormal})
	clearPending(t, e, g)
	playMove(t, e, g)
	turn := g.Turn.Player
	target := otherPlayer(g)
	playerByID(g, turn).Equipment = []string{"moriya_phoenix"}
	setSlot(t, g, turn, 0)
	setSlot(t, g, target, areaPartner(t, 0))
	doOK(t, e, g, engine.Action{Type: engine.ActionPass, From: turn})

	if _, err := e.Do(g, engine.Action{Type: engine.ActionPass, From: turn}); !errors.Is(err, engine.ErrIllegalAction) {
		t.Fatalf("第一轮强制攻击时 pass error = %v, want ErrIllegalAction", err)
	}
	doOK(t, e, g, engine.Action{Type: engine.ActionAttack, From: turn, Targets: []string{target}})
}
