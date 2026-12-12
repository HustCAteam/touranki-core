package engine

import (
	"fmt"

	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// 回合步骤推进与回合切换。
//
// 状态机（docs/READING.md）：TurnStart → Move（必须）→ Area（可选）→ Attack（可选）→ TurnEnd
//                                                        └─ 额外回合？→ TurnStart
//                                                        └─ 否则 → 下一位存活玩家

// nextStep 返回给定步骤的下一个步骤；turn_end 为终态。
func nextStep(step model.Step) model.Step {
	switch step {
	case model.StepTurnStart:
		return model.StepMove
	case model.StepMove:
		return model.StepArea
	case model.StepArea:
		return model.StepAttack
	}
	return model.StepTurnEnd
}

const kanakoReveal = "kanako_reveal"

// liveTurnPlayer 只用于普通回合操作；救援、战利品等询问由指定玩家独立回答。
func (r *runner) liveTurnPlayer(id string) *model.Player {
	if id != r.game.Turn.Player {
		return nil
	}
	p := playerByID(r.game, id)
	if p == nil || !p.Alive {
		return nil
	}
	return p
}

// stepTurn 处理回合帧。
func (r *runner) stepTurn() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]
	p := r.liveTurnPlayer(frame.Player)
	if p == nil {
		// 回到回合帧时，死亡、战利品和胜负检查都已结清。
		r.game.Turn.ExtraTurns = 0
		r.game.Turn.Step = model.StepTurnEnd
	}
	switch r.game.Turn.Step {
	case model.StepTurnStart:
		return r.stepTurnStart(idx, frame, p)
	case model.StepMove, model.StepArea, model.StepAttack:
		// 移动必须进行、场所行动与攻击可选：进入步骤后等待玩家发动作（或 pass）。
		r.setStage(idx, stageAwaiting)
		return frameWaiting, nil
	case model.StepTurnEnd:
		return r.stepTurnEnd(frame)
	}
	return frameWaiting, fmt.Errorf("engine: turn: unknown step %q: %w", r.game.Turn.Step, ErrIllegalAction)
}

// turnStartCards 返回该玩家回合开始时要触发的装备卡（EquipEffect.TurnStart 非空，按装备顺序）。
//
// 注意事项：卡牌数据来自 content，引擎只认 handler id，不写死具体卡面（G-1）。
func (r *runner) turnStartCards(player string) []string {
	p := playerByID(r.game, player)
	if p == nil {
		return nil
	}
	ids := make([]string, 0, len(p.Equipment))
	for _, cardID := range p.Equipment {
		card, ok := r.engine.content.Card(cardID)
		if ok && card.Equip != nil && card.Equip.TurnStart != "" {
			ids = append(ids, cardID)
		}
	}
	return ids
}

// runTurnStartCard 触发一张「回合开始」型装备卡的效果。
func (r *runner) runTurnStartCard(player, cardID string) error {
	card, ok := r.engine.content.Card(cardID)
	if !ok || card.Equip == nil || card.Equip.TurnStart == "" {
		return nil
	}
	return r.applyCardHandler(card, card.Equip.TurnStart, player, nil)
}

// stepTurnStart 只在首次进入时发事件、重置次数；回答公开询问后直接续接能力和装备队列。
func (r *runner) stepTurnStart(idx int, frame model.Frame, p *model.Player) (frameStatus, error) {
	switch frame.Stage {
	case stageQueue, stageTurnStartCards:
		// 已进入回合开始：继续逐个询问能力 / 触发装备卡。
	default:
		r.emit(model.EventTurnStarted, model.VisibilityPublic, nil, model.EventData{
			Player: frame.Player,
			Round:  r.game.Round,
		})
		// 每回合一次的能力计数在自己回合开始时重置（如帕露西「嫉妒」）。
		r.resetTurnUses(p)
		r.setStage(idx, stageQueue)
		r.setQueue(idx, r.turnStartAbilities(frame.Player))
		if r.game.Ruleset.RevealCondition && p.Role == model.RoleKanako && !p.Revealed &&
			!p.RevealPermission && r.CanReveal(p.ID) {
			r.pushPrompt(model.PromptYesNo, p.ID, "回合开始时装备着御柱，是否公开身份？",
				[]model.Option{boolOption(true, "公开"), boolOption(false, "不公开")},
				model.PromptContext{Reason: kanakoReveal})
		}
		return frameBusy, nil
	}

	if r.game.Pending != nil {
		return frameWaiting, nil
	}
	queue := r.game.Stack[idx].Queue
	if len(queue) > 0 {
		r.setQueue(idx, queue[1:])
		if frame.Stage == stageTurnStartCards {
			return frameBusy, r.runTurnStartCard(frame.Player, queue[0])
		}
		r.askAbility(frame.Player, queue[0])
		return frameBusy, nil
	}

	// 能力问完 → 触发「回合开始」型装备卡（如法力经典），再结束本步骤。
	if frame.Stage == stageQueue {
		r.setStage(idx, stageTurnStartCards)
		r.setQueue(idx, r.turnStartCards(frame.Player))
		return frameBusy, nil
	}
	r.finishStep()
	return frameBusy, nil
}

// stepTurnEnd 处理回合结束：发出 turn_ended 后交给额外回合帧决定续接还是换人。
func (r *runner) stepTurnEnd(frame model.Frame) (frameStatus, error) {
	// Servant flier 的受伤者可以不是回合拥有者，许可只持续到本回合结束。
	for _, player := range r.game.Players {
		player.RevealPermission = false
	}
	r.emit(model.EventTurnEnded, model.VisibilityPublic, nil, model.EventData{Player: frame.Player})
	r.popFrame()
	r.pushFrame(model.Frame{Kind: model.FrameExtraTurn, Player: frame.Player})
	return frameBusy, nil
}

// stepExtraTurn 先执行当前玩家自己的额外回合，再执行 Rising Game 插入的其他玩家回合。
func (r *runner) stepExtraTurn() (frameStatus, error) {
	frame := r.top()
	r.popFrame()

	if r.game.Turn.ExtraTurns > 0 && r.liveTurnPlayer(frame.Player) != nil {
		r.game.Turn.ExtraTurns--
		r.emit(model.EventExtraTurn, model.VisibilityPublic, nil, model.EventData{
			Player: frame.Player,
			Round:  r.game.Round,
		})
		r.startTurn(frame.Player)
		return frameBusy, nil
	}
	r.game.Turn.ExtraTurns = 0
	for len(r.game.Turn.ExtraTurnQueue) > 0 {
		playerID := r.game.Turn.ExtraTurnQueue[0]
		r.game.Turn.ExtraTurnQueue = r.game.Turn.ExtraTurnQueue[1:]
		player := playerByID(r.game, playerID)
		if player == nil || !player.Alive {
			continue
		}
		if r.game.Turn.ExtraTurnResume == "" {
			r.game.Turn.ExtraTurnResume = frame.Player
		}
		r.emit(model.EventExtraTurn, model.VisibilityPublic, nil, model.EventData{
			Player: playerID,
			Round:  r.game.Round,
		})
		r.startTurn(playerID)
		return frameBusy, nil
	}

	resume := r.game.Turn.ExtraTurnResume
	if resume == "" {
		resume = frame.Player
	}
	r.game.Turn.ExtraTurnResume = ""
	r.advanceTurnFrom(resume)
	return frameBusy, nil
}

// finishStep 结束当前步骤：推进到下一步骤，并让回合帧重新走步骤入口逻辑。
func (r *runner) finishStep() {
	r.game.Turn.Step = nextStep(r.game.Turn.Step)
	if idx := r.turnIndex(); idx >= 0 {
		r.setStage(idx, "")
		r.setQueue(idx, nil)
	}
}

// turnIndex 返回回合帧在结算栈中的下标；不存在时返回 -1。
func (r *runner) turnIndex() int {
	for i := len(r.game.Stack) - 1; i >= 0; i-- {
		if r.game.Stack[i].Kind == model.FrameTurn {
			return i
		}
	}
	return -1
}

// startTurn 开始某玩家的回合：重置回合状态并压入回合帧。
func (r *runner) startTurn(player string) {
	r.game.Turn.Player = player
	r.game.Turn.Step = model.StepTurnStart
	r.pushFrame(model.Frame{Kind: model.FrameTurn, Player: player})
}

// advanceTurnFrom 从原回合拥有者的座位继续；插入回合及其间的死亡不改变轮转起点。
func (r *runner) advanceTurnFrom(current string) {
	players := r.game.Players
	start := indexOfPlayer(players, current)
	for step := 1; step <= len(players); step++ {
		idx := (start + step) % len(players)
		next := players[idx]
		if next == nil || !next.Alive {
			continue
		}
		if idx <= start {
			r.game.Round++
		}
		r.startTurn(next.ID)
		return
	}
}

// CanReveal 供主动动作和卡牌的可选公开共用。
func (r *runner) CanReveal(player string) bool {
	return rules.CanReveal(r.game, r.engine.content.Roles, player)
}

// validateReveal 校验公开身份：未公开过且未被公开限制阻止（E-6）。
func (r *runner) validateReveal(action Action) error {
	p := playerByID(r.game, action.From)
	if p == nil {
		return fmt.Errorf("engine: reveal %q: %w", action.From, ErrIllegalAction)
	}
	if p.Revealed {
		return fmt.Errorf("engine: reveal %q: already revealed: %w", action.From, ErrIllegalAction)
	}
	if !r.CanReveal(action.From) {
		return fmt.Errorf("engine: reveal %q: blocked by reveal condition: %w", action.From, ErrIllegalAction)
	}
	return nil
}

// execReveal 处理公开身份。
func (r *runner) execReveal(action Action) error {
	return r.Reveal(action.From)
}

// execRespond 处理对待处理选择的回应。
//
// 注意事项：prompt_id 与取值合法性已在 validate 阶段校验（E-6：先全量校验后变更）。
func (r *runner) execRespond(action Action) error {
	pending := r.currentPrompt()
	if pending == nil {
		return ErrNoPending
	}
	option, ok := findOption(pending, action.Value)
	if !ok {
		return ErrInvalidOption
	}

	r.popPrompt()
	return r.resolvePrompt(pending, option)
}

// execPass 处理放弃：有待处理选择时放弃可选能力，否则放弃当前可选步骤。
//
// 注意事项：可否放弃已在 validate 阶段校验。
func (r *runner) execPass(_ Action) error {
	if r.currentPrompt() != nil {
		r.popPrompt()
		return nil
	}
	r.finishStep()
	return nil
}
