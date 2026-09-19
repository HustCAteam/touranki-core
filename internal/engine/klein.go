package engine

import (
	"errors"
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/model"
)

// kleinGive 抽一张命莲寺卡交给 target：抽卡者先看到卡面，被交付者随后决定遵从还是宣言免责。
//
// 参数：
//   - giver string：抽卡者（回合玩家）id。
//   - target string：被交付者 id，必须是其他存活玩家。
//
// 返回值：卡组耗尽且不允许补充时视为「什么都不会发生」，返回 nil。
//
// 规则依据：规则 §二・命莲寺卡。卡面只对当事人可见（Core README 5.3 的 klein_memory），
// 宣言内容随后公开（歧义 3）。
//
// 注意事项：一致性由收到卡者自行按卡面判断并宣言——Core 不做校验，也不公开判定结果，
// 否则会泄露收到卡者的阵营（封兽鵺的撒谎因此不需要引擎特判，Phase 7 只登记其能力）。
func (r *runner) kleinGive(giver, target string) error {
	if giver == target || playerByID(r.game, target) == nil {
		return fmt.Errorf("engine: kleinji: giver %q target %q: %w", giver, target, ErrIllegalAction)
	}

	card, err := r.drawCard(model.DeckKleinji)
	if errors.Is(err, ErrDeckEmpty) {
		r.engine.logger.Warn("kleinji deck exhausted",
			zap.String("game_id", r.game.ID),
		)
		return nil
	}
	if err != nil {
		return err
	}

	// 抽卡只发生一次：记录与私有事件都在这里发，交付路径不再重复（见 kleinDeliver）。
	r.announceKleinDraw(giver, card)

	// 装备型命莲寺卡（法力经典）：卡面写明「当你获得这张牌的时候，你可以将其置于你的装备区内」，
	// 因此先由抽卡者选择留下还是照常交付（交给他人时没有效果）。
	if card.Kind == model.CardEquipment {
		ref := model.CardRef{ID: card.ID, Text: card.Text}
		r.pushPrompt(model.PromptYesNo, giver, "把「"+card.Name+"」置于你的装备区？",
			[]model.Option{boolOption(true, "置于装备区"), boolOption(false, "交给其他玩家")},
			model.PromptContext{Card: &ref, Player: giver, Candidates: []string{target}, Reason: "klein_keep"})
		return nil
	}

	return r.kleinDeliver(giver, target, card)
}

// announceKleinDraw 记录「某人抽到了某张命莲寺卡」：私有 klein_drawn 事件 + 私有记忆。
//
// 注意事项：抽卡只发生一次，因此这一段只能由 kleinGive 调用；交付路径（kleinDeliver）
// 与「法力经典留下装备」路径都不再重复发。
func (r *runner) announceKleinDraw(giver string, card model.Card) {
	ref := model.CardRef{ID: card.ID, Text: card.Text}
	r.emitPrivate(model.EventKleinDrawn, []string{giver}, model.EventData{
		Player:    giver,
		Deck:      model.DeckKleinji,
		Card:      &ref,
		Direction: model.KleinDirectionDrawn,
	})
	r.rememberKlein(giver, model.KleinDirectionDrawn, card)
}

// kleinDeliver 把**已抽到**的命莲寺卡交给 target：私有卡面 + 遵从宣言询问。
//
// 注意事项：klein_drawn 由 kleinGive 的 announceKleinDraw 发过，这里不重复。
func (r *runner) kleinDeliver(giver, target string, card model.Card) error {
	ref := model.CardRef{ID: card.ID, Text: card.Text}
	r.emitPrivate(model.EventKleinGiven, []string{giver, target}, model.EventData{
		Player: giver,
		Target: target,
		Card:   &ref,
	})
	r.rememberKlein(target, model.KleinDirectionReceived, card)

	r.pushPrompt(model.PromptKleinResolve, target, "命莲寺卡：请按卡片指示处理",
		[]model.Option{
			strOption("obey", "遵从指示"),
			strOption("nothing", "宣言「什么都不会发生」"),
		},
		// 上下文记下递卡者：E 系列的「拿走我的一件装备」与南无三的「交给递卡者」都要用到。
		model.PromptContext{Card: &ref, Player: giver},
	)
	return nil
}

// rememberKlein 把卡牌记入玩家的命莲寺记忆（私有信息，规则 §二・命莲寺卡）。
func (r *runner) rememberKlein(player, direction string, card model.Card) {
	p := playerByID(r.game, player)
	if p == nil {
		return
	}
	p.KleinMemory = append(p.KleinMemory, model.KleinRecord{
		Seq:       r.game.Seq,
		Direction: direction,
		CardID:    card.ID,
		Text:      card.Text,
	})
}

// applyKleinResolve 处理命莲寺卡的处理宣言。
//
// 规则依据：遵从指示时按卡面效果结算；宣言「什么都不会发生」时无效果（规则 §二・命莲寺卡）。
// 无论宣言如何，卡牌都进入弃牌堆；宣言公开（歧义 3）。
func (r *runner) applyKleinResolve(pending *model.Pending, option model.Option) error {
	declared := option.Value.Str
	if declared != "obey" && declared != "nothing" {
		return fmt.Errorf("engine: klein resolve %q: %w", declared, ErrInvalidOption)
	}

	receiver := playerByID(r.game, pending.Player)
	if receiver == nil {
		return fmt.Errorf("engine: klein resolve: player %q: %w", pending.Player, ErrIllegalAction)
	}

	cardID := ""
	if pending.Context.Card != nil {
		cardID = pending.Context.Card.ID
	}
	card, ok := r.engine.content.Card(cardID)
	if !ok {
		return fmt.Errorf("engine: klein resolve: unknown card %q: %w", cardID, ErrIllegalAction)
	}

	r.emit(model.EventKleinResolved, model.VisibilityPublic, nil, model.EventData{
		Player:    receiver.ID,
		CardID:    card.ID,
		Direction: declared,
	})

	if declared == "obey" {
		giver := pending.Context.Player
		if giver == "" {
			giver = receiver.ID
		}
		// 注意事项：owner 是递卡者（卡面上「交给我」「拿走我的装备」都指他），target 是收卡者。
		if err := r.applyCardEffect(card, giver, receiver.ID); err != nil {
			return err
		}
	}
	r.Discard(model.DeckKleinji, card.ID)
	return nil
}

// applyCardEffect 结算一张卡的指示效果。
//
// 返回错误：卡面效果未登记（Phase 7 补齐）时只记日志、不报错——此时视为「无效果」，
// 保证流程可继续（TODO(Phase 7)：酒 / 永遠亭 / サーヴァントフライ / 电锯 / 怀表的具体语义）。
func (r *runner) applyCardEffect(card model.Card, owner, target string) error {
	return r.applyCardHandler(card, card.Handler, owner, target)
}

// applyCardHandler 用指定的 handler id 结算卡牌效果。
//
// 用途：回应卡牌询问时要回到当初挂起的那个 handler（PromptContext.Handler）——装备卡的
// 「回合开始」效果与卡牌主效果是两个 handler，只按卡牌 id 反查会回到错的那个。
func (r *runner) applyCardHandler(card model.Card, handlerID, owner, target string) error {
	handler, ok := r.engine.content.CardHandler(handlerID)
	if !ok {
		if card.Klein != nil {
			return r.applyKleinEffect(card, target)
		}
		r.engine.logger.Warn("card handler not implemented",
			zap.String("game_id", r.game.ID),
			zap.String("card_id", card.ID),
			zap.String("handler", handlerID),
		)
		return nil
	}
	r.handlerID = handlerID
	return handler(r, card, owner, target)
}

// applyKleinEffect 结算命莲寺卡的伤害 / 回复指示。
func (r *runner) applyKleinEffect(card model.Card, target string) error {
	effect := card.Klein
	if effect.Damage > 0 {
		return r.Damage(target, effect.Damage, model.CauseCard, "")
	}
	if effect.Heal > 0 {
		return r.Heal(target, effect.Heal, model.CauseCard, "")
	}
	return nil
}
