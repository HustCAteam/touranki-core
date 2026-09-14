package engine

import (
	"fmt"

	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// 回合步骤推进与回合切换。
//
// 状态机（DESIGN §4.4）：TurnStart → Move（必须）→ Area（可选）→ Attack（可选）→ TurnEnd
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

// stepTurn 处理回合帧。
func (r *runner) stepTurn() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]
	switch r.game.Turn.Step {
	case model.StepTurnStart:
		return r.stepTurnStart(idx, frame)
	case model.StepMove, model.StepArea, model.StepAttack:
		// 移动必须进行、场所行动与攻击可选：进入步骤后等待玩家发动作（或 pass）。
		r.setStage(idx, stageAwaiting)
		return frameWaiting, nil
	case model.StepTurnEnd:
		return r.stepTurnEnd(frame)
	}
	return frameWaiting, fmt.Errorf("engine: turn: unknown step %q: %w", r.game.Turn.Step, ErrIllegalAction)
}

// stepTurnStart 处理回合开始：先逐个询问回合开始可用的能力，再进入移动步骤。
//
// 能力强问队列存在回合帧的 Queue 里：每问完一个能力就弹一个 yes_no，
// 玩家 respond 之后继续问下一个（Phase 7 提供队列内容）。
func (r *runner) stepTurnStart(idx int, frame model.Frame) (frameStatus, error) {
	if frame.Stage != stageQueue {
		r.emit(model.EventTurnStarted, model.VisibilityPublic, nil, model.EventData{
			Player: frame.Player,
			Round:  r.game.Round,
		})
		queue := r.turnStartAbilities(frame.Player)
		if len(queue) == 0 {
			r.finishStep()
			return frameBusy, nil
		}
		r.setStage(idx, stageQueue)
		r.setQueue(idx, queue)
		return frameBusy, nil
	}

	if r.game.Pending != nil {
		return frameWaiting, nil
	}
	queue := r.game.Stack[idx].Queue
	if len(queue) == 0 {
		r.finishStep()
		return frameBusy, nil
	}
	r.setQueue(idx, queue[1:])
	r.askAbility(frame.Player, queue[0])
	return frameBusy, nil
}

// stepTurnEnd 处理回合结束：发出 turn_ended 后交给额外回合帧决定续接还是换人。
func (r *runner) stepTurnEnd(frame model.Frame) (frameStatus, error) {
	r.emit(model.EventTurnEnded, model.VisibilityPublic, nil, model.EventData{Player: frame.Player})
	r.popFrame()
	r.pushFrame(model.Frame{Kind: model.FrameExtraTurn, Player: frame.Player})
	return frameBusy, nil
}

// stepExtraTurn 处理回合切换：有待执行的额外回合时由同一玩家继续，否则轮到下一位存活玩家。
func (r *runner) stepExtraTurn() (frameStatus, error) {
	frame := r.top()
	r.popFrame()

	if r.game.Turn.ExtraTurns > 0 {
		r.game.Turn.ExtraTurns--
		r.emit(model.EventExtraTurn, model.VisibilityPublic, nil, model.EventData{
			Player: frame.Player,
			Round:  r.game.Round,
		})
		r.startTurn(frame.Player)
		return frameBusy, nil
	}

	r.advanceTurn()
	return frameBusy, nil
}

// stepWinCheck 处理胜负检查帧：有玩家达成胜利条件时结束对局。
//
// 注意事项：这里按「非终局检查点」求值；一旦有人获胜，endGame 会用终局检查点再求一次，
// 把只在游戏结束时才成立的条件（琪露诺存活、神奈子的所在场所）合并进同一批胜者（歧义 8）。
func (r *runner) stepWinCheck() (frameStatus, error) {
	r.popFrame()
	if r.game.Phase != model.PhaseRunning {
		return frameBusy, nil
	}
	outcome, ok := rules.Evaluate(r.game, r.engine.content.Roles, false)
	if !ok {
		return frameBusy, nil
	}
	return frameBusy, r.Finish(outcome.Reason)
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

// advanceTurn 把回合交给下一位存活玩家；绕过一轮时推进轮次。
func (r *runner) advanceTurn() {
	current := r.game.Turn.Player
	next := r.nextAlivePlayer(current)
	if next == "" {
		// 防御：只剩下自己时继续由自己行动；理论上胜负检查会先结束对局。
		next = current
	}
	if seatOf(r.game, next) <= seatOf(r.game, current) {
		r.game.Round++
	}
	r.startTurn(next)
}

// nextAlivePlayer 返回按座位顺序排在 id 之后的下一位存活玩家；没有其他存活玩家时返回空串。
func (r *runner) nextAlivePlayer(id string) string {
	players := r.game.Players
	if len(players) == 0 {
		return ""
	}
	start := 0
	for i, p := range players {
		if p != nil && p.ID == id {
			start = i
			break
		}
	}
	for step := 1; step <= len(players); step++ {
		p := players[(start+step)%len(players)]
		if p != nil && p.Alive && p.ID != id {
			return p.ID
		}
	}
	return ""
}

// seatOf 返回玩家的座位号；不存在时返回 0。
func seatOf(g *model.Game, id string) int {
	if p := playerByID(g, id); p != nil {
		return p.Seat
	}
	return 0
}

// execReveal 处理公开身份：先校验公开限制（reveal_condition 开启时生效），再公开。
func (r *runner) execReveal(action Action) error {
	p := playerByID(r.game, action.From)
	if p == nil {
		return fmt.Errorf("engine: reveal %q: %w", action.From, ErrIllegalAction)
	}
	if p.Revealed {
		return fmt.Errorf("engine: reveal %q: already revealed: %w", action.From, ErrIllegalAction)
	}
	if !rules.CanReveal(r.game, r.engine.content.Roles, action.From) {
		return fmt.Errorf("engine: reveal %q: blocked by reveal condition: %w", action.From, ErrIllegalAction)
	}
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
