package engine

import (
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// 死亡帧的 Stage 取值。
const (
	stageCirnoAsk   = "cirno_ask"
	stageLootAll    = "loot_all"    // 等待「取得全部装备」确认
	stageLoot       = "loot"        // 等待击杀者选择一件战利品
	stageKaguyaAsk  = "kaguya_ask"  // 等待辉夜确认是否取一件装备
	stageKaguyaLoot = "kaguya_loot" // 等待辉夜选择一件装备
)

// stepDeath 处理死亡结算：先给琪露诺的濒死能力窗口，再处理退场与战利品。
func (r *runner) stepDeath() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]
	victim := playerByID(r.game, frame.Player)

	switch frame.Stage {
	case stageCirnoAsk:
		if r.game.Pending != nil {
			return frameWaiting, nil
		}
		if victim == nil || !victim.Alive || victim.Damage < r.roleHP(victim) {
			r.popFrame()
			return frameBusy, nil
		}
	case stageLootAll:
		if frame.Mode == "all" || victim == nil || len(victim.Equipment) == 0 {
			return r.afterKillerLoot(idx, frame, victim)
		}
		r.pushLootPrompt(frame.By, victim)
		r.setStage(idx, stageLoot)
		return frameBusy, nil
	case stageLoot:
		return r.afterKillerLoot(idx, frame, victim)
	case stageKaguyaAsk:
		if r.game.Pending != nil {
			return frameWaiting, nil
		}
		return r.finishDeathLoot(victim)
	case stageKaguyaLoot:
		return r.finishDeathLoot(victim)
	}
	if victim == nil || !victim.Alive {
		r.popFrame()
		return frameBusy, nil
	}
	if frame.Stage == "" && r.canCirnoFreeze(victim) {
		r.setStage(idx, stageCirnoAsk)
		if err := r.AskYesNo(victim.ID, content.AbilityCirnoFreezeAtmosphere, "",
			"伤害值已达到 9：是否公开身份并将伤害值重置为 0？"); err != nil {
			return frameWaiting, err
		}
		return frameBusy, nil
	}

	r.emit(model.EventDied, model.VisibilityPublic, nil, model.EventData{
		Player: victim.ID,
		By:     frame.By,
		Cause:  frame.Cause,
	})
	if !victim.Revealed {
		victim.Revealed = true
	}
	victim.Alive = false
	r.engine.logger.Info("player died",
		zap.String("game_id", r.game.ID),
		zap.String("player_id", victim.ID),
		zap.String("by", frame.By),
	)

	r.recordKill(frame, victim)
	r.checkForcedReveal()
	if r.judgeMode() {
		victim.IsJudge = true
		r.emit(model.EventJudgeCheck, model.VisibilityPublic, nil, model.EventData{
			Player: victim.ID,
			Judge:  victim.ID,
		})
	}

	killer := playerByID(r.game, frame.By)
	if len(victim.Equipment) > 0 && frame.Cause == model.CauseAttack && killer != nil && killer.Alive {
		if r.mayTakeAllLoot(killer) {
			r.pushTakeAllLootPrompt(killer, victim)
			r.setStage(idx, stageLootAll)
			return frameBusy, nil
		}
		r.pushLootPrompt(killer.ID, victim)
		r.setStage(idx, stageLoot)
		return frameBusy, nil
	}
	return r.afterKillerLoot(idx, frame, victim)
}

func (r *runner) canCirnoFreeze(player *model.Player) bool {
	return player != nil &&
		r.game.Ruleset.Abilities &&
		!player.Revealed &&
		player.Damage >= freezeAtmosphereMinDamage &&
		r.hasAbility(player, content.AbilityCirnoFreezeAtmosphere)
}

func (r *runner) afterKillerLoot(idx int, frame model.Frame, victim *model.Player) (frameStatus, error) {
	if victim != nil && len(victim.Equipment) > 0 {
		if kaguya := r.kaguyaLootPlayer(frame, victim); kaguya != nil {
			r.pushPrompt(model.PromptYesNo, kaguya.ID, "是否获得死者的一件装备？",
				[]model.Option{boolOption(true, "获得一件装备"), boolOption(false, "不获得")},
				model.PromptContext{
					Owner:  kaguya.ID,
					Player: victim.ID,
					Reason: "kaguya_loot",
				})
			r.setStage(idx, stageKaguyaAsk)
			return frameBusy, nil
		}
	}
	return r.finishDeathLoot(victim)
}

func (r *runner) kaguyaLootPlayer(frame model.Frame, victim *model.Player) *model.Player {
	for _, player := range r.game.Players {
		if player == nil || !player.Alive || player.ID == victim.ID {
			continue
		}
		if frame.Cause == model.CauseAttack && player.ID == frame.By {
			continue
		}
		if r.hasAbility(player, content.AbilityKaguyaKinkakuji) && r.abilitiesUsable(player) {
			return player
		}
	}
	return nil
}

func (r *runner) applyKaguyaLootConfirm(pending *model.Pending, option model.Option) error {
	if option.Value.Bool == nil {
		return fmt.Errorf("engine: kaguya loot %q: %w", pending.ID, ErrInvalidOption)
	}
	if !*option.Value.Bool {
		return nil
	}
	idx := len(r.game.Stack) - 1
	if idx < 0 || r.game.Stack[idx].Kind != model.FrameDeath {
		return fmt.Errorf("engine: kaguya loot without death frame: %w", ErrIllegalAction)
	}
	victim := playerByID(r.game, pending.Context.Player)
	if victim == nil || len(victim.Equipment) == 0 {
		return nil
	}
	r.pushLootPrompt(pending.Context.Owner, victim)
	r.setStage(idx, stageKaguyaLoot)
	return nil
}

func (r *runner) finishDeathLoot(victim *model.Player) (frameStatus, error) {
	if victim != nil {
		r.discardRemainingEquipment(victim)
		r.discardRemainingHand(victim)
	}
	r.popFrame()
	r.pushFrame(model.Frame{Kind: model.FrameWinCheck})
	return frameBusy, nil
}

// discardRemainingHand 把死者未打出的命莲寺手牌放回对应弃牌堆；卡面仍保持私有。
func (r *runner) discardRemainingHand(victim *model.Player) {
	if victim == nil || len(victim.Hand) == 0 {
		return
	}
	cards := append([]string(nil), victim.Hand...)
	victim.Hand = nil
	for i := range victim.KleinMemory {
		victim.KleinMemory[i].Held = false
	}
	for _, cardID := range cards {
		r.Discard(model.DeckKleinji, cardID)
	}
}

// recordKill 记录一次由攻击造成的击杀（小町的杀害计数与神奈子的 HP 门槛判定依赖它）。
func (r *runner) recordKill(frame model.Frame, victim *model.Player) {
	if frame.Cause != model.CauseAttack || frame.By == "" {
		return
	}
	killer := playerByID(r.game, frame.By)
	if killer == nil {
		return
	}
	priorDeaths := 0
	for _, player := range r.game.Players {
		if player != nil && !player.Alive && player.ID != victim.ID {
			priorDeaths++
		}
	}
	killer.Kills = append(killer.Kills, model.KillRecord{
		Player:      victim.ID,
		Role:        victim.Role,
		HP:          r.roleHP(victim),
		Seq:         r.game.Seq,
		PriorDeaths: priorDeaths,
	})
}

// checkForcedReveal 在检查点处理强制公开（规则 §三・真实身份公开条件）。
func (r *runner) checkForcedReveal() {
	for _, p := range r.game.Players {
		if p == nil || !p.Alive || p.Revealed {
			continue
		}
		if !rules.MustReveal(r.game, r.engine.content.Roles, p.ID) {
			continue
		}
		p.ForcedReveal = true
		if err := r.Reveal(p.ID); err != nil {
			r.engine.logger.Error("forced reveal failed",
				zap.String("game_id", r.game.ID),
				zap.String("player_id", p.ID),
				zap.Error(err),
			)
		}
	}
}

// pushLootPrompt 为击杀者挂起「挑 1 件战利品」的选择。
func (r *runner) pushLootPrompt(killer string, victim *model.Player) {
	candidates := append([]string(nil), victim.Equipment...)
	options := make([]model.Option, 0, len(candidates))
	for _, cardID := range candidates {
		options = append(options, strOption(cardID, r.cardName(cardID)))
	}
	r.pushPrompt(model.PromptChooseEquipment, killer, "选择一件战利品",
		options,
		model.PromptContext{Player: victim.ID, Candidates: candidates},
	)
}

// mayTakeAllLoot 报告击杀者是否可发动辉夜能力或白楼剑取得全部装备。
func (r *runner) mayTakeAllLoot(killer *model.Player) bool {
	if killer.HasEquipment(model.CardHakurouken) {
		return true
	}
	return r.game.Ruleset.Abilities &&
		r.hasAbility(killer, content.AbilityKaguyaKinkakuji) &&
		r.abilitiesUsable(killer)
}

func (r *runner) pushTakeAllLootPrompt(killer, victim *model.Player) {
	r.pushPrompt(model.PromptYesNo, killer.ID, "是否获得死者的全部装备？",
		[]model.Option{boolOption(true, "全部获得"), boolOption(false, "仅选择一件")},
		model.PromptContext{
			Owner: killer.ID, Player: victim.ID, Reason: "take_all_loot",
		})
}

func (r *runner) applyTakeAllLoot(pending *model.Pending, option model.Option) error {
	if option.Value.Bool == nil {
		return fmt.Errorf("engine: take all loot %q: %w", pending.ID, ErrInvalidOption)
	}
	idx := len(r.game.Stack) - 1
	if idx < 0 || r.game.Stack[idx].Kind != model.FrameDeath {
		return fmt.Errorf("engine: take all loot without death frame: %w", ErrIllegalAction)
	}
	r.game.Stack[idx].Mode = "one"
	if !*option.Value.Bool {
		return nil
	}
	killer := playerByID(r.game, pending.Context.Owner)
	victim := playerByID(r.game, pending.Context.Player)
	if killer == nil || victim == nil {
		return fmt.Errorf("engine: take all loot missing player: %w", ErrIllegalAction)
	}
	if err := r.takeAllLoot(killer, victim); err != nil {
		return err
	}
	r.game.Stack[idx].Mode = "all"
	return nil
}

// takeAllLoot 把死者的全部装备交给击杀者。
func (r *runner) takeAllLoot(killer, victim *model.Player) error {
	cards := append([]string(nil), victim.Equipment...)
	for _, cardID := range cards {
		if err := r.LoseEquipment(victim.ID, cardID); err != nil {
			return err
		}
		if err := r.GainEquipment(killer.ID, cardID, ""); err != nil {
			return err
		}
	}
	r.emit(model.EventLoot, model.VisibilityPublic, nil, model.EventData{
		Player: killer.ID,
		Target: victim.ID,
		Cards:  cards,
	})
	return nil
}

// discardRemainingEquipment 把死者剩下的装备放进对应卡组的弃牌堆。
func (r *runner) discardRemainingEquipment(victim *model.Player) {
	if victim == nil || len(victim.Equipment) == 0 {
		return
	}
	cards := append([]string(nil), victim.Equipment...)
	victim.Equipment = nil
	for _, cardID := range cards {
		deck := model.DeckMoriya
		if card, ok := r.engine.content.Card(cardID); ok && card.Deck != "" {
			deck = card.Deck
		}
		r.Discard(deck, cardID)
	}
	r.emit(model.EventLoot, model.VisibilityPublic, nil, model.EventData{
		Player: victim.ID,
		Cards:  cards,
	})
}

// cardName 返回卡牌名；未知卡牌返回 id。
func (r *runner) cardName(cardID string) string {
	if card, ok := r.engine.content.Card(cardID); ok && card.Name != "" {
		return card.Name
	}
	return cardID
}
