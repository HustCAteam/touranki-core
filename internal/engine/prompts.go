package engine

import (
	"fmt"
	"strconv"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

const postRoll = "post_roll"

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
		return r.execAbilityParams(pending, option)
	case model.PromptKleinResolve:
		return r.applyKleinResolve(pending, option)
	case model.PromptChooseEquipment:
		if pending.Context.Card != nil {
			return r.applyCardChoice(pending, "card", option.Value.Str)
		}
		if pending.Context.Ability != "" {
			return r.execAbilityParams(pending, option)
		}
		return r.applyLootChoice(pending, option)
	case model.PromptDiscardCard:
		// 只公开未生效的标记，不转发私有提示，也不重放牌效。
		if pending.Context.Card == nil || !r.completePromptedAreaCard(*pending.Context.Card, pending.Player, "ineffective") {
			return fmt.Errorf("engine: discard without area card %q: %w", pending.ID, ErrIllegalAction)
		}
		return nil
	case model.PromptRollDice:
		if option.Value.Bool == nil || !*option.Value.Bool {
			return fmt.Errorf("engine: card roll %q: %w", pending.ID, ErrInvalidOption)
		}
		return r.applyCardChoice(pending, "roll", "true")
	case model.PromptYesNo:
		switch pending.Context.Reason {
		case "klein_keep":
			return r.applyKleinKeep(pending, option)
		case "card_effect":
			return r.applyCardConfirm(pending, option)
		case "take_all_loot":
			return r.applyTakeAllLoot(pending, option)
		case "eirin_mirror":
			if err := r.applyEirinMirror(pending, option); err != nil {
				return err
			}
			if pending.Context.Card != nil {
				r.finishCardPrompt(pending)
			}
			return nil
		case kanakoReveal:
			if *option.Value.Bool {
				return r.Reveal(pending.Player)
			}
			return nil
		case "kaguya_loot":
			return r.applyKaguyaLootConfirm(pending, option)
		default:
			return r.applyYesNo(pending, option)
		}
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
		r.removeHandCard(pending.Player, card.ID, pending.Context.Klein)
		return r.GainEquipment(pending.Player, card.ID, "")
	}
	target := pending.Player
	if len(pending.Context.Candidates) > 0 {
		target = pending.Context.Candidates[0]
	}
	if target == pending.Player {
		return r.askKleinTarget(pending.Player, card, pending.Context.Klein)
	}
	return r.kleinDeliver(pending.Player, target, card, pending.Context.Klein)
}

// applyCardChoice 把卡牌多步选择合并进 params 后回到同一 handler。
func (r *runner) applyCardChoice(pending *model.Pending, key, chosen string) error {
	if pending.Context.Card == nil || pending.Context.Card.ID == "" || key == "" || chosen == "" {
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
	params := cloneStringMap(pending.Context.Params)
	params[key] = chosen
	owner := pending.Context.Owner
	if owner == "" {
		owner = pending.Player
	}
	if err := r.applyCardHandler(card, handlerID, owner, params); err != nil {
		return err
	}
	// 目标选择可能已经压入死亡帧；若牌效不再等待输入，必须在胜负检查
	// 清空结算栈之前完成该场地牌的弃牌与 card_resolved 事件。
	if r.game.Pending == nil {
		r.completePromptedAreaCard(model.CardRef{ID: card.ID, Text: card.Text}, owner, "")
	}
	return nil
}

// applyCardConfirm 处理卡牌文字中的「可以」：拒绝即结束，确认后以 confirm=true 续接。
func (r *runner) applyCardConfirm(pending *model.Pending, option model.Option) error {
	if option.Value.Bool == nil {
		return fmt.Errorf("engine: card confirm %q: %w", pending.ID, ErrInvalidOption)
	}
	if !*option.Value.Bool {
		r.finishCardPrompt(pending)
		return nil
	}
	return r.applyCardChoice(pending, "confirm", "true")
}

// 复制与可选效果的最后一个回答也必须在死亡判胜清栈前结清原牌。
func (r *runner) finishCardPrompt(pending *model.Pending) {
	ctx := pending.Context
	card, ok := r.engine.content.Card(ctx.Card.ID)
	if !ok {
		return
	}
	reason := ""
	switch card.Handler {
	case content.HandlerHakureiShavedIce, content.HandlerHakureiIncidentResolved, content.HandlerMoriyaIncidentOccurs:
		// 旁观者不能从战报区分「可以公开但拒绝」和「身份不符」。
		if ctx.Reason == "card_effect" {
			reason = "ineffective"
		}
	}
	r.completePromptedAreaCard(model.CardRef{ID: card.ID, Text: card.Text}, ctx.Owner, reason)
}

func cloneStringMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src)+1)
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

// execAbilityParams 续接能力询问；已掷骰的效果不能重新进入发动入口。
func (r *runner) execAbilityParams(pending *model.Pending, option model.Option) error {
	ctx := &pending.Context
	if ctx.Ability == content.AbilityUtsuhoNuclearRampage {
		if pending.Kind != model.PromptChooseMode || ctx.Reason != postRoll || !r.canExecuteAbility(pending.Player, ctx.Ability) {
			return fmt.Errorf("engine: nuclear rampage %q: %w", pending.ID, ErrIllegalAction)
		}
		return content.ResolveNuclearRampage(r, pending.Player, ctx.D4, ctx.D6, option.Value.Str)
	}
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
func abilityParams(pending *model.Pending, option model.Option) (map[string]string, bool) {
	if pending.Context.Ability == "" {
		return nil, false
	}
	params := cloneStringMap(pending.Context.Params)

	switch pending.Kind {
	case model.PromptChoosePlayer, model.PromptChooseMode, model.PromptChooseEquipment:
		if option.Value.Str == "" {
			return nil, false
		}
		name := "target"
		if pending.Kind == model.PromptChooseMode {
			name = "option"
		} else if pending.Kind == model.PromptChooseEquipment {
			name = "card"
		}
		params[name] = option.Value.Str
		if pending.Kind == model.PromptChooseMode && pending.Context.Player != "" {
			params["target"] = pending.Context.Player
		}
		return params, true
	case model.PromptChoosePlaceCard:
		if option.Value.Int == nil {
			return nil, false
		}
		params["slot"] = strconv.Itoa(*option.Value.Int)
		return params, true
	case model.PromptChooseDice:
		if option.Value.Dice == nil {
			return nil, false
		}
		params["die"] = option.Value.Dice.Die
		params["face"] = strconv.Itoa(option.Value.Dice.Face)
		return params, true
	case model.PromptYesNo:
		if option.Value.Bool == nil || !*option.Value.Bool {
			return nil, false
		}
		if pending.Context.Player != "" {
			params["target"] = pending.Context.Player
		}
		return params, true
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
	cause, d4, d6 := "dice", pending.Context.D4, pending.Context.D6
	if top := r.top(); top.Kind == model.FramePlacement {
		cause = "setup"
	}
	if pending.Context.Reason == "pendulum" {
		cause = "pendulum"
		for _, roll := range pending.Context.MoveRolls {
			if roll.Slot == *option.Value.Int {
				d4, d6 = roll.D4, roll.D6
				break
			}
		}
	}
	r.applyMove(p, *option.Value.Int, d4, d6, cause)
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
