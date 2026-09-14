package engine

import (
	"fmt"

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
	case model.PromptKleinResolve:
		return r.applyKleinResolve(pending, option)
	case model.PromptChooseEquipment:
		return r.applyLootChoice(pending, option)
	case model.PromptYesNo:
		return r.applyYesNo(pending, option)
	case model.PromptChooseDeck, model.PromptChooseMode,
		model.PromptChooseDice, model.PromptChoosePlaceCard:
		// TODO(Phase 7B): 灵梦改骰、空指定场所等能力相关的选择。
		return fmt.Errorf("engine: prompt %q: %w", pending.Kind, ErrIllegalAction)
	}
	return fmt.Errorf("engine: unknown prompt %q: %w", pending.Kind, ErrIllegalAction)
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
	r.applyMove(p, *option.Value.Int, pending.Context.D4, pending.Context.D6)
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
	if err := r.GainEquipment(pending.Player, cardID); err != nil {
		return err
	}
	r.emit(model.EventLoot, model.VisibilityPublic, nil, model.EventData{
		Player: pending.Player,
		Target: victim.ID,
		CardID: cardID,
	})
	return nil
}
