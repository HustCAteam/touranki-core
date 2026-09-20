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
	case model.PromptChooseMode:
		return r.applyChooseOption(pending, option)
	case model.PromptChooseDice:
		return r.applyChooseDice(pending, option)
	case model.PromptChoosePlaceCard:
		return r.applyChoosePlaceCard(pending, option)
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
		return nil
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

// applyChooseOption 处理能力自己的选项询问（如笑夜的伤害 / 夺装备、鳺的伤害 / 回复）。
//
// 注意事项：把上下文里的目标一并回交 handler，避免「先选目标再选效果」时丢目标。
func (r *runner) applyChooseOption(pending *model.Pending, option model.Option) error {
	if option.Value.Str == "" || pending.Context.Ability == "" {
		return fmt.Errorf("engine: choose_mode %q: %w", pending.ID, ErrInvalidOption)
	}
	params := map[string]string{"option": option.Value.Str}
	if pending.Context.Player != "" {
		params["target"] = pending.Context.Player
	}
	return r.execAbility(Action{
		Type:    ActionAbility,
		From:    pending.Player,
		Ability: pending.Context.Ability,
		Params:  params,
	})
}

// applyChooseDice 处理「选骰子与点数」：把选择作为 params 交回能力（灵梦「夢想封印」）。
func (r *runner) applyChooseDice(pending *model.Pending, option model.Option) error {
	dice := option.Value.Dice
	if dice == nil || pending.Context.Ability == "" {
		return fmt.Errorf("engine: choose_dice %q: %w", pending.ID, ErrInvalidOption)
	}
	return r.execAbility(Action{
		Type:    ActionAbility,
		From:    pending.Player,
		Ability: pending.Context.Ability,
		Params:  map[string]string{"die": dice.Die, "face": strconv.Itoa(dice.Face)},
	})
}

// applyChoosePlaceCard 处理「指定一张场所卡」：把 slot 作为 params 交回能力（灵乌路空）。
func (r *runner) applyChoosePlaceCard(pending *model.Pending, option model.Option) error {
	if option.Value.Int == nil || pending.Context.Ability == "" {
		return fmt.Errorf("engine: choose_place_card %q: %w", pending.ID, ErrInvalidOption)
	}
	return r.execAbility(Action{
		Type:    ActionAbility,
		From:    pending.Player,
		Ability: pending.Context.Ability,
		Params:  map[string]string{"slot": strconv.Itoa(*option.Value.Int)},
	})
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
