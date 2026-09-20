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
	if !rules.AttacksAllowed(r.game) {
		return fmt.Errorf("engine: attack in round %d: %w", r.game.Round, ErrIllegalAction)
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

// stepAttack 推进攻击帧：掷骰 → 灵梦改骰 → 伤害结算 → 早苗重掷 → 小町再攻击。
func (r *runner) stepAttack() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]

	switch frame.Stage {
	case stageApplied:
		r.finishStep()
		r.popFrame()
		return frameBusy, nil
	case stageReimu:
		if r.askReimuDreamSeal(idx, frame) {
			return frameBusy, nil
		}
		r.setStage(idx, stageDeal)
		return frameBusy, nil
	case stageReimuAsk, stageSanaeAsk, stageKomachiAsk:
		if r.game.Pending != nil {
			return frameWaiting, nil
		}
		r.setStage(idx, nextHookStage(frame.Stage))
		return frameBusy, nil
	case stageDeal:
		r.dealAttackDamage(frame)
		r.setStage(idx, stageSanae)
		return frameBusy, nil
	case stageSanae:
		if r.askSanaeReroll(idx, frame) {
			return frameBusy, nil
		}
		r.setStage(idx, stageKomachi)
		return frameBusy, nil
	case stageKomachi:
		if r.askKomachiSecondStrike(idx, frame) {
			return frameBusy, nil
		}
		r.setStage(idx, stageApplied)
		return frameBusy, nil
	}

	// 入口：先掷骰（不立即结算伤害，好给灵梦改骰的机会，歧义 5）。
	attacker := playerByID(r.game, frame.Player)
	if attacker == nil {
		return frameWaiting, fmt.Errorf("engine: attack: attacker %q: %w", frame.Player, ErrIllegalAction)
	}

	d4, d6 := r.rollAttackDice(attacker)
	r.setDice(idx, d4, d6)
	r.setAmount(idx, r.attackAmount(attacker, d4, d6))
	r.setStage(idx, stageReimu)
	return frameBusy, nil
}

// dealAttackDamage 按当前帧记录的骰目与伤害，对全部目标压入伤害帧。
func (r *runner) dealAttackDamage(frame model.Frame) {
	for _, target := range frame.Targets {
		r.pushFrame(model.Frame{
			Kind:   model.FrameDamage,
			Player: target,
			By:     frame.Player,
			Cause:  model.CauseAttack,
			Amount: frame.Amount,
			D4:     frame.D4,
			D6:     frame.D6,
		})
	}
}

// rollAttackDice 掷一次攻击骰：火鸟改为掷四面骰（Q1），否则掷 d4 + d6。
func (r *runner) rollAttackDice(attacker *model.Player) (int, int) {
	if r.engine.content.EquipmentForcesAttack(attacker) {
		return r.RollFace(attackDiceFaces), 0
	}
	return r.RollDice()
}

// attackAmount 按骰目算出本次攻击的伤害。
//
// 规则依据：通常为 |d6 − d4| + 装备加成，两骰相同时攻击失败（0 伤害，不加算）；
// 持有「火の鳥」时改为 d4 + 装备加成（Q1 示例）。
func (r *runner) attackAmount(attacker *model.Player, d4, d6 int) int {
	bonus := r.engine.content.EquipmentBonus(attacker)
	if r.engine.content.EquipmentForcesAttack(attacker) {
		return rules.ApplyBonus(d4, bonus)
	}
	base := rules.Damage(d4, d6)
	if base == 0 {
		return 0
	}
	return rules.ApplyBonus(base, bonus)
}

// askReimuDreamSeal 处理灵梦「夢想封印」：攻击已公开的 BOSS 时改一颗骰子（1 次）。
//
// 注意事项：歧义 5 —— 掷骰之后询问（选骰子 + 点数）。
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
	if !r.attackTargetsRevealedBoss(frame) {
		return false
	}

	r.setStage(idx, stageReimuAsk)
	if err := r.AskDice(attacker.ID, content.AbilityReimuDreamSeal, frame.D4, frame.D6); err != nil {
		r.engine.logger.Error("dream seal prompt failed", zap.Error(err))
		r.setStage(idx, stageDeal)
		return false
	}
	return true
}

// attackTargetsRevealedBoss 报告本次攻击的目标里是否有已公开的 BOSS 阵营角色。
func (r *runner) attackTargetsRevealedBoss(frame model.Frame) bool {
	for _, id := range frame.Targets {
		p := playerByID(r.game, id)
		if p == nil || !p.Revealed {
			continue
		}
		if role, ok := r.role(p); ok && role.Camp == model.CampBoss {
			return true
		}
	}
	return false
}

// nextHookStage 返回「询问已答复」之后要进入的钩子阶段。
func nextHookStage(stage string) string {
	switch stage {
	case stageReimuAsk:
		return stageDeal
	case stageSanaeAsk:
		return stageKomachi
	default:
		return stageApplied
	}
}

// askSanaeReroll 处理早苗「ミラクルフルーツ」：攻击失败或 0 伤害时询问是否重掷。
//
// 返回值：是否挂起了询问；反复进入本阶段不会重复提问（Stage 在询问前已推进）。
func (r *runner) askSanaeReroll(idx int, frame model.Frame) bool {
	if r.game.Pending != nil {
		return true
	}
	attacker := playerByID(r.game, frame.Player)
	if attacker == nil || !attacker.Alive || frame.Amount > 0 {
		return false
	}
	if !r.hasAbility(attacker, content.AbilitySanaeMiracleFruit) || !r.abilitiesUsable(attacker) {
		return false
	}
	spec, ok := r.engine.content.AbilitySpec(content.AbilitySanaeMiracleFruit)
	if !ok || !r.usageAvailable(attacker, content.AbilitySanaeMiracleFruit, spec) {
		return false
	}

	r.setStage(idx, stageSanaeAsk)
	if err := r.AskYesNo(attacker.ID, content.AbilitySanaeMiracleFruit, "",
		"攻击失败或造成 0 伤害：是否重掷骰子并回复？"); err != nil {
		r.engine.logger.Error("sanae reroll prompt failed", zap.Error(err))
		r.setStage(idx, stageKomachi)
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
	if frame.Mode == attackModeCounter {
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
	return r.game.Ruleset.Abilities &&
		r.hasAbility(p, content.AbilityCirnoDiamondBlizzard) && p.Revealed
}

// execForceAttack 报告玩家是否因装备（如「不死『火の鳥 -鳳翼天翔-』」）而必须攻击。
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
