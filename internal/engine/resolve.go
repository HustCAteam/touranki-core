package engine

import (
	"fmt"

	"go.uber.org/zap"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
	"touranki-core/internal/rules"
)

var _ content.Effects = (*runner)(nil)

// 帧处理结果。
type frameStatus int

// 帧处理结果取值。
const (
	frameWaiting frameStatus = iota // 等待玩家输入或玩家动作，调度循环返回
	frameBusy                       // 已推进，继续调度
)

// 帧 Stage 取值。空串表示「尚未处理本帧的入口逻辑」。
const (
	stageAwaiting       = "awaiting"         // 已进入步骤，等待玩家动作
	stagePrompt         = "prompt"           // 已挂起 Pending，等待玩家回应
	stageQueue          = "queue"            // 正在逐个询问回合开始能力
	stageTurnStartCards = "turn_start_cards" // 回合开始：正在触发装备型卡（如法力经典）
	stageApplied        = "applied"          // 本帧的主体效果已施加，等后续帧结算完再弹出
	stageCounter        = "counter"          // 伤害帧：反击询问已答复，接下来处理死亡
	stageSanae          = "sanae"            // 攻击帧：待考虑早苗的重掷
	stageSanaeAsk       = "sanae_ask"
	stageKomachi        = "komachi" // 攻击帧：待考虑小町的再攻击
	stageKomachiAsk     = "komachi_ask"
	stageReimu          = "reimu" // 攻击帧：待考虑灵梦改骰
	stageReimuAsk       = "reimu_ask"
	stageDeal           = "deal" // 攻击帧：把伤害落到目标
)

// 能力效果引用的数值与标记。
const (
	freezeAtmosphereMinDamage = 9         // 琪露诺「冻符」：伤害 9 以上而死亡时公开并归零
	vampireFantasyHeal        = 2         // 蕾米莉亚「吸血鬼幻想」：造成伤害时自回 2 点
	attackModeCounter         = "counter" // 攻击帧标记：由反击 / 再攻击产生，不做射程校验
)

// maxRunSteps 是调度循环的保险丝，防止帧逻辑写错时死循环；正常对局远达不到。
const maxRunSteps = 100000

// runner 是一次 Do 调用的执行上下文：持有引擎、对局与本次操作的随机源。
//
// 注意事项：runner 实现 content.Effects，供能力与卡牌 handler 调用（G-3 / D-5）。
type runner struct {
	engine *Engine
	game   *model.Game
	rng    *rng.Rand
	steps  int

	// useOwner 是当前正在执行的能力拥有者：handler 调用 AddUse 时用记次。
	useOwner string

	// handlerID 是当前正在执行的卡牌 handler id：卡牌 handler 挂起询问（AskCardPlayer /
	// AskCardEquipment）时记进 prompt 上下文，回应后据此回到同一个 handler。
	//
	// 注意事项：装备卡的「回合开始」效果（EquipEffect.TurnStart）与卡牌主效果是不同的
	// handler，因此不能靠 Context.Card 里的 id 反查卡牌主 handler。
	handlerID string
}

// newRunner 构造一次操作的执行上下文。
func (e *Engine) newRunner(g *model.Game) *runner {
	return &runner{engine: e, game: g, rng: rng.FromState(g.RNG)}
}

// run 推进结算栈，直到等待玩家输入或全部结算完毕（DESIGN §4.1 的调度循环）。
//
// 终止条件：① 出现 Pending（等待 respond）；② 某帧声明等待玩家动作；③ 结算栈已空。
// 注意事项：每帧处理完后优先消费 WinCheckNeeded（装备转移触发的即时胜负检查，DESIGN 4.5），
// 保证「达成胜利条件的瞬间游戏结束」发生在帧边界，且不打乱当前帧的弹栈顺序。
func (r *runner) run() error {
	for r.game.Pending == nil && len(r.game.Stack) > 0 {
		r.steps++
		if r.steps > maxRunSteps {
			return fmt.Errorf("engine: resolve: too many frames: %w", ErrIllegalAction)
		}
		status, err := r.stepTop()
		if err != nil {
			return err
		}
		if r.game.WinCheckNeeded {
			r.game.WinCheckNeeded = false
			r.pushFrame(model.Frame{Kind: model.FrameWinCheck})
			continue
		}
		if status == frameWaiting {
			return nil
		}
	}
	return nil
}

// stepTop 处理栈顶帧。
func (r *runner) stepTop() (frameStatus, error) {
	kind := r.top().Kind
	switch kind {
	case model.FramePlacement:
		return r.stepPlacement()
	case model.FrameTurn:
		return r.stepTurn()
	case model.FrameMove:
		return r.stepMove()
	case model.FrameArea:
		return r.stepArea()
	case model.FrameAttack:
		return r.stepAttack()
	case model.FrameDamage:
		return r.stepDamage()
	case model.FrameDeath:
		return r.stepDeath()
	case model.FrameWinCheck:
		return r.stepWinCheck()
	case model.FrameExtraTurn:
		return r.stepExtraTurn()
	case model.FrameShortTime:
		return r.stepShortTime()
	}
	return frameWaiting, fmt.Errorf("engine: resolve: unsupported frame %q: %w", kind, ErrIllegalAction)
}

// top 返回栈顶帧；栈空时返回零值。
func (r *runner) top() model.Frame {
	if len(r.game.Stack) == 0 {
		return model.Frame{}
	}
	return r.game.Stack[len(r.game.Stack)-1]
}

// frameAt 返回第 i 帧；下标越界时返回零值与 false。
func (r *runner) frameAt(i int) (model.Frame, bool) {
	if i < 0 || i >= len(r.game.Stack) {
		return model.Frame{}, false
	}
	return r.game.Stack[i], true
}

// pushFrame 压入一帧。
func (r *runner) pushFrame(frame model.Frame) {
	r.game.Stack = append(r.game.Stack, frame)
}

// popFrame 弹出栈顶帧。
func (r *runner) popFrame() {
	if n := len(r.game.Stack); n > 0 {
		r.game.Stack = r.game.Stack[:n-1]
	}
}

// setStage 设置第 i 帧的 Stage。
//
// 注意事项：下标在 pushFrame 之后依然有效（append 只追加，不移动已有元素），
// 但 popFrame 之后必须重新取下标。
func (r *runner) setStage(i int, stage string) {
	if i >= 0 && i < len(r.game.Stack) {
		r.game.Stack[i].Stage = stage
	}
}

// setAmount 设置第 i 帧的数值字段（如攻击帧记下骰子算出的伤害）。
func (r *runner) setAmount(i, amount int) {
	if i >= 0 && i < len(r.game.Stack) {
		r.game.Stack[i].Amount = amount
	}
}

// setDice 设置第 i 帧记录的骰目（灵梦改骰 / 早苗重掷会改写）。
func (r *runner) setDice(i, d4, d6 int) {
	if i >= 0 && i < len(r.game.Stack) {
		r.game.Stack[i].D4 = d4
		r.game.Stack[i].D6 = d6
	}
}

// setQueue 设置第 i 帧的待处理队列。
func (r *runner) setQueue(i int, queue []string) {
	if i >= 0 && i < len(r.game.Stack) {
		r.game.Stack[i].Queue = queue
	}
}

// emit 追加一条事件。
//
// 注意事项：事件的 seq 取当前状态版本号——同一次操作产生的事件共享该版本号（README 5.5）。
func (r *runner) emit(eventType model.EventType, visibility model.Visibility, to []string, data model.EventData) {
	event := model.Event{
		Seq:        r.game.Seq,
		Type:       eventType,
		Visibility: visibility,
		To:         to,
		Data:       data,
	}
	r.game.Events = append(r.game.Events, event)
	r.engine.logger.Debug("event emitted",
		zap.String("game_id", r.game.ID),
		zap.String("type", string(eventType)),
		zap.String("visibility", string(visibility)),
		zap.Int64("seq", event.Seq),
	)
}

// Emit 追加一条公开事件（content.Effects 端口）。
func (r *runner) Emit(eventType model.EventType, data model.EventData) {
	r.emit(eventType, model.VisibilityPublic, nil, data)
}

// EmitPrivate 追加一条只对 to 中玩家可见的事件（content.Effects 端口）。
func (r *runner) EmitPrivate(eventType model.EventType, to []string, data model.EventData) {
	r.emit(eventType, model.VisibilityPrivate, to, data)
}

// emitPrivate 追加一条只对 to 中玩家可见的事件。
func (r *runner) emitPrivate(eventType model.EventType, to []string, data model.EventData) {
	r.emit(eventType, model.VisibilityPrivate, to, data)
}

// pushPrompt 挂起一个待处理选择。
//
// prompt_id 由 Game.PromptSeq 单调生成 pr-<N>，禁止随机（DESIGN 4.3）。
func (r *runner) pushPrompt(kind model.PromptKind, player, text string, options []model.Option, ctx model.PromptContext) *model.Pending {
	r.game.PromptSeq++
	pending := &model.Pending{
		ID:      fmt.Sprintf("pr-%d", r.game.PromptSeq),
		Player:  player,
		Kind:    kind,
		Text:    text,
		Options: options,
		Context: ctx,
	}
	r.game.Pending = pending
	r.engine.logger.Debug("prompt raised",
		zap.String("game_id", r.game.ID),
		zap.String("player_id", player),
		zap.String("prompt_id", pending.ID),
		zap.String("kind", string(kind)),
	)
	return pending
}

// popPrompt 清空当前待处理选择。
func (r *runner) popPrompt() {
	r.game.Pending = nil
}

// currentPrompt 返回当前待处理选择；没有时返回 nil。
func (r *runner) currentPrompt() *model.Pending {
	return r.game.Pending
}

// Game 返回只读的对局状态。
func (r *runner) Game() *model.Game {
	return r.game
}

// Player 返回玩家 id 对应的玩家；不存在时返回 nil。
func (r *runner) Player(id string) *model.Player {
	return playerByID(r.game, id)
}

// RollDice 掷四面骰与六面骰。
//
// 注意事项：骰目由调用方记入事件（R-3），本方法只负责掷。
func (r *runner) RollDice() (int, int) {
	return r.rng.Dice4(), r.rng.Dice6()
}

// RollFace 掷一颗 faces 面骰，返回 1..faces。
func (r *runner) RollFace(faces int) int {
	if faces <= 0 {
		return 0
	}
	return r.rng.Intn(faces) + 1
}

// Damage 对目标造成伤害并记录事件；伤害达到角色 HP 时压入死亡帧。
//
// 注意事项：死亡与战利品的结算由死亡帧负责（engine/death.go）；
// 经由本方法造成的伤害不带骰目，需要记录骰目的攻击走 damageWith。
func (r *runner) Damage(target string, amount int, cause, by string) error {
	return r.DamageWithDice(target, amount, cause, by, 0, 0)
}

// DamageWithDice 与 Damage 相同，但把来源骰目记入伤害事件（R-3）。
func (r *runner) DamageWithDice(target string, amount int, cause, by string, d4, d6 int) error {
	return r.damageWith(target, amount, cause, by, d4, d6)
}

// damageWith 造成伤害并记录事件，可带上本次伤害的骰目（R-3）。
func (r *runner) damageWith(target string, amount int, cause, by string, d4, d6 int) error {
	if _, err := r.applyDamage(target, amount, cause, by, d4, d6); err != nil {
		return err
	}
	r.pushDeathIfNeeded(target, by, cause)
	return nil
}

// applyDamage 施加伤害并记录事件，返回「是否达到死亡条件」；**不**压入死亡帧。
//
// 注意事项：分开的理由是攻击路径要在死亡处理之前插入「受到攻击伤害时」的反应能力（规则 §四・妖梦）；
// 琪露诺的濒死归零也在这里处理，因此归零后不再算致死。
func (r *runner) applyDamage(target string, amount int, cause, by string, d4, d6 int) (bool, error) {
	p := playerByID(r.game, target)
	if p == nil {
		return false, fmt.Errorf("engine: damage %q: %w", target, ErrIllegalAction)
	}
	if amount < 0 {
		amount = 0
	}

	p.Damage += amount
	data := model.EventData{
		Player: target,
		Amount: model.Ptr(amount),
		Cause:  cause,
		By:     by,
		After:  model.Ptr(p.Damage),
		D4:     d4,
		D6:     d6,
	}
	if d4 > 0 && d6 > 0 {
		data.Sum = d4 + d6
	}
	r.emit(model.EventDamage, model.VisibilityPublic, nil, data)

	hp := r.roleHP(p)
	if hp <= 0 || !p.Alive || p.Damage < hp {
		return false, nil
	}
	return !r.applyFreezeAtmosphere(p), nil
}

// pushDeathIfNeeded 在伤害达到角色 HP 时压入死亡帧。
func (r *runner) pushDeathIfNeeded(target, by, cause string) {
	p := playerByID(r.game, target)
	if p == nil || !p.Alive {
		return
	}
	if hp := r.roleHP(p); hp > 0 && p.Damage >= hp {
		r.pushFrame(model.Frame{Kind: model.FrameDeath, Player: target, By: by, Cause: cause})
	}
}

// applyFreezeAtmosphere 处理琪露诺「冻符『フリーズアトモスフェア』」（规则 §四）。
//
// 效果：伤害达到 9 以上而死亡时，公开自己的真实身份并立刻把伤害改为 0（GRAZE）。
// 返回值：是否因此免于死亡。
func (r *runner) applyFreezeAtmosphere(p *model.Player) bool {
	if !r.game.Ruleset.Abilities || !r.hasAbility(p, content.AbilityCirnoFreezeAtmosphere) {
		return false
	}
	if p.Damage < freezeAtmosphereMinDamage {
		return false
	}

	cleared := p.Damage
	p.Damage = 0
	if !p.Revealed {
		p.Revealed = true
		r.emit(model.EventRevealed, model.VisibilityPublic, nil, model.EventData{Player: p.ID})
	}
	r.emit(model.EventHeal, model.VisibilityPublic, nil, model.EventData{
		Player: p.ID,
		Amount: model.Ptr(cleared),
		Cause:  model.CauseAbility,
		By:     p.ID,
		After:  model.Ptr(0),
	})
	r.engine.logger.Info("freeze atmosphere saved a player",
		zap.String("game_id", r.game.ID),
		zap.String("player_id", p.ID),
	)
	return true
}

// stepDamage 处理伤害帧：施加伤害 → 触发反应能力 → 死亡结算。
//
// 阶段：空串=待结算；stageCounter=反击已询问（致死时反击先于死亡，规则 §四・妖梦）；
// stageApplied=已全部处理，可弹出。
func (r *runner) stepDamage() (frameStatus, error) {
	idx := len(r.game.Stack) - 1
	frame := r.game.Stack[idx]

	switch frame.Stage {
	case stageApplied:
		r.popFrame()
		return frameBusy, nil
	case stageCounter:
		r.pushDeathIfNeeded(frame.Player, frame.By, frame.Cause)
		r.setStage(idx, stageApplied)
		return frameBusy, nil
	}

	if _, err := r.applyDamage(frame.Player, frame.Amount, frame.Cause, frame.By, frame.D4, frame.D6); err != nil {
		return frameWaiting, err
	}
	r.checkForcedReveal()
	r.hookDamageDealt(frame)

	// 受到攻击伤害时先给反应能力机会（妖梦的反击）：致死时它仍然先于死亡处理（规则 §四・妖梦）。
	if frame.Amount > 0 && r.canCounter(frame) {
		if err := r.AskYesNo(frame.Player, content.AbilityYoumuSatelliteSlash, frame.By,
			"受到攻击伤害：是否对攻击者反击？"); err != nil {
			return frameWaiting, err
		}
		r.setStage(idx, stageCounter)
		return frameBusy, nil
	}

	r.pushDeathIfNeeded(frame.Player, frame.By, frame.Cause)
	r.setStage(idx, stageApplied)
	return frameBusy, nil
}

// hookDamageDealt 处理「以攻击造成伤害时」的被动能力：蕾米莉亚「吸血鬼幻想」自回 2 点。
func (r *runner) hookDamageDealt(frame model.Frame) {
	if frame.Cause != model.CauseAttack || frame.By == "" || frame.Amount <= 0 {
		return
	}
	attacker := playerByID(r.game, frame.By)
	if attacker == nil || !attacker.Alive {
		return
	}
	if !r.hasAbility(attacker, content.AbilityRemiliaVampireFantasy) || !r.abilitiesUsable(attacker) {
		return
	}
	attacker.AddUse(content.AbilityRemiliaVampireFantasy)
	if err := r.Heal(attacker.ID, vampireFantasyHeal, model.CauseAbility, attacker.ID); err != nil {
		r.engine.logger.Error("vampire fantasy heal failed",
			zap.String("game_id", r.game.ID),
			zap.String("player_id", attacker.ID),
			zap.Error(err),
		)
	}
}

// canCounter 报告受害者是否可以对攻击者反击（妖梦「待宵反射卫星斩」）。
func (r *runner) canCounter(frame model.Frame) bool {
	if frame.Cause != model.CauseAttack || frame.By == "" {
		return false
	}
	victim := playerByID(r.game, frame.Player)
	if victim == nil || !victim.Alive {
		return false
	}
	attacker := playerByID(r.game, frame.By)
	if attacker == nil || !attacker.Alive {
		return false
	}
	if !r.hasAbility(victim, content.AbilityYoumuSatelliteSlash) || !r.abilitiesUsable(victim) {
		return false
	}
	spec, ok := r.engine.content.AbilitySpec(content.AbilityYoumuSatelliteSlash)
	return ok && r.usageAvailable(victim, content.AbilityYoumuSatelliteSlash, spec)
}

// Heal 为玩家回复伤害（钳制到 0）并记录事件。
//
// 注意事项：对未受伤者使用回复效果不报错，视为「效果已使用但数值不变」（Q3）。
func (r *runner) Heal(target string, amount int, cause, by string) error {
	p := playerByID(r.game, target)
	if p == nil {
		return fmt.Errorf("engine: heal %q: %w", target, ErrIllegalAction)
	}

	p.Damage = rules.Heal(p.Damage, amount)
	r.emit(model.EventHeal, model.VisibilityPublic, nil, model.EventData{
		Player: target,
		Amount: model.Ptr(amount),
		Cause:  cause,
		By:     by,
		After:  model.Ptr(p.Damage),
	})
	return nil
}

// Move 把玩家移动到指定场所格并记录事件（能力驱动的移动）。
//
// 注意事项：掷骰移动的骰目由 move.go 自行记入同一个 move 事件，不走本方法。
func (r *runner) Move(player string, slot int) error {
	p := playerByID(r.game, player)
	if p == nil {
		return fmt.Errorf("engine: move %q: %w", player, ErrIllegalAction)
	}
	if slot < 0 || slot >= len(r.game.Board.Places) {
		return fmt.Errorf("engine: move %q to slot %d: %w", player, slot, ErrIllegalAction)
	}

	from := p.Slot
	p.Slot = slot
	r.emit(model.EventMove, model.VisibilityPublic, nil, model.EventData{
		Player:   player,
		FromSlot: model.Ptr(from),
		ToSlot:   model.Ptr(slot),
	})
	return nil
}

// Reveal 公开玩家的角色卡并记录事件。
func (r *runner) Reveal(player string) error {
	p := playerByID(r.game, player)
	if p == nil {
		return fmt.Errorf("engine: reveal %q: %w", player, ErrIllegalAction)
	}
	if p.Revealed {
		return fmt.Errorf("engine: reveal %q: already revealed: %w", player, ErrIllegalAction)
	}

	p.Revealed = true
	r.emit(model.EventRevealed, model.VisibilityPublic, nil, model.EventData{Player: player})
	return nil
}

// Draw 从卡组抽一张牌交给玩家，并记录公开的 card_drawn 事件。
func (r *runner) Draw(deck model.DeckID, player string) (model.CardRef, error) {
	card, err := r.drawCard(deck)
	if err != nil {
		return model.CardRef{}, err
	}

	ref := model.CardRef{ID: card.ID, Text: card.Text}
	r.emit(model.EventCardDrawn, model.VisibilityPublic, nil, model.EventData{
		Player: player,
		Deck:   deck,
		Card:   &ref,
	})
	return ref, nil
}

// Discard 把卡牌放入对应卡组的弃牌堆。
func (r *runner) Discard(deck model.DeckID, cardID string) {
	d := r.game.Decks[deck]
	if d == nil {
		return
	}
	d.Discard = append(d.Discard, cardID)
}

// GainEquipment 让玩家获得一件装备并记录事件。
//
// 注意事项：装备所有权的转移可能即时达成辉夜「持有 4 种装备」的胜利条件（规则 §二・胜负：
// 达成条件的瞬间游戏结束；DESIGN 4.5 的检查点也覆盖装备转移），因此这里置位胜负检查标记，
// 由调度循环在帧边界消费；这里不直接压帧，以免打乱调用方（场所帧 / 死亡帧）的弹栈顺序。
func (r *runner) GainEquipment(player string, cardID string, by string) error {
	p := playerByID(r.game, player)
	if p == nil {
		return fmt.Errorf("engine: gain equipment %q: %w", player, ErrIllegalAction)
	}

	p.Equipment = append(p.Equipment, cardID)
	r.emit(model.EventEquipmentGained, model.VisibilityPublic, nil, model.EventData{
		Player: player,
		CardID: cardID,
		By:     by,
	})
	r.game.WinCheckNeeded = true
	return nil
}

// LoseEquipment 让玩家失去一件装备并记录事件；未持有该装备时返回 ErrIllegalAction。
func (r *runner) LoseEquipment(player string, cardID string) error {
	p := playerByID(r.game, player)
	if p == nil {
		return fmt.Errorf("engine: lose equipment %q: %w", player, ErrIllegalAction)
	}

	for i, id := range p.Equipment {
		if id == cardID {
			p.Equipment = append(p.Equipment[:i], p.Equipment[i+1:]...)
			r.emit(model.EventEquipmentLost, model.VisibilityPublic, nil, model.EventData{
				Player: player,
				CardID: cardID,
			})
			return nil
		}
	}
	return fmt.Errorf("engine: lose equipment %q: %q not held: %w", player, cardID, ErrIllegalAction)
}

// PushPrompt 挂起一个待处理选择；已有等待中的选择时返回 ErrIllegalAction（同一时刻最多 1 个）。
func (r *runner) PushPrompt(pending *model.Pending) error {
	if pending == nil {
		return fmt.Errorf("engine: push prompt: nil: %w", ErrIllegalAction)
	}
	if r.game.Pending != nil {
		return fmt.Errorf("engine: push prompt %q: %w", pending.ID, ErrIllegalAction)
	}
	r.game.Pending = pending
	return nil
}

// AddExtraTurns 追加额外回合数（幽幽子「開花」）。
func (r *runner) AddExtraTurns(count int) {
	if count > 0 {
		r.game.Turn.ExtraTurns += count
	}
}

// Finish 立即结束对局：求值胜者、写入终局结果并记录 game_over 事件。
func (r *runner) Finish(reason string) error {
	if r.game.Phase == model.PhaseFinished {
		return ErrGameFinished
	}

	outcome, ok := rules.Evaluate(r.game, r.engine.content.Roles, true)
	if !ok {
		outcome = rules.Outcome{Reason: reason}
	}
	if outcome.Reason == "" {
		outcome.Reason = reason
	}

	r.game.Phase = model.PhaseFinished
	r.game.Result = &model.Result{Reason: outcome.Reason, Winners: outcome.Winners}
	r.game.Stack = nil
	r.game.Pending = nil
	r.emit(model.EventGameOver, model.VisibilityPublic, nil, model.EventData{
		Reason:  outcome.Reason,
		Winners: outcome.Winners,
	})
	r.engine.logger.Info("game finished",
		zap.String("game_id", r.game.ID),
		zap.String("reason", outcome.Reason),
		zap.Int("winners", len(outcome.Winners)),
	)
	return nil
}

// drawCard 从卡组取最上方的一张牌。
//
// 卡组耗尽时按规则决定是否补充：默认把弃牌堆洗切组成新卡组（规则 §三・山切れ，
// 歧义 10）；no_deck_refill 开启或弃牌堆也为空时返回 ErrDeckEmpty。
func (r *runner) drawCard(deck model.DeckID) (model.Card, error) {
	d := r.game.Decks[deck]
	if d == nil {
		return model.Card{}, fmt.Errorf("engine: draw %q: unknown deck: %w", deck, ErrIllegalAction)
	}

	if len(d.Cards) == 0 {
		if r.game.Ruleset.NoDeckRefill || len(d.Discard) == 0 {
			return model.Card{}, fmt.Errorf("engine: draw %q: %w", deck, ErrDeckEmpty)
		}
		d.Cards = append([]string(nil), d.Discard...)
		d.Discard = nil
		r.rng.Shuffle(len(d.Cards), func(i, j int) { d.Cards[i], d.Cards[j] = d.Cards[j], d.Cards[i] })
	}

	id := d.Cards[0]
	d.Cards = d.Cards[1:]
	card, ok := r.engine.content.Card(id)
	if !ok {
		return model.Card{}, fmt.Errorf("engine: draw %q: unknown card %q: %w", deck, id, ErrIllegalAction)
	}
	return card, nil
}

// roleHP 返回玩家角色的 HP；角色未登记时返回 0（视为不会因此死亡）。
func (r *runner) roleHP(p *model.Player) int {
	if role, ok := r.engine.content.Role(p.Role); ok {
		return role.HP
	}
	return 0
}

// role 返回玩家角色卡数据；未登记时返回零值与 false。
func (r *runner) role(p *model.Player) (model.Role, bool) {
	return r.engine.content.Role(p.Role)
}

// intOption 构造取值为场所格编号的选项。
func intOption(value int, label string) model.Option {
	return model.Option{Value: model.OptionValue{Int: model.Ptr(value)}, Label: label}
}

// strOption 构造取值为字符串的选项。
func strOption(value, label string) model.Option {
	return model.Option{Value: model.OptionValue{Str: value}, Label: label}
}

// boolOption 构造取值为布尔的选项。
func boolOption(value bool, label string) model.Option {
	return model.Option{Value: model.OptionValue{Bool: model.Ptr(value)}, Label: label}
}

// diceOption 构造「选骰子与点数」的选项。
func diceOption(die string, face int, label string) model.Option {
	return model.Option{Value: model.OptionValue{Dice: &model.DiceChoice{Die: die, Face: face}}, Label: label}
}

// AskYesNo 挂起一个是非询问。
//
// 参数：
//   - owner / abilityID：询问对象与回应后要再次调用的能力。
//   - target string：非空时，回应会以 params["target"] 交回 handler（如小町再攻击的目标）。
//   - text string：面向玩家的提示。
func (r *runner) AskYesNo(owner, abilityID, target, text string) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask %q: pending exists: %w", abilityID, ErrIllegalAction)
	}
	ctx := model.PromptContext{Ability: abilityID}
	if target != "" {
		ctx.Player = target
	}
	pending := r.pushPrompt(model.PromptYesNo, owner, text,
		[]model.Option{boolOption(true, "使用"), boolOption(false, "不使用")}, ctx)
	pending.AllowPass = true
	return nil
}

// AskPlayer 挂起「选择一名玩家」的询问；回应后引擎以 params["target"] 再次调用 handler。
func (r *runner) AskPlayer(owner, abilityID, text string, candidates []string) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask %q: pending exists: %w", abilityID, ErrIllegalAction)
	}

	options := make([]model.Option, 0, len(candidates))
	for _, id := range candidates {
		label := id
		if p := playerByID(r.game, id); p != nil && p.Name != "" {
			label = p.Name
		}
		options = append(options, strOption(id, label))
	}
	r.pushPrompt(model.PromptChoosePlayer, owner, text, options, model.PromptContext{
		Ability:    abilityID,
		Candidates: candidates,
	})
	return nil
}

// AskCardPlayer 挂起卡牌效果的目标询问；回应后由 applyChoosePlayer 交回卡牌 handler。
func (r *runner) AskCardPlayer(owner, cardID, text string, candidates []string) error {
	return r.askCard(model.PromptChoosePlayer, owner, cardID, text, candidates)
}

// AskCardEquipment 挂起卡牌效果的装备询问；回应后由 applyChooseEquipment 交回卡牌 handler。
func (r *runner) AskCardEquipment(owner, cardID, text string, candidates []string) error {
	return r.askCard(model.PromptChooseEquipment, owner, cardID, text, candidates)
}

// askCard 是卡牌询问的公共实现。
//
// 注意事项：上下文只记卡牌 id（Context.Card）；效果发起者就是回答者（pending.Player），
// 因此不占用 PromptContext.Player —— 那个字段在能力询问里表示「目标」。
func (r *runner) askCard(kind model.PromptKind, owner, cardID, text string, candidates []string) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask card %q: pending exists: %w", cardID, ErrIllegalAction)
	}
	if cardID == "" || len(candidates) == 0 {
		return fmt.Errorf("engine: ask card %q: no candidates: %w", cardID, ErrIllegalAction)
	}
	options := make([]model.Option, 0, len(candidates))
	for _, candidate := range candidates {
		options = append(options, strOption(candidate, r.choiceLabel(candidate)))
	}
	r.pushPrompt(kind, owner, text, options, model.PromptContext{
		Card:       &model.CardRef{ID: cardID},
		Handler:    r.handlerID,
		Candidates: candidates,
		Reason:     "card_effect",
	})
	return nil
}

// choiceLabel 为候选 id 生成显示文本：玩家优先取名字，卡牌取卡名，都取不到就用 id 本身。
func (r *runner) choiceLabel(id string) string {
	if player := playerByID(r.game, id); player != nil && player.Name != "" {
		return player.Name
	}
	if card, ok := r.engine.content.Card(id); ok && card.Name != "" {
		return card.Name
	}
	return id
}

// ShowRoleTo 把 player 的角色卡展示给 viewer（南无三）。
//
// 注意事项：只发一条私有事件（含真实角色 id），不改变公开身份状态。
func (r *runner) ShowRoleTo(player, viewer string) error {
	target := playerByID(r.game, player)
	if target == nil {
		return fmt.Errorf("engine: show role: unknown player %q: %w", player, ErrIllegalAction)
	}
	recipients := []string{viewer}
	if viewer != player {
		recipients = append(recipients, player)
	}
	r.emitPrivate(model.EventRevealed, recipients, model.EventData{Player: player, Role: target.Role, By: viewer})
	return nil
}

// GiveKleinjiCard 抽一张命莲寺卡交给 target（法力经典等效果使用）。
func (r *runner) GiveKleinjiCard(giver, target string) error {
	return r.kleinGive(giver, target)
}

// AddUse 记一次能力使用（由 handler 在效果真正生效时调用）。
func (r *runner) AddUse(abilityID string) {
	p := playerByID(r.game, r.useOwner)
	if p == nil {
		return
	}
	p.AddUse(abilityID)
}

// RerollAttack 用给定骰目重算当前攻击的伤害，并对同一批目标结算（早苗「ミラクルフルーツ」）。
func (r *runner) RerollAttack(d4, d6 int) error {
	idx, frame, ok := r.currentAttackFrame()
	if !ok {
		return fmt.Errorf("engine: reroll attack: no attack frame: %w", ErrIllegalAction)
	}
	attacker := playerByID(r.game, frame.Player)
	if attacker == nil {
		return fmt.Errorf("engine: reroll attack: attacker %q: %w", frame.Player, ErrIllegalAction)
	}

	amount := r.attackAmount(attacker, d4, d6)
	r.setDice(idx, d4, d6)
	r.setAmount(idx, amount)
	for _, target := range frame.Targets {
		r.pushFrame(model.Frame{
			Kind:   model.FrameDamage,
			Player: target,
			By:     frame.Player,
			Cause:  model.CauseAttack,
			Amount: amount,
			D4:     d4,
			D6:     d6,
		})
	}
	return nil
}

// AskPlaceCard 挂起「指定一张场所卡」的询问；回应后以 params["slot"] 再次调用 handler。
func (r *runner) AskPlaceCard(owner, abilityID, text string, slots []int) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask %q: pending exists: %w", abilityID, ErrIllegalAction)
	}

	options := make([]model.Option, 0, len(slots))
	for _, slot := range slots {
		options = append(options, intOption(slot, r.game.Board.PlaceAt(slot).Name))
	}
	r.pushPrompt(model.PromptChoosePlaceCard, owner, text, options, model.PromptContext{Ability: abilityID})
	return nil
}

// AskOption 挂起「从给定选项里选一个」的询问；回应后以 params["option"] 再次调用 handler。
//
// 注意事项：target 非空时记入上下文，回应时与选项一起回交 handler——
// 中间夹过一次「选目标」的能力（笑夜 / 鳺）需要它才不会丢掉目标。
func (r *runner) AskOption(owner, abilityID, target, text string, choices []content.AbilityOption) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask %q: pending exists: %w", abilityID, ErrIllegalAction)
	}
	if len(choices) == 0 {
		return fmt.Errorf("engine: ask %q: no options: %w", abilityID, ErrIllegalAction)
	}

	options := make([]model.Option, 0, len(choices))
	for _, choice := range choices {
		options = append(options, strOption(choice.Value, choice.Label))
	}
	r.pushPrompt(model.PromptChooseMode, owner, text, options, model.PromptContext{Ability: abilityID, Player: target})
	return nil
}

// AskDice 挂起「选骰子与点数」的询问；回应后以 params["die"]/["face"] 再次调用 handler。
func (r *runner) AskDice(owner, abilityID string, d4, d6 int) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask %q: pending exists: %w", abilityID, ErrIllegalAction)
	}

	options := make([]model.Option, 0, 10)
	for face := 1; face <= 4; face++ {
		options = append(options, diceOption(model.DieD4, face, fmt.Sprintf("把四面骰改为 %d", face)))
	}
	for face := 1; face <= 6; face++ {
		options = append(options, diceOption(model.DieD6, face, fmt.Sprintf("把六面骰改为 %d", face)))
	}
	r.pushPrompt(model.PromptChooseDice, owner, "选择一颗骰子与目标点数", options,
		model.PromptContext{Ability: abilityID, D4: d4, D6: d6})
	return nil
}

// ModifyAttackDice 改写当前攻击帧的一颗骰子，并按新骰目重算伤害（灵梦「夢想封印」）。
func (r *runner) ModifyAttackDice(die string, face int) error {
	idx, frame, ok := r.currentAttackFrame()
	if !ok {
		return fmt.Errorf("engine: modify dice: no attack frame: %w", ErrIllegalAction)
	}
	attacker := playerByID(r.game, frame.Player)
	if attacker == nil {
		return fmt.Errorf("engine: modify dice: attacker %q: %w", frame.Player, ErrIllegalAction)
	}

	d4, d6 := frame.D4, frame.D6
	switch die {
	case model.DieD4:
		d4 = face
	case model.DieD6:
		d6 = face
	default:
		return fmt.Errorf("engine: modify dice %q: %w", die, ErrIllegalAction)
	}
	r.setDice(idx, d4, d6)
	r.setAmount(idx, r.attackAmount(attacker, d4, d6))
	return nil
}

// GrantRevealPermission 授予「可无视公开限制公开身份」的许可（蕾米莉亚受『サーヴァントフライ』）。
func (r *runner) GrantRevealPermission(player string) {
	p := playerByID(r.game, player)
	if p == nil {
		return
	}
	p.RevealPermission = true
}

// CounterAttack 对目标再进行一次攻击（可越射程：妖梦的反击 / 小町的再攻击）。
func (r *runner) CounterAttack(by, target string) error {
	attacker := playerByID(r.game, by)
	victim := playerByID(r.game, target)
	if attacker == nil || !attacker.Alive || victim == nil || !victim.Alive {
		return fmt.Errorf("engine: counter attack %q to %q: %w", by, target, ErrIllegalAction)
	}

	r.pushFrame(model.Frame{
		Kind:    model.FrameAttack,
		Player:  by,
		Targets: []string{target},
		Mode:    attackModeCounter,
	})
	return nil
}

// attackFrameIndex 返回当前攻击帧的下标；不存在时返回 -1。
func (r *runner) attackFrameIndex() int {
	idx, _, ok := r.currentAttackFrame()
	if !ok {
		return -1
	}
	return idx
}

// currentAttackFrame 返回栈中最近的攻击帧（反击与重掷需要知道当前攻击的目标）。
func (r *runner) currentAttackFrame() (int, model.Frame, bool) {
	for i := len(r.game.Stack) - 1; i >= 0; i-- {
		if r.game.Stack[i].Kind == model.FrameAttack {
			return i, r.game.Stack[i], true
		}
	}
	return -1, model.Frame{}, false
}

// findOption 在 pending 的选项中查找与 value 相同的选项。
//
// 注意事项：model.OptionValue 含指针字段，不能直接用 == 比较（那样比的是地址）；
// 必须逐字段比较取值，否则 JSON 往返后的回应会被误判为 INVALID_OPTION。
func findOption(pending *model.Pending, value model.OptionValue) (model.Option, bool) {
	for _, option := range pending.Options {
		if sameOptionValue(option.Value, value) {
			return option, true
		}
	}
	return model.Option{}, false
}

// sameOptionValue 比较两个选项取值是否相等。
func sameOptionValue(a, b model.OptionValue) bool {
	switch {
	case a.Int != nil || b.Int != nil:
		return a.Int != nil && b.Int != nil && *a.Int == *b.Int
	case a.Bool != nil || b.Bool != nil:
		return a.Bool != nil && b.Bool != nil && *a.Bool == *b.Bool
	case a.Dice != nil || b.Dice != nil:
		return a.Dice != nil && b.Dice != nil && *a.Dice == *b.Dice
	default:
		return a.Str == b.Str
	}
}
