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

// abilitiesUsable 报告玩家此刻能否使用特殊能力。
//
// 规则依据（§三・特殊能力）：公开自己的角色卡之后才能使用能力；封兽鵺例外，未公开也能使用。
// 同时要求 ruleset.abilities 开启（G-1）。
func (r *runner) abilitiesUsable(p *model.Player) bool {
	if p == nil || !r.game.Ruleset.Abilities {
		return false
	}
	if p.Revealed {
		return true
	}
	return r.hasAbility(p, content.AbilityNueUnknownSeed)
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

// validateAbility 校验能力的拥有关系、公开要求与次数限制（E-6：在状态变更前完成）。
func (r *runner) validateAbility(action Action) error {
	if !r.game.Ruleset.Abilities {
		return fmt.Errorf("engine: ability %q: abilities are disabled: %w", action.Ability, ErrIllegalAction)
	}
	p := playerByID(r.game, action.From)
	if p == nil || !p.Alive {
		return fmt.Errorf("engine: ability %q: player %q: %w", action.Ability, action.From, ErrIllegalAction)
	}
	if !r.hasAbility(p, action.Ability) {
		return fmt.Errorf("engine: ability %q: not owned by %q: %w", action.Ability, p.ID, ErrIllegalAction)
	}

	spec, ok := r.engine.content.AbilitySpec(action.Ability)
	if !ok || spec.Handler == nil {
		return fmt.Errorf("engine: ability %q: not implemented: %w", action.Ability, ErrIllegalAction)
	}
	if !r.abilitiesUsable(p) {
		return fmt.Errorf("engine: ability %q: must reveal first: %w", action.Ability, ErrIllegalAction)
	}
	if !r.usageAvailable(p, action.Ability, spec) {
		return fmt.Errorf("engine: ability %q: no uses left: %w", action.Ability, ErrIllegalAction)
	}
	if spec.TurnStart && r.game.Turn.Step != model.StepTurnStart {
		return fmt.Errorf("engine: ability %q: only usable at turn start: %w", action.Ability, ErrIllegalAction)
	}
	if spec.OwnTurn &&
		(r.game.Turn.Player != action.From ||
			r.game.Turn.Step == model.StepTurnStart ||
			r.game.Turn.Step == model.StepTurnEnd) {
		return fmt.Errorf("engine: ability %q: only usable during own turn: %w", action.Ability, ErrIllegalAction)
	}
	if !spec.TurnStart && !spec.OwnTurn {
		return fmt.Errorf("engine: ability %q: only usable through its reaction window: %w", action.Ability, ErrIllegalAction)
	}
	if spec.Available != nil && !spec.Available(r.game, action.From) {
		return fmt.Errorf("engine: ability %q: currently unavailable: %w", action.Ability, ErrIllegalAction)
	}
	return nil
}

// execAbility 处理特殊能力的发动：把调用交给 content 注册的 handler。
//
// 注意事项：handler 通过 effects.AddUse 记次、effects.AskYesNo / AskPlayer 追加询问；
// 应答后引擎会再次调用同一个 handler，并在 params 里带上选择结果。
func (r *runner) execAbility(action Action) error {
	handler, ok := r.engine.content.AbilityHandler(action.Ability)
	if !ok {
		return fmt.Errorf("engine: ability %q: not implemented: %w", action.Ability, ErrIllegalAction)
	}

	previousOwner, previousAbility, previousParams := r.useOwner, r.abilityID, r.abilityParams
	params := cloneStringMap(action.Params)
	r.useOwner, r.abilityID, r.abilityParams = action.From, action.Ability, params
	defer func() {
		r.useOwner, r.abilityID, r.abilityParams = previousOwner, previousAbility, previousParams
	}()

	return handler(r, action.From, params)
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
