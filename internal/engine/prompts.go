package engine

import (
	"fmt"
	"strconv"

	"touranki-core/internal/model"
)

// resolvePrompt 把玩家选定的选项落到对局状态上。
//
// 注意事项：尚未实现的选择种类返回 ErrIllegalAction；当前实现覆盖移动（choose_place）、
// 命莲寺卡（klein_resolve）、战利品（choose_equipment）与可选能力（yes_no）。
func (r *runner) resolvePrompt(pending *model.Pending, option model.Option) error {
	switch pending.Kind {
	case model.PromptChoosePlace:
		return r.applyChoosePlace(pending, option)
	case model.PromptChoosePlayer:
		return r.applyChoosePlayer(pending, option)
	case model.PromptChooseMode, model.PromptChooseDice, model.PromptChoosePlaceCard:
		// 能力自己的选择（效果 / 骰子 / 场所卡）：映射规则统一在 abilityParams。
		return r.execAbilityParams(pending, option)
	case model.PromptKleinResolve:
		return r.applyKleinResolve(pending, option)
	case model.PromptChooseEquipment:
		if pending.Context.Card != nil {
			return r.applyCardChoice(pending, option.Value.Str)
		}
		return r.applyLootChoice(pending, option)
	case model.PromptYesNo:
		if pending.Context.Reason == "klein_keep" {
			return r.applyKleinKeep(pending, option)
		}
		return r.applyYesNo(pending, option)
	case model.PromptChooseDeck:
		// 人类村落的选择由动作参数（deck）携带，不走 prompt。
		return fmt.Errorf("engine: prompt %q: %w", pending.Kind, ErrIllegalAction)
	}
	return fmt.Errorf("engine: unknown prompt %q: %w", pending.Kind, ErrIllegalAction)
}

// applyKleinKeep 处理装备型命莲寺卡（法力经典）的「留下还是交付」询问。
//
// 规则依据：卡面写明「当你获得这张牌的时候，你可以将其置于你的装备区内」；
// 选择交付时照常走命莲寺流程（收卡者宣言，交给他人时没有效果）。
func (r *runner) applyKleinKeep(pending *model.Pending, option model.Option) error {
	if option.Value.Bool == nil || pending.Context.Card == nil {
		return fmt.Errorf("engine: klein keep %q: %w", pending.ID, ErrInvalidOption)
	}
	card, ok := r.engine.content.Card(pending.Context.Card.ID)
	if !ok {
		return fmt.Errorf("engine: klein keep %q: unknown card %q: %w", pending.ID, pending.Context.Card.ID, ErrIllegalAction)
	}
	if *option.Value.Bool {
		return r.GainEquipment(pending.Player, card.ID, "")
	}
	target := pending.Player
	if len(pending.Context.Candidates) > 0 {
		target = pending.Context.Candidates[0]
	}
	if target == pending.Player {
		return r.askKleinTarget(pending.Player, card)
	}
	return r.kleinDeliver(pending.Player, target, card)
}

// applyCardChoice 处理卡牌效果的目标 / 装备询问：把选择作为 target 交回同一张卡的 handler。
//
// 注意事项：效果发起者就是回答者（pending.Player）—— 这些卡都由抽到卡的人自己选择；
// 卡牌 id 记在 Context.Card 上，用来区分「卡牌询问」与「能力询问」。
func (r *runner) applyCardChoice(pending *model.Pending, chosen string) error {
	if pending.Context.Card == nil || pending.Context.Card.ID == "" || chosen == "" {
		return fmt.Errorf("engine: card choice %q: %w", pending.ID, ErrInvalidOption)
	}
	card, ok := r.engine.content.Card(pending.Context.Card.ID)
	if !ok {
		return fmt.Errorf("engine: card choice %q: unknown card %q: %w", pending.ID, pending.Context.Card.ID, ErrIllegalAction)
	}
	handlerID := pending.Context.Handler
	if handlerID == "" {
		handlerID = card.Handler
	}
	return r.applyCardHandler(card, handlerID, pending.Player, chosen)
}

// execAbilityParams 用共享的参数映射把一次回应交回它所属的能力 handler。
func (r *runner) execAbilityParams(pending *model.Pending, option model.Option) error {
	params, ok := abilityParams(pending, option)
	if !ok {
		return fmt.Errorf("engine: ability params %q: %w", pending.ID, ErrInvalidOption)
	}
	return r.execAbility(Action{
		Type:    ActionAbility,
		From:    pending.Player,
		Ability: pending.Context.Ability,
		Params:  params,
	})
}

// abilityParams 把「对能力询问的一个回应」翻译成回交 handler 的 params。
//
// 参数：
//   - pending *model.Pending：待处理选择。
//   - option model.Option：玩家选中的选项。
//
// 返回值：
//   - map[string]string：回交 handler 的参数；无参数时为 nil。
//   - bool：false 表示这次回应不构成能力调用（取值缺失，或这不是一次能力询问）。
//
// 注意事项：这是「选项 → 能力参数」的唯一映射：提交路径（applyChoosePlayer / execAbilityParams /
// applyYesNo）与合法动作枚举的参数试跑（engine/legal.go）共用它，因此两边给出的参数形状必然一致。
func abilityParams(pending *model.Pending, option model.Option) (map[string]string, bool) {
	if pending.Context.Ability == "" {
		return nil, false
	}

	switch pending.Kind {
	case model.PromptChoosePlayer, model.PromptChooseMode:
		if option.Value.Str == "" {
			return nil, false
		}
		// choose_mode 是「效果选择」，参数名是 option；此前选过的目标一并带上（笑夜 / 鳺）。
		name := "target"
		if pending.Kind == model.PromptChooseMode {
			name = "option"
		}
		params := map[string]string{name: option.Value.Str}
		if pending.Kind == model.PromptChooseMode && pending.Context.Player != "" {
			params["target"] = pending.Context.Player
		}
		return params, true
	case model.PromptChoosePlaceCard:
		if option.Value.Int == nil {
			return nil, false
		}
		return map[string]string{"slot": strconv.Itoa(*option.Value.Int)}, true
	case model.PromptChooseDice:
		if option.Value.Dice == nil {
			return nil, false
		}
		return map[string]string{
			"die":  option.Value.Dice.Die,
			"face": strconv.Itoa(option.Value.Dice.Face),
		}, true
	case model.PromptYesNo:
		if option.Value.Bool == nil || !*option.Value.Bool {
			return nil, false
		}
		return targetParams(pending), true
	}
	return nil, false
}

// applyChoosePlace 处理骰目 7 的目的地选择：把去处落地并记录 move 事件（骰目取自 prompt 上下文）。
func (r *runner) applyChoosePlace(pending *model.Pending, option model.Option) error {
	if option.Value.Int == nil {
		return fmt.Errorf("engine: choose_place %q: %w", pending.ID, ErrInvalidOption)
	}
	p := playerByID(r.game, pending.Player)
	if p == nil {
		return fmt.Errorf("engine: choose_place %q: player %q: %w", pending.ID, pending.Player, ErrIllegalAction)
	}
	cause := "dice"
	if top := r.top(); top.Kind == model.FramePlacement {
		cause = "setup" // 开局落位的选择也走同一个询问
	}
	r.applyMove(p, *option.Value.Int, pending.Context.D4, pending.Context.D6, cause)
	return nil
}

// applyLootChoice 处理击杀者的战利品选择：把选中的装备从死者转到击杀者名下。
func (r *runner) applyLootChoice(pending *model.Pending, option model.Option) error {
	cardID := option.Value.Str
	victim := playerByID(r.game, pending.Context.Player)
	if victim == nil || cardID == "" {
		return fmt.Errorf("engine: loot choice %q: %w", pending.ID, ErrInvalidOption)
	}

	if err := r.LoseEquipment(victim.ID, cardID); err != nil {
		return err
	}
	if err := r.GainEquipment(pending.Player, cardID, ""); err != nil {
		return err
	}
	r.emit(model.EventLoot, model.VisibilityPublic, nil, model.EventData{
		Player: pending.Player,
		Target: victim.ID,
		CardID: cardID,
	})
	return nil
}
