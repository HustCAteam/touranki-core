package engine

import (
	"errors"
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// kleinGive 抽一张命莲寺卡并交给已知目标；用于卡牌效果等已先选定收卡者的流程。
func (r *runner) kleinGive(giver, target string) error {
	if err := r.validateKleinRecipient(giver, target); err != nil {
		return err
	}
	card, ok, err := r.drawKleinCard(giver)
	if err != nil || !ok {
		return err
	}
	source := &model.KleinContext{DrawRecord: len(playerByID(r.game, giver).KleinMemory)}

	if card.Kind == model.CardEquipment {
		ref := model.CardRef{ID: card.ID, Text: card.Text}
		r.pushPrompt(model.PromptYesNo, giver, "把「"+card.Name+"」置于你的装备区？",
			[]model.Option{boolOption(true, "置于装备区"), boolOption(false, "交给其他玩家")},
			model.PromptContext{Card: &ref, Player: giver, Candidates: []string{target}, Reason: "klein_keep", Klein: source})
		return nil
	}
	return r.kleinDeliver(giver, target, card, source)
}

// kleinDrawToHand 从命莲寺牌堆抽牌并保存为抽卡者的私有手牌。
// 抽牌本身不会再强制打出；玩家之后可在自己的行动窗口提交 play_card。
func (r *runner) kleinDrawToHand(giver string) error {
	card, ok, err := r.drawKleinCard(giver)
	if err != nil || !ok {
		return err
	}
	p := playerByID(r.game, giver)
	if p == nil || !p.Alive {
		return fmt.Errorf("engine: kleinji hand owner %q: %w", giver, ErrIllegalAction)
	}
	p.Hand = append(p.Hand, card.ID)
	p.KleinMemory[len(p.KleinMemory)-1].Held = true
	return nil
}

// validatePlayCard 校验主动打出命莲寺手牌。手牌只能在自己的普通回合步骤、
// 且桌面没有其他待处理询问时使用。
func (r *runner) validatePlayCard(action Action) error {
	switch r.game.Turn.Step {
	case model.StepMove, model.StepArea, model.StepAttack:
	default:
		return fmt.Errorf("engine: play card in step %q: %w", r.game.Turn.Step, ErrIllegalAction)
	}
	p := playerByID(r.game, action.From)
	if p == nil || !p.Alive || !hasCardID(p.Hand, action.Card) {
		return fmt.Errorf("engine: play card %q not in hand: %w", action.Card, ErrIllegalAction)
	}
	card, ok := r.engine.content.Card(action.Card)
	if !ok || card.Deck != model.DeckKleinji {
		return fmt.Errorf("engine: play card %q is not a kleinji card: %w", action.Card, ErrIllegalAction)
	}
	return nil
}

// execPlayCard 开始结算一张持有的命莲寺手牌。牌在确定装备或交付目标之前仍留在手里，
// 因而断线重连也不会丢失正在处理的牌。
func (r *runner) execPlayCard(action Action) error {
	card, _ := r.engine.content.Card(action.Card)
	source := &model.KleinContext{FromHand: true}
	// Hand 按抽取顺序保存，play_card 消费第一个同 ID 副本。
	for i, record := range playerByID(r.game, action.From).KleinMemory {
		if record.Held && record.Direction == model.KleinDirectionDrawn && record.CardID == card.ID {
			source.DrawRecord = i + 1
			break
		}
	}
	if card.Kind == model.CardEquipment {
		ref := model.CardRef{ID: card.ID, Text: card.Text}
		r.pushPrompt(model.PromptYesNo, action.From, "把「"+card.Name+"」置于你的装备区？",
			[]model.Option{boolOption(true, "置于装备区"), boolOption(false, "交给其他玩家")},
			model.PromptContext{Card: &ref, Player: action.From, Reason: "klein_keep", Klein: source})
		return nil
	}
	return r.askKleinTarget(action.From, card, source)
}

func hasCardID(cards []string, cardID string) bool {
	for _, id := range cards {
		if id == cardID {
			return true
		}
	}
	return false
}

// removeHandCard 只消费主动打出的手牌；直接抽牌交付不能碰已有的同 ID 副本。
func (r *runner) removeHandCard(playerID, cardID string, source *model.KleinContext) bool {
	if source == nil || !source.FromHand {
		return false
	}
	p := playerByID(r.game, playerID)
	if p == nil {
		return false
	}
	for i, id := range p.Hand {
		if id != cardID {
			continue
		}
		p.Hand = append(p.Hand[:i], p.Hand[i+1:]...)
		if source.DrawRecord > 0 && source.DrawRecord <= len(p.KleinMemory) {
			p.KleinMemory[source.DrawRecord-1].Held = false
		}
		return true
	}
	return false
}

// drawKleinCard 抽牌并记录抽卡者可见的卡面；ok=false 表示牌堆耗尽且本次无事发生。
func (r *runner) drawKleinCard(giver string) (model.Card, bool, error) {
	card, err := r.drawCard(model.DeckKleinji)
	if errors.Is(err, ErrDeckEmpty) {
		r.engine.logger.Warn("kleinji deck exhausted", zap.String("game_id", r.game.ID))
		return model.Card{}, false, nil
	}
	if err != nil {
		return model.Card{}, false, err
	}
	r.announceKleinDraw(giver, card)
	return card, true, nil
}

// announceKleinDraw 记录「某人抽到了某张命莲寺卡」：私有 klein_drawn 事件 + 私有记忆。
//
// 注意事项：抽卡只发生一次；交付路径（kleinDeliver）与「法力经典留下装备」路径不再重复发。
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

// askKleinTarget 把已抽到的命莲寺卡留在抽卡者手里，等待其选择另一名存活玩家。
func (r *runner) askKleinTarget(giver string, card model.Card, source *model.KleinContext) error {
	targets := r.otherAliveIDs(giver)
	if len(targets) == 0 {
		r.removeHandCard(giver, card.ID, source)
		r.Discard(model.DeckKleinji, card.ID)
		return nil
	}
	options := make([]model.Option, 0, len(targets))
	for _, target := range targets {
		player := playerByID(r.game, target)
		label := target
		if player != nil {
			label = player.Name
		}
		options = append(options, strOption(target, label))
	}
	ref := model.CardRef{ID: card.ID, Text: card.Text}
	r.pushPrompt(model.PromptChoosePlayer, giver, "将命莲寺卡拖给一名其他玩家",
		options, model.PromptContext{Card: &ref, Player: giver, Candidates: targets, Reason: "klein_target", Klein: source})
	return nil
}

func (r *runner) validateKleinRecipient(giver, target string) error {
	targetPlayer := playerByID(r.game, target)
	if target == "" || targetPlayer == nil || !targetPlayer.Alive || targetPlayer.ID == giver {
		return fmt.Errorf("engine: kleinji: giver %q target %q: %w", giver, target, ErrIllegalAction)
	}
	return nil
}

// KleinInstruction 在交付与结算时读取本局真值，不把条件或身份传给其他玩家。
func (r *runner) KleinInstruction(effect *model.KleinEffect, giver, receiver string) content.KleinInstruction {
	p := r.Player(receiver)
	return content.ResolveKlein(effect, r.engine.content.Roles[p.Role], p.Damage, p.Equipment, r.Player(giver).Equipment)
}

// 询问选项同时约束 LegalActions 和实际提交；只有鵺能拒绝本应执行的指示。
func (r *runner) kleinDeclarations(card model.Card, giver, receiver string) []model.Option {
	obey := strOption("obey", "遵从指示")
	nothing := strOption("nothing", "宣言「什么都不会发生」")
	instruction := r.KleinInstruction(card.Klein, giver, receiver)
	switch {
	case instruction.RevealToGiver:
		return []model.Option{obey}
	case r.game.Ruleset.Abilities && r.hasAbility(r.Player(receiver), content.AbilityNueUnknownSeed):
		return []model.Option{obey, nothing}
	case instruction == (content.KleinInstruction{}):
		return []model.Option{nothing}
	default:
		return []model.Option{obey}
	}
}

// kleinDeliver 把**已抽到**的命莲寺卡交给 target：私有卡面 + 遵从宣言询问。
//
// 注意事项：klein_drawn 由 kleinGive 的 announceKleinDraw 发过，这里不重复。
func (r *runner) kleinDeliver(giver, target string, card model.Card, source *model.KleinContext) error {
	r.removeHandCard(giver, card.ID, source)
	ref := model.CardRef{ID: card.ID, Text: card.Text}
	r.emitPrivate(model.EventKleinGiven, []string{giver, target}, model.EventData{
		Player: giver,
		Target: target,
		Card:   &ref,
	})
	receivedRecord := r.rememberKlein(target, model.KleinDirectionReceived, card)
	context := model.KleinContext{ReceivedRecord: receivedRecord}
	if source != nil {
		context.FromHand = source.FromHand
		context.DrawRecord = source.DrawRecord
	}

	r.pushPrompt(model.PromptKleinResolve, target, "命莲寺卡：请按卡片指示处理",
		r.kleinDeclarations(card, giver, target),
		// 上下文记下递卡者：E 系列的「拿走我的一件装备」与南无三的「交给递卡者」都要用到。
		model.PromptContext{Card: &ref, Player: giver, Klein: &context},
	)
	return nil
}

// rememberKlein 把卡牌记入玩家的命莲寺记忆（私有信息，规则 §二・命莲寺卡）。
func (r *runner) rememberKlein(player, direction string, card model.Card) int {
	p := playerByID(r.game, player)
	if p == nil {
		return 0
	}
	p.KleinMemory = append(p.KleinMemory, model.KleinRecord{
		Seq:       r.game.Seq,
		Direction: direction,
		CardID:    card.ID,
		Text:      card.Text,
	})
	return len(p.KleinMemory)
}

// rememberKleinJudgment 补全本次抽取 / 交付的记忆，而不改写同一张卡的旧记录。
// 记录索引随 pending 保存，不能按同 ID 猜测最新记录（持牌可能跨回合）。
func (r *runner) rememberKleinJudgment(player, direction, cardID string, recordID int, judgment model.KleinJudgment) {
	p := playerByID(r.game, player)
	if p == nil || recordID <= 0 || recordID > len(p.KleinMemory) {
		return
	}
	record := &p.KleinMemory[recordID-1]
	if record.Direction == direction && record.CardID == cardID && record.Judgment == nil {
		record.Judgment = &judgment
	}
}

// applyKleinResolve 处理命莲寺卡的公开宣言。
//
// 只有通过询问校验的宣言才能公开并写入双方记忆。两种结果均弃牌。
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
		By:        pending.Context.Player,
		Player:    receiver.ID,
		CardID:    card.ID,
		Direction: declared,
	})
	judgment := model.KleinJudgment{
		Seq:         r.game.Seq,
		Giver:       pending.Context.Player,
		Receiver:    receiver.ID,
		Declaration: declared,
	}
	if source := pending.Context.Klein; source != nil {
		r.rememberKleinJudgment(judgment.Giver, model.KleinDirectionDrawn, card.ID, source.DrawRecord, judgment)
		r.rememberKleinJudgment(judgment.Receiver, model.KleinDirectionReceived, card.ID, source.ReceivedRecord, judgment)
	}

	if declared == "obey" {
		if err := r.applyCardEffect(card, pending.Context.Player, receiver.ID); err != nil {
			return err
		}
	}
	r.Discard(model.DeckKleinji, card.ID)
	return nil
}

// applyCardEffect 结算一张卡的指示效果。
func (r *runner) applyCardEffect(card model.Card, owner, target string) error {
	params := map[string]string{}
	if target != "" {
		params["target"] = target
	}
	return r.applyCardHandler(card, card.Handler, owner, params)
}

// applyCardHandler 用指定的 handler id 与已收集参数结算卡牌效果。
func (r *runner) applyCardHandler(card model.Card, handlerID, owner string, params map[string]string) error {
	handler, ok := r.engine.content.CardHandler(handlerID)
	if !ok {
		if card.Klein != nil {
			return r.applyKleinEffect(card, params["target"])
		}
		r.engine.logger.Warn("card handler not implemented",
			zap.String("game_id", r.game.ID),
			zap.String("card_id", card.ID),
			zap.String("handler", handlerID),
		)
		if card.Kind == model.CardOnce && (card.Deck == model.DeckHakurei || card.Deck == model.DeckMoriya) {
			return r.AskCardDiscard(owner, card.ID, "当前规则没有可执行的卡牌效果。")
		}
		return nil
	}
	previousHandler, previousCard := r.handlerID, r.cardID
	previousOwner, previousParams, previousMirror := r.cardOwner, r.cardParams, r.mirror
	r.handlerID, r.cardID, r.cardOwner = handlerID, card.ID, owner
	r.cardParams = cloneStringMap(params)
	r.mirror = nil
	defer func() {
		r.handlerID, r.cardID, r.cardOwner = previousHandler, previousCard, previousOwner
		r.cardParams, r.mirror = previousParams, previousMirror
	}()
	if err := handler(r, card, owner, r.cardParams); err != nil {
		return err
	}
	r.offerEirinMirror()
	return nil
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
