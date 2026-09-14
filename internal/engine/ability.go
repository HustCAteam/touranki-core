package engine

import (
	"fmt"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// adjacentMoveAbilities 是提供相邻移动的能力 id（规则 §四：八云紫「神隐」、博丽灵梦「夢想封印 瞬」）。
var adjacentMoveAbilities = []string{
	content.AbilityYukariShinobi,
	content.AbilityReimuDreamSealFlash,
}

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

// turnStartAbilities 返回玩家回合开始需要逐个询问的能力 id 列表。
//
// TODO(Phase 7): 目前恒为空（注册表尚未实现）；能力落地后按「主动、可用、次数未耗尽」筛选，
// 覆盖魔理沙 / 咲夜 / 帕露希 / 永琳「壺中の天地」/ 神奈子的回合开始询问（DESIGN 5.1）。
func (r *runner) turnStartAbilities(_ string) []string {
	return nil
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

// validateAbility 校验能力的拥有关系与注册情况（E-6）。
func (r *runner) validateAbility(action Action) error {
	if !r.game.Ruleset.Abilities {
		return fmt.Errorf("engine: ability %q: abilities are disabled: %w", action.Ability, ErrIllegalAction)
	}
	p := playerByID(r.game, action.From)
	if p == nil {
		return fmt.Errorf("engine: ability %q: player %q: %w", action.Ability, action.From, ErrIllegalAction)
	}
	if !r.hasAbility(p, action.Ability) {
		return fmt.Errorf("engine: ability %q: not owned by %q: %w", action.Ability, p.ID, ErrIllegalAction)
	}
	if _, ok := r.engine.content.AbilityHandler(action.Ability); !ok {
		return fmt.Errorf("engine: ability %q: not implemented: %w", action.Ability, ErrIllegalAction)
	}
	return nil
}

// execAbility 处理特殊能力的发动。
//
// 注意事项：TODO(Phase 7) 补齐时机窗口、公开要求（reveal_condition）与次数限制；
// 目前校验在 validateAbility 中完成。
func (r *runner) execAbility(action Action) error {
	handler, ok := r.engine.content.AbilityHandler(action.Ability)
	if !ok {
		return fmt.Errorf("engine: ability %q: not implemented: %w", action.Ability, ErrIllegalAction)
	}
	return handler(r, action.From, action.Params)
}

// applyYesNo 处理 yes_no 的回应：为 true 时发动询问对应的能力。
func (r *runner) applyYesNo(pending *model.Pending, option model.Option) error {
	if option.Value.Bool == nil {
		return fmt.Errorf("engine: yes_no %q: %w", pending.ID, ErrInvalidOption)
	}
	if !*option.Value.Bool || pending.Context.Ability == "" {
		return nil
	}
	return r.execAbility(Action{Type: ActionAbility, From: pending.Player, Ability: pending.Context.Ability})
}
