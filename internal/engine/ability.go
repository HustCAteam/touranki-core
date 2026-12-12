package engine

import (
	"fmt"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// 能力触发的时机与次数管理（docs/READING.md 的触发器一览）。
//
// 分工：本文件负责「是否可用、何时询问、记次」这些横切规则；能力的具体效果在 content 的
// handler 里实现（G-2），且只能通过 content.Effects 端口改变世界（G-3 / D-5）。

// hasAbility 报告玩家角色是否拥有给定能力中的任意一个。
func (r *runner) hasAbility(p *model.Player, abilityIDs ...string) bool {
	role, ok := r.role(p)
	if !ok {
		return false
	}
	for _, want := range abilityIDs {
		for _, id := range role.Abilities {
			if id == want {
				return true
			}
		}
	}
	return false
}

// abilitiesUsable 让引擎的技能钩子与主动技能共用公开、存活和规则开关判定。
func (r *runner) abilitiesUsable(p *model.Player) bool {
	return content.CanUseRoleSkills(r.game, p)
}

// usageAvailable 报告能力的使用次数是否还有余量。
//
// 注意事项：UsagePerTurn 的计数在回合开始时重置（resetTurnUses），因此这里与 UsageOnce 同判。
func (r *runner) usageAvailable(p *model.Player, abilityID string, spec content.AbilitySpec) bool {
	switch spec.Usage {
	case content.UsageOnce, content.UsagePerTurn:
		return p.Uses(abilityID) == 0
	}
	return true
}

// resetTurnUses 在玩家回合开始时重置「每回合一次」的能力计数。
func (r *runner) resetTurnUses(p *model.Player) {
	role, ok := r.role(p)
	if !ok {
		return
	}
	for _, abilityID := range role.Abilities {
		spec, ok := r.engine.content.AbilitySpec(abilityID)
		if ok && spec.Usage == content.UsagePerTurn {
			delete(p.AbilityUses, abilityID)
		}
	}
}

// turnStartAbilities 返回玩家回合开始需要逐个询问的能力 id（按角色能力表顺序）。
//
// 注意事项：求值复用 content.AbilityUsableNow（与视图层 abilities[].usable 同源，避免两份判定脱节）。
func (r *runner) turnStartAbilities(player string) []string {
	p := playerByID(r.game, player)
	if p == nil {
		return nil
	}
	role, ok := r.role(p)
	if !ok {
		return nil
	}

	queue := make([]string, 0, len(role.Abilities))
	for _, abilityID := range role.Abilities {
		if content.AbilityUsableNow(r.game, r.engine.content, player, abilityID) {
			queue = append(queue, abilityID)
		}
	}
	return queue
}

// askAbility 为回合开始可用的能力挂一个 yes_no 询问（allow_pass 允许玩家放弃）。
func (r *runner) askAbility(player, abilityID string) {
	pending := r.pushPrompt(model.PromptYesNo, player, "是否使用特殊能力？",
		[]model.Option{
			boolOption(true, "使用"),
			boolOption(false, "不使用"),
		},
		model.PromptContext{Ability: abilityID},
	)
	pending.AllowPass = true
}

// validateAbility 与合法动作、私有视图共用主动发动条件。
func (r *runner) validateAbility(action Action) error {
	if !content.AbilityUsableNow(r.game, r.engine.content, action.From, action.Ability) {
		return fmt.Errorf("engine: ability %q: currently unavailable: %w", action.Ability, ErrIllegalAction)
	}
	for choice := range r.abilityChoices(playerByID(r.game, action.From), action.Ability) {
		if choice.accepts(action.Params) {
			return nil
		}
	}
	return fmt.Errorf("engine: ability %q: invalid parameters: %w", action.Ability, ErrIllegalAction)
}

// canExecuteAbility 续接时复核身份和技能门槛，不重判主动时机或已在发动时消耗的次数。
func (r *runner) canExecuteAbility(player, ability string) bool {
	p := playerByID(r.game, player)
	if ability == content.AbilityCirnoFreezeAtmosphere {
		return p != nil && p.Alive && r.canCirnoFreeze(p)
	}
	return r.abilitiesUsable(p) && r.hasAbility(p, ability)
}

// execAbility 处理特殊能力的发动：把调用交给 content 注册的 handler。
//
// 注意事项：handler 通过 effects.AddUse 记次、effects.AskYesNo / AskPlayer 追加询问；
// 应答后引擎会再次调用同一个 handler，并在 params 里带上选择结果。
func (r *runner) execAbility(action Action) error {
	if !r.canExecuteAbility(action.From, action.Ability) {
		return fmt.Errorf("engine: ability %q: currently unavailable: %w", action.Ability, ErrIllegalAction)
	}
	handler, ok := r.engine.content.AbilityHandler(action.Ability)
	if !ok {
		return fmt.Errorf("engine: ability %q: not implemented: %w", action.Ability, ErrIllegalAction)
	}

	previousOwner, previousParams := r.useOwner, r.abilityParams
	r.useOwner, r.abilityParams = action.From, action.Params
	defer func() { r.useOwner, r.abilityParams = previousOwner, previousParams }()
	return handler(r, action.From, action.Params)
}

// applyYesNo 处理 yes_no 的回应：为 true 时再次调用询问对应的能力。
func (r *runner) applyYesNo(pending *model.Pending, option model.Option) error {
	if option.Value.Bool == nil {
		return fmt.Errorf("engine: yes_no %q: %w", pending.ID, ErrInvalidOption)
	}
	if !*option.Value.Bool {
		return nil // 「不使用」：不发动能力，效果为空
	}
	params, ok := abilityParams(pending, option)
	if !ok {
		return nil // 不是能力询问（例如命莲寺卡的「留下 / 交付」），不走能力路径
	}
	return r.execAbility(Action{
		Type:    ActionAbility,
		From:    pending.Player,
		Ability: pending.Context.Ability,
		Params:  params,
	})
}

// applyChoosePlayer 处理「选择一名玩家」的回应：把选中的玩家作为 params["target"] 交回能力。
//
// 注意事项：同一个 prompt kind 也用于卡牌效果的目标询问；此时由 applyCardChoice 交回卡牌
// handler（判据是 Context.Card 非空）。
func (r *runner) applyChoosePlayer(pending *model.Pending, option model.Option) error {
	if option.Value.Str == "" {
		return fmt.Errorf("engine: choose_player %q: %w", pending.ID, ErrInvalidOption)
	}
	if pending.Context.Card != nil {
		if pending.Context.Reason == "klein_target" {
			card, ok := r.engine.content.Card(pending.Context.Card.ID)
			if !ok {
				return fmt.Errorf("engine: klein target: unknown card %q: %w", pending.Context.Card.ID, ErrIllegalAction)
			}
			if err := r.validateKleinRecipient(pending.Player, option.Value.Str); err != nil {
				return err
			}
			return r.kleinDeliver(pending.Player, option.Value.Str, card, pending.Context.Klein)
		}
		return r.applyCardChoice(pending, "target", option.Value.Str)
	}
	return r.execAbilityParams(pending, option)
}
