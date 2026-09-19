package engine

import (
	"errors"
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/model"
)

// validateArea 校验场所行动的时机与参数（E-6：在状态变更前完成全部校验）。
func (r *runner) validateArea(action Action) error {
	if r.game.Turn.Step != model.StepArea {
		return fmt.Errorf("engine: area in step %q: %w", r.game.Turn.Step, ErrIllegalAction)
	}
	p := playerByID(r.game, r.game.Turn.Player)
	if p == nil {
		return fmt.Errorf("engine: area: turn player %q: %w", r.game.Turn.Player, ErrIllegalAction)
	}
	if current := r.currentPlace(p); action.Place == "" || action.Place != current {
		return fmt.Errorf("engine: area %q: player is at %q: %w", action.Place, current, ErrIllegalAction)
	}

	switch action.Place {
	case model.PlaceKleinji:
		return r.validateKleinTarget(p.ID, action.Target)
	case model.PlaceHakurei, model.PlaceMoriya:
		return nil
	case model.PlaceHumanVillage:
		switch action.Deck {
		case model.DeckHakurei, model.DeckMoriya:
			return nil
		case model.DeckKleinji:
			return r.validateKleinTarget(p.ID, action.Target)
		}
		return fmt.Errorf("engine: human village deck %q: %w", action.Deck, ErrIllegalAction)
	case model.PlaceEientei:
		if action.AreaMode != AreaDamage && action.AreaMode != AreaHeal {
			return fmt.Errorf("engine: eientei mode %q: %w", action.AreaMode, ErrIllegalAction)
		}
		target := playerByID(r.game, action.Target)
		if target == nil || !target.Alive {
			return fmt.Errorf("engine: eientei target %q: %w", action.Target, ErrIllegalAction)
		}
		return nil
	case model.PlaceMagicForest:
		if action.Card == "" {
			return nil
		}
		if _, _, err := r.findEquipmentOwner(p.ID, action.Card); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("engine: area: unknown place %q: %w", action.Place, ErrIllegalAction)
}

// validateKleinTarget 校验命莲寺卡的交付目标：必须是其他存活玩家。
func (r *runner) validateKleinTarget(self, target string) error {
	targetPlayer := playerByID(r.game, target)
	if target == "" || targetPlayer == nil || !targetPlayer.Alive || targetPlayer.ID == self {
		return fmt.Errorf("engine: kleinji target %q: %w", target, ErrIllegalAction)
	}
	return nil
}

// execArea 处理场所行动步骤：把动作登记为场所帧，由场所帧按场所分发。
func (r *runner) execArea(action Action) error {
	p := playerByID(r.game, r.game.Turn.Player)
	if p == nil {
		return fmt.Errorf("engine: area: turn player %q: %w", r.game.Turn.Player, ErrIllegalAction)
	}

	r.pushFrame(model.Frame{
		Kind:   model.FrameArea,
		Player: p.ID,
		Place:  string(action.Place),
		Target: action.Target,
		Mode:   string(action.AreaMode),
		Deck:   action.Deck,
		Card:   action.Card,
	})
	return nil
}

// currentPlace 返回玩家当前所在场所的 id；尚未落位时返回空串。
func (r *runner) currentPlace(p *model.Player) model.PlaceID {
	return r.game.Board.PlaceAt(p.Slot).ID
}

// stepArea 按所在场所分发场所行动。
func (r *runner) stepArea() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]

	switch model.PlaceID(frame.Place) {
	case model.PlaceKleinji:
		return r.areaKleinji(idx, frame)
	case model.PlaceHakurei, model.PlaceMoriya:
		return r.areaShrine(idx, frame)
	case model.PlaceHumanVillage:
		return r.areaHumanVillage(idx, frame)
	case model.PlaceEientei:
		return r.areaEientei(idx, frame)
	case model.PlaceMagicForest:
		return r.areaMagicForest(frame)
	}
	return frameWaiting, fmt.Errorf("engine: area: unknown place %q: %w", frame.Place, ErrIllegalAction)
}

// finishArea 结束场所行动：推进步骤并弹出场所帧。
func (r *runner) finishArea() {
	r.finishStep()
	r.popFrame()
}

// areaKleinji 处理命莲寺：抽一张命莲寺卡交给指定玩家，由对方决定是否遵从。
func (r *runner) areaKleinji(idx int, frame model.Frame) (frameStatus, error) {
	if frame.Stage == stagePrompt {
		// klein_resolve 已回应并结算完毕。
		r.finishArea()
		return frameBusy, nil
	}

	target := playerByID(r.game, frame.Target)
	if frame.Target == "" || target == nil || !target.Alive || target.ID == frame.Player {
		return frameWaiting, fmt.Errorf("engine: kleinji target %q: %w", frame.Target, ErrIllegalAction)
	}

	if err := r.kleinGive(frame.Player, frame.Target); err != nil {
		return frameWaiting, err
	}
	if r.game.Pending != nil {
		r.setStage(idx, stagePrompt)
		return frameBusy, nil
	}
	r.finishArea()
	return frameBusy, nil
}

// areaShrine 处理博丽神社 / 守矢神社：抽卡后立即公开并按卡牌种类结算。
func (r *runner) areaShrine(idx int, frame model.Frame) (frameStatus, error) {
	if frame.Stage == stagePrompt {
		// 一次性卡的附加选择已回应（Phase 7 的卡牌 handler 可能挂起选择）。
		r.finishArea()
		return frameBusy, nil
	}

	deck := model.DeckID(frame.Place)
	ref, err := r.Draw(deck, frame.Player)
	if err != nil {
		return r.finishAreaOnDeckEmpty(err, idx)
	}

	card, ok := r.engine.content.Card(ref.ID)
	if !ok {
		return frameWaiting, fmt.Errorf("engine: area %q: unknown card %q: %w", frame.Place, ref.ID, ErrIllegalAction)
	}

	switch card.Kind {
	case model.CardEquipment:
		if err := r.GainEquipment(frame.Player, card.ID, ""); err != nil {
			return frameWaiting, err
		}
	default:
		// 注意事项：区域抽到的卡不预选目标 —— 需要目标的卡（永远亭的治疗、Servant flier 等）
		// 由 handler 通过 AskCardPlayer / AskCardEquipment 挂起询问；不需要目标的卡自行使用 owner。
		if err := r.applyCardEffect(card, frame.Player, ""); err != nil {
			return frameWaiting, err
		}
		r.Discard(deck, card.ID)
		r.emit(model.EventCardResolved, model.VisibilityPublic, nil, model.EventData{
			Player: frame.Player,
			Deck:   deck,
			Card:   &ref,
		})
	}
	if r.game.Pending != nil {
		r.setStage(idx, stagePrompt)
		return frameBusy, nil
	}
	r.finishArea()
	return frameBusy, nil
}

// areaHumanVillage 处理人类村落：先选卡组，再按对应场所的方式处理（规则 §二・人类村落）。
func (r *runner) areaHumanVillage(idx int, frame model.Frame) (frameStatus, error) {
	if frame.Stage == stagePrompt {
		r.finishArea()
		return frameBusy, nil
	}

	switch frame.Deck {
	case model.DeckHakurei, model.DeckMoriya:
		// 复用神社流程：把帧的 Place 临时当作对应神社，避免重复实现。
		shrine := frame
		shrine.Place = string(model.PlaceHakurei)
		if frame.Deck == model.DeckMoriya {
			shrine.Place = string(model.PlaceMoriya)
		}
		return r.areaShrine(idx, shrine)
	case model.DeckKleinji:
		return r.areaKleinji(idx, frame)
	}
	return frameWaiting, fmt.Errorf("engine: human village deck %q: %w", frame.Deck, ErrIllegalAction)
}

// areaEientei 处理永远亭：对指定玩家造成 2 点伤害或回复 1 点（可选自己）。
func (r *runner) areaEientei(idx int, frame model.Frame) (frameStatus, error) {
	if frame.Stage == stagePrompt {
		r.finishArea()
		return frameBusy, nil
	}

	target := playerByID(r.game, frame.Target)
	if target == nil || !target.Alive {
		return frameWaiting, fmt.Errorf("engine: eientei target %q: %w", frame.Target, ErrIllegalAction)
	}

	switch AreaMode(frame.Mode) {
	case AreaDamage:
		if err := r.Damage(frame.Target, eienteiDamage, model.CausePlace, frame.Player); err != nil {
			return frameWaiting, err
		}
	case AreaHeal:
		if err := r.Heal(frame.Target, eienteiHeal, model.CausePlace, frame.Player); err != nil {
			return frameWaiting, err
		}
	default:
		return frameWaiting, fmt.Errorf("engine: eientei mode %q: %w", frame.Mode, ErrIllegalAction)
	}

	if r.game.Pending != nil {
		r.setStage(idx, stagePrompt)
		return frameBusy, nil
	}
	r.finishArea()
	return frameBusy, nil
}

// areaMagicForest 处理魔法之森：夺取其他玩家持有的一件装备。
//
// 注意事项：全场（除自己外）没有任何装备时什么都不会发生，但视为已执行效果（规则 §二、Q3）。
func (r *runner) areaMagicForest(frame model.Frame) (frameStatus, error) {
	owner, cardID, err := r.findEquipmentOwner(frame.Player, frame.Card)
	if err != nil {
		return frameWaiting, err
	}
	if owner == "" {
		// 无人持有装备（或未指定卡牌）：视为已执行。
		r.finishArea()
		return frameBusy, nil
	}

	if err := r.LoseEquipment(owner, cardID); err != nil {
		return frameWaiting, err
	}
	if err := r.GainEquipment(frame.Player, cardID, ""); err != nil {
		return frameWaiting, err
	}
	r.finishArea()
	return frameBusy, nil
}

// findEquipmentOwner 查找持有指定装备的其他玩家。
//
// 返回值：owner 为空表示除自己外无人持有该装备（含未指定卡牌的情形）。
func (r *runner) findEquipmentOwner(self, cardID string) (string, string, error) {
	if cardID == "" {
		return "", "", nil
	}
	for _, p := range r.game.Players {
		if p == nil || p.ID == self || !p.Alive {
			continue
		}
		if p.HasEquipment(cardID) {
			return p.ID, cardID, nil
		}
	}
	return "", "", fmt.Errorf("engine: magic forest: nobody holds %q: %w", cardID, ErrIllegalAction)
}

// finishAreaOnDeckEmpty 卡组耗尽且不允许补充时结束场所行动（视为无效果）。
func (r *runner) finishAreaOnDeckEmpty(err error, idx int) (frameStatus, error) {
	if !errors.Is(err, ErrDeckEmpty) {
		return frameWaiting, err
	}
	r.engine.logger.Warn("area action skipped: deck empty", zap.String("game_id", r.game.ID))
	r.finishArea()
	return frameBusy, nil
}

// eienteiDamage / eienteiHeal 是永远亭的两个效果数值（规则 §二・永远亭）。
const (
	eienteiDamage = 2
	eienteiHeal   = 1
)
