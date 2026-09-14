package engine

import (
	"fmt"

	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// attackDiceFaces 是火鸟「不死『火の鳥 -鳳翼天翔-』」攻击时使用的骰子面数（Q1：掷四面骰）。
const attackDiceFaces = 4

// validateAttack 校验攻击的时机与目标（E-6：在状态变更前完成全部校验）。
func (r *runner) validateAttack(action Action) error {
	if r.game.Turn.Step != model.StepAttack {
		return fmt.Errorf("engine: attack in step %q: %w", r.game.Turn.Step, ErrIllegalAction)
	}
	attacker := playerByID(r.game, r.game.Turn.Player)
	if attacker == nil {
		return fmt.Errorf("engine: attack: turn player %q: %w", r.game.Turn.Player, ErrIllegalAction)
	}

	legal := rules.LegalAttackTargets(r.game, attacker.ID)
	if len(legal) == 0 {
		return fmt.Errorf("engine: attack by %q: no legal target: %w", attacker.ID, ErrIllegalAction)
	}

	targets := action.Targets
	if r.engine.content.EquipmentAttacksAllInRange(attacker) {
		if !sameTargetSet(targets, legal) {
			return fmt.Errorf("engine: attack with 歌仙与动物 must hit %v, got %v: %w", legal, targets, ErrIllegalAction)
		}
		return nil
	}
	if len(targets) != 1 {
		return fmt.Errorf("engine: attack needs exactly 1 target, got %v: %w", targets, ErrIllegalAction)
	}
	if !containsString(legal, targets[0]) {
		return fmt.Errorf("engine: attack target %q out of range: %w", targets[0], ErrIllegalAction)
	}
	return nil
}

// execAttack 处理攻击步骤：把动作登记为攻击帧，由攻击帧掷骰并对全部目标生效。
//
// 规则依据：规则 §二・攻击。
func (r *runner) execAttack(action Action) error {
	attacker := playerByID(r.game, r.game.Turn.Player)
	if attacker == nil {
		return fmt.Errorf("engine: attack: turn player %q: %w", r.game.Turn.Player, ErrIllegalAction)
	}

	r.pushFrame(model.Frame{Kind: model.FrameAttack, Player: attacker.ID, Targets: append([]string(nil), action.Targets...)})
	return nil
}

// stepAttack 推进攻击帧：掷骰一次并对全部目标生效（规则 §二・攻击）。
func (r *runner) stepAttack() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]

	if frame.Stage != "" {
		// 全部伤害帧已结算完毕（或早苗的重掷挂点处理完），结束攻击步骤。
		r.finishStep()
		r.popFrame()
		return frameBusy, nil
	}

	attacker := playerByID(r.game, frame.Player)
	if attacker == nil {
		return frameWaiting, fmt.Errorf("engine: attack: attacker %q: %w", frame.Player, ErrIllegalAction)
	}

	d4, d6, amount := r.rollAttackDamage(attacker)
	// 先记攻击事件（骰目公开，R-3），再逐个压入伤害帧。
	r.setStage(idx, "resolving")
	for _, target := range frame.Targets {
		r.pushFrame(model.Frame{
			Kind:   model.FrameDamage,
			Player: target,
			By:     frame.Player,
			Cause:  model.CauseAttack,
			Amount: amount,
			D4:     d4,
			D6:     d6,
		})
	}
	return frameBusy, nil
}

// rollAttackDamage 计算一次攻击的伤害与骰目。
//
// 规则依据：通常为 |d6 − d4|，两骰相同则攻击失败、完全不造成伤害；装备「伤害 +○」在此加算（Q1）。
// 持有「不死『火の鳥 -鳳翼天翔-』」时改为掷四面骰，并以骰目加装备加算作为伤害（Q1 示例）。
func (r *runner) rollAttackDamage(attacker *model.Player) (d4, d6, amount int) {
	bonus := r.engine.content.EquipmentBonus(attacker)
	if r.engine.content.EquipmentForcesAttack(attacker) {
		d4 = r.RollFace(attackDiceFaces)
		return d4, 0, rules.ApplyBonus(d4, bonus)
	}

	d4, d6 = r.RollDice()
	base := rules.Damage(d4, d6)
	if base == 0 {
		// 攻击失败：完全不造成伤害，装备加算也不适用。
		return d4, d6, 0
	}
	return d4, d6, rules.ApplyBonus(base, bonus)
}

// execForceAttack 报告玩家是否必须攻击（装备强制发动；琪露诺的公开后强制在 Phase 7 接入）。
func (r *runner) execForceAttack(p *model.Player) bool {
	return r.engine.content.EquipmentForcesAttack(p)
}

// sameTargetSet 报告 targets 与 want 是否为同一集合（忽略顺序、不允许重复）。
func sameTargetSet(targets, want []string) bool {
	if len(targets) != len(want) {
		return false
	}
	seen := make(map[string]bool, len(targets))
	for _, id := range targets {
		if seen[id] {
			return false
		}
		seen[id] = true
	}
	for _, id := range want {
		if !seen[id] {
			return false
		}
	}
	return true
}

// containsString 报告列表是否包含目标字符串。
func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
