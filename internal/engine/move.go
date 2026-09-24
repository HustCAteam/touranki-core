package engine

import (
	"fmt"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// freeChoiceSum 是「自由选择目的地」的骰目合计（规则 §二・移动：合计为 7 时可去任意场所）。
const freeChoiceSum = 7

// maxMoveRerolls 是「骰目落回自己所在场所」时的最大重掷次数。
//
// 规则：移动必须离开当前场所 —— 骰到自己所在场所的号码时重掷（2012 年测评原文「必須重新再擲
// 一次骰子直到移動為止（不可以待在同一個場所）」；原作 Shadow Hunters 同理）。号码覆盖
// 2..10 去掉 7 共 8 个，正常几步内必定掷到别处；这个上限只是防御性兜底，真到上限就交给玩家
// 自由选择（选项已排除当前场所）。
const maxMoveRerolls = 20

// validateMove 校验移动步骤的参数与时机（E-6：在状态变更前完成全部校验）。
func (r *runner) validateMove(action Action) error {
	if r.game.Turn.Step != model.StepMove {
		return fmt.Errorf("engine: move in step %q: %w", r.game.Turn.Step, ErrIllegalAction)
	}
	if action.MoveMode != MoveDice && action.MoveMode != MoveAdjacent {
		return fmt.Errorf("engine: move mode %q: %w", action.MoveMode, ErrIllegalAction)
	}
	if action.MoveMode != MoveAdjacent {
		return nil
	}

	p := playerByID(r.game, r.game.Turn.Player)
	if p == nil {
		return fmt.Errorf("engine: adjacent move: turn player %q: %w", r.game.Turn.Player, ErrIllegalAction)
	}
	if action.Slot == nil {
		return fmt.Errorf("engine: adjacent move without slot: %w", ErrIllegalAction)
	}
	if !r.canMoveAdjacent(p) {
		return fmt.Errorf("engine: adjacent move: %q has no such ability: %w", p.ID, ErrIllegalAction)
	}
	if !rules.Adjacent(r.game.Board, p.Slot, *action.Slot) {
		return fmt.Errorf("engine: adjacent move to %d: %w", *action.Slot, ErrIllegalAction)
	}
	return nil
}

// execMove 处理移动步骤：把动作登记为移动帧，由移动帧掷骰或校验相邻移动。
func (r *runner) execMove(action Action) error {
	player := playerByID(r.game, r.game.Turn.Player)
	if player != nil {
		player.AttackImmuneUntilMove = false
	}
	r.pushFrame(model.Frame{
		Kind:   model.FrameMove,
		Player: r.game.Turn.Player,
		Cause:  string(action.MoveMode),
		Slot:   action.Slot,
	})
	return nil
}

// stepMove 推进移动帧。
func (r *runner) stepMove() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]
	p := playerByID(r.game, frame.Player)
	if p == nil {
		return frameWaiting, fmt.Errorf("engine: move: player %q: %w", frame.Player, ErrIllegalAction)
	}

	if frame.Stage == stagePrompt {
		// choose_place 已由 respond 处理（去处已落地并记录了 move 事件），结束移动步骤。
		r.finishStep()
		r.popFrame()
		return frameBusy, nil
	}
	return r.rollMove(idx, frame, p)
}

// rollMove 决定移动去处。
//
// mode=dice：掷 d4 + d6，合计 7 时挂起 choose_place；否则按骰目分布移动，
// 目的地等于当前场所格时记为原地（stay）。
// mode=adjacent：仅拥有相邻移动能力的角色可用，目标必须是相邻场所（Q6：可跨射程）。
func (r *runner) rollMove(idx int, frame model.Frame, p *model.Player) (frameStatus, error) {
	if MoveMode(frame.Cause) == MoveAdjacent {
		if frame.Slot == nil || !rules.Adjacent(r.game.Board, p.Slot, *frame.Slot) {
			return frameWaiting, fmt.Errorf("engine: adjacent move to %v: %w", frame.Slot, ErrIllegalAction)
		}
		r.applyMove(p, *frame.Slot, 0, 0, "adjacent")
		r.consumeAdjacentMove(p)
		r.finishStep()
		r.popFrame()
		return frameBusy, nil
	}

	if p.HasEquipment(model.CardPendulum) {
		return r.rollPendulumMove(idx, p)
	}

	from := p.Slot

	// 掷骰直到离开当前场所：落回原场所的那次作废并重掷（事件流里留一条 reroll，前端可显示）。
	var d4, d6, sum, slot int
	for attempt := 0; ; attempt++ {
		d4, d6 = r.RollDice()
		r.Emit(model.EventDiceRolled, model.EventData{
			Player: p.ID, Cause: model.CauseMove, D4: d4, D6: d6, Sum: d4 + d6,
		})
		sum = d4 + d6
		if sum == freeChoiceSum {
			ctx := model.PromptContext{Slot: new(from), D4: d4, D6: d6}
			r.pushPrompt(model.PromptChoosePlace, p.ID,
				"骰目合计为 7：请选择移动目的地（不可原地）", r.placeOptions(from), ctx)
			r.setStage(idx, stagePrompt)
			return frameBusy, nil
		}

		mapped, ok := r.game.Board.DiceMap[sum]
		if !ok {
			return frameWaiting, fmt.Errorf("engine: move: dice sum %d is not on the board: %w", sum, ErrIllegalAction)
		}
		if mapped != from {
			slot = mapped
			break
		}

		r.emit(model.EventReroll, model.VisibilityPublic, nil, model.EventData{
			Player:   p.ID,
			FromSlot: new(from),
			ToSlot:   new(mapped),
			D4:       d4,
			D6:       d6,
			Sum:      sum,
		})
		if attempt+1 >= maxMoveRerolls {
			ctx := model.PromptContext{Slot: new(from), D4: d4, D6: d6}
			r.pushPrompt(model.PromptChoosePlace, p.ID,
				"连续掷回原场所：请选择移动目的地（不可原地）", r.placeOptions(from), ctx)
			r.setStage(idx, stagePrompt)
			return frameBusy, nil
		}
	}

	r.applyMove(p, slot, d4, d6, "dice")
	r.finishStep()
	r.popFrame()
	return frameBusy, nil
}

// rollPendulumMove 掷两次移动骰，并让持有者在两次结果能到达的场所中选择。
func (r *runner) rollPendulumMove(idx int, p *model.Player) (frameStatus, error) {
	rolls := append(r.pendulumOutcome(p), r.pendulumOutcome(p)...)
	if len(rolls) == 0 {
		return frameWaiting, fmt.Errorf("engine: pendulum produced no destination: %w", ErrIllegalAction)
	}
	unique := make([]model.MoveRoll, 0, len(rolls))
	seen := make(map[int]bool, len(rolls))
	for _, roll := range rolls {
		if roll.Slot == p.Slot || seen[roll.Slot] {
			continue
		}
		seen[roll.Slot] = true
		unique = append(unique, roll)
	}
	if len(unique) == 1 {
		roll := unique[0]
		r.applyMove(p, roll.Slot, roll.D4, roll.D6, "pendulum")
		r.finishStep()
		r.popFrame()
		return frameBusy, nil
	}
	options := make([]model.Option, 0, len(unique))
	for _, roll := range unique {
		options = append(options, intOption(roll.Slot, r.game.Board.PlaceAt(roll.Slot).Name))
	}
	r.pushPrompt(model.PromptChoosePlace, p.ID,
		"灵摆：选择一次投掷结果对应的移动目的地", options,
		model.PromptContext{Slot: new(p.Slot), MoveRolls: unique, Reason: "pendulum"})
	r.setStage(idx, stagePrompt)
	return frameBusy, nil
}

func (r *runner) pendulumOutcome(p *model.Player) []model.MoveRoll {
	from := p.Slot
	for range maxMoveRerolls {
		d4, d6 := r.RollDice()
		r.Emit(model.EventDiceRolled, model.EventData{
			Player: p.ID, Cause: model.CauseMove, D4: d4, D6: d6, Sum: d4 + d6,
		})
		sum := d4 + d6
		if sum == freeChoiceSum {
			rolls := make([]model.MoveRoll, 0, len(r.game.Board.Places)-1)
			for slot := range r.game.Board.Places {
				if slot != from {
					rolls = append(rolls, model.MoveRoll{Slot: slot, D4: d4, D6: d6})
				}
			}
			return rolls
		}
		mapped, ok := r.game.Board.DiceMap[sum]
		if !ok {
			return nil
		}
		if mapped != from {
			return []model.MoveRoll{{Slot: mapped, D4: d4, D6: d6}}
		}
		r.emit(model.EventReroll, model.VisibilityPublic, nil, model.EventData{
			Player: p.ID, FromSlot: new(from), ToSlot: new(mapped),
			D4: d4, D6: d6, Sum: sum,
		})
	}
	return nil
}

// applyMove 把玩家移动到目标场所格并记录 move 事件。
//
// 参数：
//   - p：被移动的玩家。
//   - slot：目标场所格；调用方保证与当前格不同（掷骰路径会重掷到别处，相邻移动走同區域的另一格）。
//   - d4 / d6：本次掷骰结果；0 表示不是掷骰来的（相邻移动、部分能力），事件里不带骰目。
//   - cause：移动来源（"dice" / "adjacent" / "setup"），写进事件供前端区分。
func (r *runner) applyMove(p *model.Player, slot, d4, d6 int, cause string) {
	from := p.Slot
	to := slot
	data := model.EventData{Player: p.ID, ToSlot: new(to)}
	if from >= 0 {
		data.FromSlot = new(from)
	}
	if d4 > 0 {
		data.D4 = d4
	}
	if d6 > 0 {
		data.D6 = d6
		data.Sum = d4 + d6
	}

	data.Cause = cause
	p.Slot = slot
	r.emit(model.EventMove, model.VisibilityPublic, nil, data)
}

// placeOptions 返回可选目的地，排除当前所在场所格（规则 §二・移动：掷出 7 点时不可原地）。
func (r *runner) placeOptions(exclude int) []model.Option {
	options := make([]model.Option, 0, len(r.game.Board.Places))
	for slot, place := range r.game.Board.Places {
		if slot == exclude {
			continue
		}
		options = append(options, intOption(slot, place.Name))
	}
	return options
}

// canMoveAdjacent 报告灵梦是否还能使用整局一次的「梦想封印 瞬」。
func (r *runner) canMoveAdjacent(p *model.Player) bool {
	if !r.abilitiesUsable(p) || !r.hasAbility(p, content.AbilityReimuDreamSealFlash) {
		return false
	}
	spec, ok := r.engine.content.AbilitySpec(content.AbilityReimuDreamSealFlash)
	return ok && r.usageAvailable(p, content.AbilityReimuDreamSealFlash, spec)
}

func (r *runner) consumeAdjacentMove(p *model.Player) {
	if r.hasAbility(p, content.AbilityReimuDreamSealFlash) {
		p.AddUse(content.AbilityReimuDreamSealFlash)
	}
}
