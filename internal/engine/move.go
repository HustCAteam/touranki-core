package engine

import (
	"fmt"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// freeChoiceSum 是「自由选择目的地」的骰目合计（规则 §二・移动：合计为 7 时可去任意场所）。
const freeChoiceSum = 7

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
	r.pushFrame(model.Frame{
		Kind:   model.FrameMove,
		Player: r.game.Turn.Player,
		Cause:  string(action.MoveMode), // 移动帧复用 Cause 字段保存移动方式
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
		r.applyMove(p, *frame.Slot, 0, 0)
		r.consumeAdjacentMove(p)
		r.finishStep()
		r.popFrame()
		return frameBusy, nil
	}

	d4, d6 := r.RollDice()
	sum := d4 + d6
	from := p.Slot

	if sum == freeChoiceSum {
		ctx := model.PromptContext{Slot: model.Ptr(from), D4: d4, D6: d6}
		r.pushPrompt(model.PromptChoosePlace, p.ID,
			"骰目合计为 7：请选择移动目的地（不可原地）", r.placeOptions(from), ctx)
		r.setStage(idx, stagePrompt)
		return frameBusy, nil
	}

	slot, ok := r.game.Board.DiceMap[sum]
	if !ok {
		return frameWaiting, fmt.Errorf("engine: move: dice sum %d is not on the board: %w", sum, ErrIllegalAction)
	}
	r.applyMove(p, slot, d4, d6)
	r.finishStep()
	r.popFrame()
	return frameBusy, nil
}

// applyMove 把玩家移动到目标场所格并记录事件；目标与当前格相同时记录 stay（规则 §二・移动）。
//
// 注意事项：d4 / d6 为 0 表示该移动不是掷骰来的（相邻移动），事件里不带骰目。
func (r *runner) applyMove(p *model.Player, slot, d4, d6 int) {
	from := p.Slot
	to := slot
	data := model.EventData{Player: p.ID, ToSlot: model.Ptr(to)}
	if from >= 0 {
		data.FromSlot = model.Ptr(from)
	}
	if d4 > 0 {
		data.D4 = d4
	}
	if d6 > 0 {
		data.D6 = d6
		data.Sum = d4 + d6
	}

	eventType := model.EventMove
	if slot != from {
		p.Slot = slot
	} else {
		eventType = model.EventStay
	}
	r.emit(eventType, model.VisibilityPublic, nil, data)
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

// canMoveAdjacent 报告玩家此刻是否可以使用相邻移动。
//
// 规则依据（§四）：八云紫「神隐」常驻；博丽灵梦「夢想封印 瞬」整局限 1 次。
// 两者都属于特殊能力，因此要求 abilities 开启且角色已公开（鵺除外不适用）。
func (r *runner) canMoveAdjacent(p *model.Player) bool {
	if !r.abilitiesUsable(p) {
		return false
	}
	if r.hasAbility(p, content.AbilityYukariShinobi) {
		return true
	}
	if !r.hasAbility(p, content.AbilityReimuDreamSealFlash) {
		return false
	}
	spec, ok := r.engine.content.AbilitySpec(content.AbilityReimuDreamSealFlash)
	return ok && r.usageAvailable(p, content.AbilityReimuDreamSealFlash, spec)
}

// consumeAdjacentMove 记下「夢想封印 瞬」的一次使用（紫的「神隐」不限次数）。
func (r *runner) consumeAdjacentMove(p *model.Player) {
	if r.hasAbility(p, content.AbilityYukariShinobi) {
		return
	}
	if r.hasAbility(p, content.AbilityReimuDreamSealFlash) {
		p.AddUse(content.AbilityReimuDreamSealFlash)
	}
}
