package engine

import (
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/model"
)

// execStart 开始对局：洗牌、发角色卡、决定先手，并开始第一回合。
//
// TODO(Phase 5): 完整的准备阶段——洗 6 张场所卡、洗三副卡组、按分配表发角色卡、
// 用 rng 决定先手、时间缩短轮（short_time）与困难 / Lunatic 的额外发牌。
func (r *runner) execStart() error {
	r.game.Phase = model.PhaseRunning
	r.emit(model.EventGameStarted, model.VisibilityPublic, nil, model.EventData{})

	first := ""
	for _, p := range r.game.Players {
		if p != nil && p.Alive {
			first = p.ID
			break
		}
	}
	if first == "" {
		return fmt.Errorf("engine: start: no players: %w", ErrIllegalAction)
	}

	r.engine.logger.Info("game started",
		zap.String("game_id", r.game.ID),
		zap.String("first_player", first),
	)
	r.startTurn(first)
	return nil
}

// resolvePrompt 把玩家选定的选项落到对局状态上。
//
// 注意事项：待实现的选择会在 Phase 5 / Phase 7 补齐；未实现的 kind 返回 ErrIllegalAction。
func (r *runner) resolvePrompt(pending *model.Pending, option model.Option) error {
	switch pending.Kind {
	case model.PromptChoosePlace:
		return r.applyChoosePlace(pending, option)
	case model.PromptYesNo:
		return r.applyYesNo(pending, option)
	case model.PromptChoosePlayer, model.PromptChooseDeck, model.PromptChooseMode,
		model.PromptChooseEquipment, model.PromptChooseDice, model.PromptChoosePlaceCard,
		model.PromptKleinResolve:
		// TODO(Phase 5 / Phase 7): 场所行动、战利品拾取与能力相关选择。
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
