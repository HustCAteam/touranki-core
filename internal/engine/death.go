package engine

import (
	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// 死亡帧的 Stage 取值。
const (
	stageLoot = "loot" // 已挂起战利品选择，等待击杀者回应
)

// stepDeath 处理死亡结算（规则 §二・角色死亡）。
//
// 流程：公开角色卡 → 退场（died）→ 记录击杀 / 被迫公开 → 困难与 Lunatic 的审判员公示
// → 击杀者挑 1 件战利品（辉夜为全拿，歧义 7）→ 其余装备进弃牌堆 → 胜负检查。
func (r *runner) stepDeath() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]

	victim := playerByID(r.game, frame.Player)
	if frame.Stage == stageLoot {
		// 战利品选择已回应：剩下的装备进弃牌堆，然后做胜负检查。
		r.discardRemainingEquipment(victim)
		r.popFrame()
		r.pushFrame(model.Frame{Kind: model.FrameWinCheck})
		return frameBusy, nil
	}
	if victim == nil || !victim.Alive {
		r.popFrame()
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
		if r.takesAllLoot(killer) {
			if err := r.takeAllLoot(killer, victim); err != nil {
				return frameWaiting, err
			}
			r.popFrame()
			r.pushFrame(model.Frame{Kind: model.FrameWinCheck})
			return frameBusy, nil
		}
		r.pushLootPrompt(killer.ID, victim)
		r.setStage(idx, stageLoot)
		return frameBusy, nil
	}

	r.discardRemainingEquipment(victim)
	r.popFrame()
	r.pushFrame(model.Frame{Kind: model.FrameWinCheck})
	return frameBusy, nil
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
	killer.Kills = append(killer.Kills, model.KillRecord{
		Player: victim.ID,
		Role:   victim.Role,
		HP:     r.roleHP(victim),
		Seq:    r.game.Seq,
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

// takesAllLoot 报告击杀者是否直接获得死者的全部装备（辉夜「金阁寺的一枚天井」，歧义 7）。
func (r *runner) takesAllLoot(killer *model.Player) bool {
	return r.game.Ruleset.Abilities && r.hasAbility(killer, content.AbilityKaguyaKinkakuji)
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
	if len(victim.Equipment) == 0 {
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
