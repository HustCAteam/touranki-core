package engine

import (
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/content"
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
	if action.AttackAll {
		if r.engine.content.EquipmentAttacksAllInRange(attacker) && sameTargetSet(targets, legal) {
			return nil
		}
		return fmt.Errorf("engine: all-target attack requires Master Spark and the complete target set: %w", ErrIllegalAction)
	}
	if len(targets) != 1 {
		return fmt.Errorf("engine: normal attack needs one target, got %v: %w", targets, ErrIllegalAction)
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

	frame := model.Frame{Kind: model.FrameAttack, Player: attacker.ID}
	if action.AttackAll {
		frame.Mode = attackModeEquipmentAll
		// 请求只指定集合；死亡、战利品和首死的顺序一律以座位为准。
		frame.Targets = rules.LegalAttackTargets(r.game, attacker.ID)
	} else {
		frame.Targets = []string{action.Targets[0]}
	}
	r.pushFrame(frame)
	return nil
}

// stepAttack 推进攻击帧：掷骰 → 灵梦改骰 → 早苗选择攻击或回复 → 伤害 → 吸血 → 小町再攻击。
func (r *runner) stepAttack() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]

	switch frame.Stage {
	case stageApplied:
		if frame.Mode != attackModeCounter && frame.Mode != attackModeBareCounter {
			r.finishStep()
		}
		r.popFrame()
		return frameBusy, nil
	case stageReimu:
		if r.askReimuDreamSeal(idx, frame) {
			return frameBusy, nil
		}
		r.setStage(idx, stageSanae)
		return frameBusy, nil
	case stageReimuAsk:
		if r.game.Pending != nil {
			return frameWaiting, nil
		}
		r.setStage(idx, stageSanae)
		return frameBusy, nil
	case stageSanae:
		if r.askSanaeHeal(idx, frame) {
			return frameBusy, nil
		}
		r.setStage(idx, stageDeal)
		return frameBusy, nil
	case stageSanaeAsk:
		if r.game.Pending != nil {
			return frameWaiting, nil
		}
		if frame.Mode == attackModeSanaeHeal {
			r.setStage(idx, stageApplied)
		} else {
			r.setStage(idx, stageDeal)
		}
		return frameBusy, nil
	case stageDeal:
		r.dealAttackDamage(frame)
		r.setStage(idx, stageVampire)
		return frameBusy, nil
	case stageVampire:
		if err := r.applyVampireFantasy(frame); err != nil {
			return frameWaiting, err
		}
		r.setStage(idx, stageKomachi)
		return frameBusy, nil
	case stageKomachi:
		if r.askKomachiSecondStrike(idx, frame) {
			return frameBusy, nil
		}
		r.setStage(idx, stageApplied)
		return frameBusy, nil
	case stageKomachiAsk:
		if r.game.Pending != nil {
			return frameWaiting, nil
		}
		r.setStage(idx, stageApplied)
		return frameBusy, nil
	}

	attacker := playerByID(r.game, frame.Player)
	if attacker == nil {
		return frameWaiting, fmt.Errorf("engine: attack: attacker %q: %w", frame.Player, ErrIllegalAction)
	}
	useEquipment := frame.Mode != attackModeBareCounter
	d4, d6 := r.rollAttackDice(attacker, useEquipment)
	r.Emit(model.EventDiceRolled, model.EventData{
		Player: attacker.ID, Cause: model.CauseAttack, D4: d4, D6: d6, Sum: d4 + d6,
	})
	r.setDice(idx, d4, d6)
	r.setAmount(idx, r.attackAmount(attacker, d4, d6, useEquipment))
	r.setStage(idx, stageReimu)
	return frameBusy, nil
}

// dealAttackDamage 按当前帧记录的伤害对目标结算；Master Spark 的全体攻击也伤害自己。
func (r *runner) dealAttackDamage(frame model.Frame) {
	attacker := playerByID(r.game, frame.Player)
	if attacker != nil && r.masterSparkAllAttack(frame) {
		r.pushFrame(model.Frame{
			Kind: model.FrameDamage, Player: attacker.ID, By: attacker.ID,
			Cause: model.CauseAttack, Amount: frame.Amount, D4: frame.D4, D6: frame.D6,
		})
	}
	for i := len(frame.Targets) - 1; i >= 0; i-- {
		r.pushFrame(model.Frame{
			Kind:   model.FrameDamage,
			Player: frame.Targets[i],
			By:     frame.Player,
			Cause:  model.CauseAttack,
			Amount: frame.Amount,
			D4:     frame.D4,
			D6:     frame.D6,
		})
	}
}

func (r *runner) masterSparkAllAttack(frame model.Frame) bool {
	return frame.Mode == attackModeEquipmentAll
}

// rollAttackDice 掷一次攻击骰；useEquipment 为 true 且装备火鸟时改为 1d4。
func (r *runner) rollAttackDice(attacker *model.Player, useEquipment bool) (int, int) {
	if useEquipment && r.engine.content.EquipmentUsesD4(attacker) {
		return r.RollFace(attackDiceFaces), 0
	}
	return r.RollDice()
}

// attackAmount 按骰目算出本次攻击伤害；妖梦反击不使用任何装备效果。
func (r *runner) attackAmount(attacker *model.Player, d4, d6 int, useEquipment bool) int {
	if !useEquipment {
		return rules.Damage(d4, d6)
	}
	bonus := r.engine.content.EquipmentBonus(attacker)
	if r.engine.content.EquipmentUsesD4(attacker) {
		return rules.ApplyBonus(d4, bonus)
	}
	return rules.ApplyBonus(rules.Damage(d4, d6), bonus)
}

// askReimuDreamSeal 处理灵梦「梦想封印」：攻击时改一颗骰子（1 次）。
func (r *runner) askReimuDreamSeal(idx int, frame model.Frame) bool {
	if r.game.Pending != nil {
		return true
	}
	attacker := playerByID(r.game, frame.Player)
	if attacker == nil || !attacker.Alive {
		return false
	}
	if !r.hasAbility(attacker, content.AbilityReimuDreamSeal) || !r.abilitiesUsable(attacker) {
		return false
	}
	spec, ok := r.engine.content.AbilitySpec(content.AbilityReimuDreamSeal)
	if !ok || !r.usageAvailable(attacker, content.AbilityReimuDreamSeal, spec) {
		return false
	}

	r.setStage(idx, stageReimuAsk)
	if err := r.AskDice(attacker.ID, content.AbilityReimuDreamSeal, frame.D4, frame.D6); err != nil {
		r.engine.logger.Error("dream seal prompt failed", zap.Error(err))
		r.setStage(idx, stageSanae)
		return false
	}
	return true
}

// askSanaeHeal 询问早苗是否以等量回复替代本次普通攻击。
func (r *runner) askSanaeHeal(idx int, frame model.Frame) bool {
	if r.game.Pending != nil {
		return true
	}
	if frame.Mode != "" && frame.Mode != attackModeEquipmentAll {
		return false
	}
	attacker := playerByID(r.game, frame.Player)
	if attacker == nil || !attacker.Alive ||
		!r.hasAbility(attacker, content.AbilitySanaeMiracleFruit) ||
		!r.abilitiesUsable(attacker) {
		return false
	}
	spec, ok := r.engine.content.AbilitySpec(content.AbilitySanaeMiracleFruit)
	if !ok || !r.usageAvailable(attacker, content.AbilitySanaeMiracleFruit, spec) {
		return false
	}

	r.setStage(idx, stageSanaeAsk)
	if err := r.AskYesNo(attacker.ID, content.AbilitySanaeMiracleFruit, "",
		fmt.Sprintf("本次攻击伤害为 %d：是否改为回复一名玩家？", frame.Amount)); err != nil {
		r.engine.logger.Error("sanae heal prompt failed", zap.Error(err))
		r.setStage(idx, stageDeal)
		return false
	}
	return true
}

// askKomachiSecondStrike 处理小町「ヒガンル トゥール」：攻击后询问是否自伤 2 点再攻击同一目标。
//
// 注意事项：再攻击本身（Mode=counter）不再触发本钩子，否则会形成无限链。
func (r *runner) askKomachiSecondStrike(idx int, frame model.Frame) bool {
	if r.game.Pending != nil {
		return true
	}
	if frame.Mode != "" {
		return false
	}
	attacker := playerByID(r.game, frame.Player)
	if attacker == nil || !attacker.Alive || len(frame.Targets) != 1 {
		return false
	}
	target := playerByID(r.game, frame.Targets[0])
	if target == nil || !target.Alive {
		return false
	}
	if !r.hasAbility(attacker, content.AbilityKomachiHiganRetour) || !r.abilitiesUsable(attacker) {
		return false
	}
	spec, ok := r.engine.content.AbilitySpec(content.AbilityKomachiHiganRetour)
	if !ok || !r.usageAvailable(attacker, content.AbilityKomachiHiganRetour, spec) {
		return false
	}

	r.setStage(idx, stageKomachiAsk)
	if err := r.AskYesNo(attacker.ID, content.AbilityKomachiHiganRetour, target.ID,
		"是否对自己造成 2 点伤害，并再攻击一次同一目标？"); err != nil {
		r.engine.logger.Error("higan retour prompt failed", zap.Error(err))
		r.setStage(idx, stageApplied)
		return false
	}
	return true
}

// forcedToAttack 报告玩家是否必须宣言攻击。
//
// 来源：装备「不死『火の鳥 -鳳翼天翔-』」（Q1 / Q5：始终生效）与
// 琪露诺公开身份后的「ダイアモンドブリザード」（规则 §四）。
func (r *runner) forcedToAttack(p *model.Player) bool {
	if p == nil {
		return false
	}
	if r.engine.content.EquipmentForcesAttack(p) {
		return true
	}
	return r.abilitiesUsable(p) && r.hasAbility(p, content.AbilityCirnoDiamondBlizzard)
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
