package engine

import (
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// shortTimeMinPlayers 是启用时间缩短规则所需的最少人数（规则 §三：6 人以上）。
const shortTimeMinPlayers = 6

// execStart 开始对局：洗 6 张场所卡、洗三副卡组、按分配表发角色卡、决定先手。
//
// 参数与返回值：无参数；角色池不足等问题返回包装了 ErrIllegalAction 的错误。
//
// 规则依据：规则 §二・游戏准备、§三・困难模式 / Lunatic / 时间缩短。
// 随机结果全部来自可注入的 rng（P-1），并随 Game.RNG 一起进入存档。
func (r *runner) execStart() error {
	r.game.Phase = model.PhaseRunning
	r.prepareBoard()
	r.prepareDecks()

	first, err := r.dealRoles()
	if err != nil {
		return err
	}

	r.emit(model.EventGameStarted, model.VisibilityPublic, nil, model.EventData{})
	r.engine.logger.Info("game started",
		zap.String("game_id", r.game.ID),
		zap.String("mode", string(r.game.Ruleset.Mode)),
		zap.String("first_player", first),
		zap.Int("players", len(r.game.Players)),
	)

	// 开局落位（规则：遊戲準備 (5)）：按座位顺序每人掷一次骰子，骰目合计对应的场所即起始位置；
	// 合计 7 的玩家自行选择。落位完成后再走时间缩短轮或正式回合。
	r.pushFrame(model.Frame{Kind: model.FramePlacement, Player: first})
	return nil
}

// beginTurns 在开局落位结束后开始正式回合（必要时先走时间缩短轮）。
func (r *runner) beginTurns(first string) error {
	if r.game.Ruleset.ShortTime && len(r.game.Players) >= shortTimeMinPlayers {
		// 开局命莲寺轮：回合状态先指向先手，正式回合从同一玩家开始（规则 §三・时间缩短）。
		r.game.Turn = model.TurnState{Player: first, Step: model.StepTurnStart}
		r.pushFrame(model.Frame{Kind: model.FrameShortTime, Player: first, Queue: r.shortTimeOrder(first)})
		return nil
	}
	r.startTurn(first)
	return nil
}

// stepPlacement 推进开局落位帧：队列里是尚未落位的玩家（按座位顺序）。
//
// 规则依据：每位玩家掷一次骰子（六面 + 四面），合计对应的场所就是起始位置；7 则任选。
func (r *runner) stepPlacement() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	if r.game.Pending != nil {
		return frameWaiting, nil
	}

	frame := r.game.Stack[idx]
	if frame.Stage != stageQueue && frame.Stage != stagePrompt {
		r.setStage(idx, stageQueue)
		r.setQueue(idx, r.aliveIDs())
		return frameBusy, nil
	}
	if len(frame.Queue) == 0 {
		r.popFrame()
		return frameBusy, r.beginTurns(frame.Player)
	}
	r.setQueue(idx, frame.Queue[1:])
	return r.placeStartingPlayer(idx, frame.Queue[0])
}

// placeStartingPlayer 让一名玩家落位：掷 d4 + d6，合计 7 时请他自行选择起始场所。
func (r *runner) placeStartingPlayer(idx int, playerID string) (frameStatus, error) {
	p := playerByID(r.game, playerID)
	if p == nil {
		return frameWaiting, fmt.Errorf("engine: placement: player %q: %w", playerID, ErrIllegalAction)
	}

	d4, d6 := r.RollDice()
	r.Emit(model.EventDiceRolled, model.EventData{
		Player: p.ID, Cause: model.CauseSetup, D4: d4, D6: d6, Sum: d4 + d6,
	})
	sum := d4 + d6
	if sum == freeChoiceSum {
		r.pushPrompt(model.PromptChoosePlace, p.ID, "开局落位：骰目合计为 7，请选择起始场所",
			r.placeOptions(-1), model.PromptContext{D4: d4, D6: d6})
		r.setStage(idx, stagePrompt)
		return frameBusy, nil
	}

	slot, ok := r.game.Board.DiceMap[sum]
	if !ok {
		return frameWaiting, fmt.Errorf("engine: placement: dice sum %d is not on the board: %w", sum, ErrIllegalAction)
	}
	r.applyMove(p, slot, d4, d6, "setup")
	return frameBusy, nil
}

// prepareBoard 洗 6 张场所卡并据此生成骰目分布（号码是唯一事实来源）。
func (r *runner) prepareBoard() {
	places := append([]model.Place(nil), r.engine.content.Places...)
	if len(places) == 0 {
		places = content.Places()
	}
	r.rng.Shuffle(len(places), func(i, j int) { places[i], places[j] = places[j], places[i] })

	board := model.Board{DiceMap: content.DiceMap(places), Ranges: r.engine.content.Ranges}
	if board.Ranges == ([3][2]int{}) {
		board.Ranges = content.Ranges()
	}
	for slot, place := range places {
		if slot >= len(board.Places) {
			break
		}
		board.Places[slot] = place
	}
	r.game.Board = board
}

// prepareDecks 洗三副卡组，并把结果写进对局。
func (r *runner) prepareDecks() {
	decks := make(map[model.DeckID]*model.Deck, 3)
	for _, id := range []model.DeckID{model.DeckHakurei, model.DeckMoriya, model.DeckKleinji} {
		cards := r.engine.content.DeckCards(id)
		r.rng.Shuffle(len(cards), func(i, j int) { cards[i], cards[j] = cards[j], cards[i] })
		decks[id] = &model.Deck{ID: id, Cards: cards}
	}
	r.game.Decks = decks
}

// dealRoles 发角色卡并返回先手玩家 id。
//
// 注意事项：困难 / Lunatic 模式下多出来的角色卡记入 Game.JudgeCards，只对审判员公开。
func (r *runner) dealRoles() (string, error) {
	roles := r.engine.content.Roles
	count := len(r.game.Players)

	pool, err := r.buildRolePool(roles, count)
	if err != nil {
		return "", fmt.Errorf("engine: start: build role pool: %w", err)
	}
	if len(pool) < count {
		return "", fmt.Errorf("engine: start: pool %d < players %d: %w", len(pool), count, ErrIllegalAction)
	}
	r.rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })

	if len(pool) > count {
		r.game.JudgeCards = append([]string(nil), pool[count:]...)
	}
	for i, p := range r.game.Players {
		p.Role = pool[i]
	}
	return r.pickFirstPlayer(), nil
}

// buildRolePool 组装角色池：普通 / 困难按分配表，Lunatic 按规则 §三・Lunatic。
func (r *runner) buildRolePool(roles map[string]model.Role, count int) ([]string, error) {
	if r.game.Ruleset.Mode != model.ModeLunatic {
		return content.DealPool(roles, count, r.game.Ruleset.Mode == model.ModeHard)
	}

	grouped := content.RolesByCamp(roles)
	// 注意事项（R-5）：必须按固定顺序洗牌 —— 直接 range map 会让随机流的消费顺序随
	// 迭代顺序变化，导致同一种子在不同进程里发出不同的角色（Lunatic 曾因此不确定）。
	for _, camp := range []model.Camp{model.CampBoss, model.CampJiki, model.CampYajiuma} {
		ids := grouped[camp]
		r.rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	}
	others := append([]string{}, grouped[model.CampBoss][1:]...)
	others = append(others, grouped[model.CampJiki][1:]...)
	others = append(others, grouped[model.CampYajiuma]...)
	return content.LunaticPool(grouped[model.CampBoss], grouped[model.CampJiki], others, count)
}

// pickFirstPlayer 随机决定先手（规则 §二・游戏准备：用适当的方法决定最初行动的玩家）。
func (r *runner) pickFirstPlayer() string {
	alive := r.aliveIDs()
	if len(alive) == 0 {
		return ""
	}
	return alive[r.rng.Intn(len(alive))]
}

// shortTimeOrder 返回时间缩短轮的用卡顺序：从先手开始按座位依次各用一次命莲寺卡。
func (r *runner) shortTimeOrder(first string) []string {
	players := r.game.Players
	order := make([]string, 0, len(players))
	start := indexOfPlayer(players, first)
	for step := 0; step < len(players); step++ {
		p := players[(start+step)%len(players)]
		if p != nil && p.Alive {
			order = append(order, p.ID)
		}
	}
	return order
}

// stepShortTime 处理时间缩短规则的开局轮。
//
// 队列里是尚未使用命莲寺卡的玩家；轮到的人抽一张交给左侧邻座，最后一位对最初行动者使用
// （规则 §三・时间缩短）。全部用完后开始正式的回合。
func (r *runner) stepShortTime() (frameStatus, error) {
	if r.game.Pending != nil {
		return frameWaiting, nil
	}
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]

	if len(frame.Queue) == 0 {
		r.popFrame()
		r.startTurn(frame.Player)
		return frameBusy, nil
	}

	giver := frame.Queue[0]
	r.setQueue(idx, frame.Queue[1:])
	target := r.leftNeighbor(giver)
	if target == "" {
		return frameWaiting, fmt.Errorf("engine: short time: %q has no left neighbor: %w", giver, ErrIllegalAction)
	}
	if err := r.kleinGive(giver, target); err != nil {
		return frameWaiting, err
	}
	return frameBusy, nil
}

// leftNeighbor 返回某玩家左侧邻座的玩家 id（左侧 = 回合顺序的下一位；规则 §三・时间缩短）。
func (r *runner) leftNeighbor(id string) string {
	return r.neighbor(id, 1)
}

// rightNeighbor 返回某玩家右侧邻座的玩家 id（回合顺序的前一位）。
func (r *runner) rightNeighbor(id string) string {
	return r.neighbor(id, -1)
}

// neighbor 返回按座位顺序偏移 offset 位的存活玩家 id；没有其他存活玩家时返回空串。
func (r *runner) neighbor(id string, offset int) string {
	players := r.game.Players
	if len(players) == 0 {
		return ""
	}
	start := indexOfPlayer(players, id)
	for step := 1; step <= len(players); step++ {
		idx := ((start+offset*step)%len(players) + len(players)) % len(players)
		p := players[idx]
		if p != nil && p.Alive && p.ID != id {
			return p.ID
		}
	}
	return ""
}

// aliveIDs 按座位顺序返回存活玩家 id。
func (r *runner) aliveIDs() []string {
	ids := make([]string, 0, len(r.game.Players))
	for _, p := range r.game.Players {
		if p != nil && p.Alive {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// indexOfPlayer 返回玩家在列表中的下标；不存在时返回 0。
func indexOfPlayer(players []*model.Player, id string) int {
	for i, p := range players {
		if p != nil && p.ID == id {
			return i
		}
	}
	return 0
}
