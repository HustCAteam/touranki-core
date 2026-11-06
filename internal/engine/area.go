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
		return nil
	case model.PlaceHakurei, model.PlaceMoriya:
		return nil
	case model.PlaceHumanVillage:
		switch action.Deck {
		case model.DeckHakurei, model.DeckMoriya, model.DeckKleinji:
			return nil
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

// finishAreaAt 结束指定的场所帧。卡牌效果可能已经在该帧之上压入死亡帧，
// 因而不能一律 pop 栈顶；否则会误删死亡结算，或让终局清栈吞掉卡牌收尾。
func (r *runner) finishAreaAt(idx int) {
	if idx < 0 || idx >= len(r.game.Stack) {
		return
	}
	r.finishStep()
	copy(r.game.Stack[idx:], r.game.Stack[idx+1:])
	r.game.Stack = r.game.Stack[:len(r.game.Stack)-1]
}

// completeAreaCard 在死亡/胜负检查之前完成一次性场地牌的公开弃牌与步骤推进。
// 这保证致死牌即使立刻结束对局，也会产生 card_resolved，前端演出可以正常收尾。
func (r *runner) completeAreaCard(idx int, frame model.Frame, card model.Card) {
	deck := frame.Deck
	if deck == "" {
		deck = model.DeckID(frame.Place)
	}
	ref := model.CardRef{ID: card.ID, Text: card.Text}
	r.Discard(deck, card.ID)
	r.emit(model.EventCardResolved, model.VisibilityPublic, nil, model.EventData{
		Player: frame.Player, Deck: deck, Card: &ref,
	})
	r.finishAreaAt(idx)
}

// completePromptedAreaCard 找到正在等待该卡选择的场所帧并立即完成收尾。
// 返回 false 表示该卡来自其他流程（例如持久手牌），调用方无需处理。
func (r *runner) completePromptedAreaCard(card model.Card, owner string) bool {
	for idx := len(r.game.Stack) - 1; idx >= 0; idx-- {
		frame := r.game.Stack[idx]
		if frame.Kind != model.FrameArea || frame.Stage != stagePrompt ||
			frame.Card != card.ID || frame.Player != owner {
			continue
		}
		r.completeAreaCard(idx, frame, card)
		return true
	}
	return false
}

// areaKleinji 处理命莲寺：抽到的牌进入私有手牌，场所行动立即结束；
// 之后是否、何时打出由玩家在自己的行动窗口决定。
func (r *runner) areaKleinji(_ int, frame model.Frame) (frameStatus, error) {
	if err := r.kleinDrawToHand(frame.Player); err != nil {
		return frameWaiting, err
	}
	r.finishArea()
	return frameBusy, nil
}

// areaShrine 处理博丽神社 / 守矢神社：抽卡后立即公开并按卡牌种类结算。
func (r *runner) areaShrine(idx int, frame model.Frame) (frameStatus, error) {
	if frame.Stage == stagePrompt {
		// 挂起的卡牌选择全部完成后才舍弃；等待期间卡仍在手中。
		card, ok := r.engine.content.Card(frame.Card)
		if !ok {
			return frameWaiting, fmt.Errorf("engine: resolving card %q: %w", frame.Card, ErrIllegalAction)
		}
		r.completeAreaCard(idx, frame, card)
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
		if r.game.Pending != nil {
			r.game.Stack[idx].Card = card.ID
			r.setStage(idx, stagePrompt)
			return frameBusy, nil
		}
		r.completeAreaCard(idx, frame, card)
		return frameBusy, nil
	}
	r.finishArea()
	return frameBusy, nil
}

// areaHumanVillage 处理人类村落：先选卡组，再按对应场所的方式处理（规则 §二・人类村落）。
func (r *runner) areaHumanVillage(idx int, frame model.Frame) (frameStatus, error) {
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
		amount := eienteiDamage
		if target.HasEquipment(model.CardFrogSnakeOrnament) {
			amount = 0
		}
		if err := r.Damage(frame.Target, amount, model.CausePlace, frame.Player); err != nil {
			return frameWaiting, err
		}
	case AreaHeal:
		if err := r.Heal(frame.Target, eienteiHeal, model.CausePlace, frame.Player); err != nil {
			return frameWaiting, err
		}
	default:
		return frameWaiting, fmt.Errorf("engine: eientei mode %q: %w", frame.Mode, ErrIllegalAction)
	}
	r.offerEirinMirror()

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
