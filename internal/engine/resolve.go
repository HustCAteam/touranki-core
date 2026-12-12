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
	stageSanae          = "sanae"            // 攻击帧：待询问早苗是否以回复替代攻击
	stageSanaeAsk       = "sanae_ask"
	stageVampire        = "vampire" // 攻击帧：蕾米莉亚在本次攻击造成伤害后回复
	stageKomachi        = "komachi" // 攻击帧：待考虑小町的再攻击
	stageKomachiAsk     = "komachi_ask"
	stageReimu          = "reimu" // 攻击帧：待考虑灵梦改骰
	stageReimuAsk       = "reimu_ask"
	stageDeal           = "deal" // 攻击帧：把伤害落到目标
)

// 能力效果引用的数值与标记。
const (
	freezeAtmosphereMinDamage = 9              // 琪露诺「冻符」的发动阈值
	vampireFantasyHeal        = 2              // 蕾米莉亚「吸血鬼幻想」的回复量
	attackModeCounter         = "counter"      // 小町的再次攻击：保留装备效果
	attackModeBareCounter     = "bare_counter" // 妖梦的反击：不使用装备效果
	attackModeSanaeHeal       = "sanae_heal"   // 早苗以回复替代普通攻击
	attackModeEquipmentAll    = "equipment_all"
)

// maxRunSteps 是调度循环的保险丝，防止帧逻辑写错时死循环；正常对局远达不到。
const maxRunSteps = 100000

type mirroredEffect struct {
	kind   string
	amount int
	by     string
	cause  string
	player string
}

// runner 是一次 Do 调用的执行上下文：持有引擎、对局与本次操作的随机源。
//
// 注意事项：runner 实现 content.Effects，供能力与卡牌 handler 调用（G-3 / D-5）。
type runner struct {
	engine *Engine
	game   *model.Game
	rng    interface {
		rng.Source
		Dice4() int
		Dice6() int
		Shuffle(int, func(int, int))
	}
	steps int

	// useOwner 是当前正在执行的能力拥有者：handler 调用 AddUse 时用记次。
	useOwner      string
	abilityParams map[string]string

	// handlerID / cardID / cardParams 保存当前卡牌 handler 的续接上下文。
	// handler 挂起多步选择时，这些值会复制到 Pending；下一次请求由 Pending 恢复。
	handlerID      string
	cardID         string
	cardOwner      string
	cardParams     map[string]string
	mirror         *mirroredEffect
	bypassEirin    bool
	suppressMirror bool
}

// newRunner 构造一次操作的执行上下文。
func (e *Engine) newRunner(g *model.Game) *runner {
	return &runner{engine: e, game: g}
}

// run 推进结算栈，直到等待玩家输入或全部结算完毕（docs/READING.md 的调度循环）。
//
// 终止条件：① 出现 Pending（等待 respond）；② 某帧声明等待玩家动作；③ 结算栈已空。
// 动作或回答本身也可能置位 WinCheckNeeded，因此首次推进前也检查一次。
func (r *runner) run() error {
	for r.game.Pending == nil {
		if r.game.WinCheckNeeded && !r.settlingDamage() {
			r.game.WinCheckNeeded = false
			r.pushFrame(model.Frame{Kind: model.FrameWinCheck})
		}
		if len(r.game.Stack) == 0 {
			return nil
		}
		r.steps++
		if r.steps > maxRunSteps {
			return fmt.Errorf("engine: resolve: too many frames: %w", ErrIllegalAction)
		}
		status, err := r.stepTop()
		if err != nil {
			return err
		}
		if status == frameWaiting && !r.game.WinCheckNeeded {
			return nil
		}
	}
	return nil
}

// 连锁反击也属于原攻击。最外层吸血完成后、进入小町可选窗口前才检查胜负。
func (r *runner) settlingDamage() bool {
	for i := len(r.game.Stack) - 1; i >= 0; i-- {
		frame := &r.game.Stack[i]
		switch frame.Kind {
		case model.FrameDamage, model.FrameDeath:
			return true
		case model.FrameAttack:
			if frame.Stage != stageKomachi && frame.Stage != stageKomachiAsk && frame.Stage != stageApplied {
				return true
			}
		}
	}
	return false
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

// setDice 设置第 i 帧记录的攻击骰目（初次掷骰与灵梦改骰都会写入）。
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
// 注意事项：事件的 seq 取当前状态版本号——同一次操作产生的事件共享该版本号（docs/engine.md）。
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
// prompt_id 由 Game.PromptSeq 单调生成 pr-<N>，禁止随机（docs/READING.md）。
func (r *runner) pushPrompt(kind model.PromptKind, player, text string, options []model.Option, ctx model.PromptContext) *model.Pending {
	switch ctx.Ability {
	case content.AbilitySakuyaEternalMeek:
		ctx.Effect = r.abilityParams["option"]
	case content.AbilityReimuDreamSeal, content.AbilitySanaeMiracleFruit, content.AbilityKomachiHiganRetour:
		if _, frame, ok := r.currentAttackFrame(); ok && frame.Player == player {
			ctx.Targets = frame.Targets
			ctx.AttackAll = frame.Mode == attackModeEquipmentAll
			ctx.D4, ctx.D6, ctx.Amount = frame.D4, frame.D6, frame.Amount
		}
	}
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

// applyDamage 施加伤害并记录事件，返回实际造成的伤害；不压入死亡帧。
func (r *runner) applyDamage(target string, amount int, cause, by string, d4, d6 int) (int, error) {
	p := playerByID(r.game, target)
	if p == nil {
		return 0, fmt.Errorf("engine: damage %q: %w", target, ErrIllegalAction)
	}
	amount = r.effectiveDamage(p, amount, cause)

	p.Damage += amount
	data := model.EventData{
		Player: target,
		Amount: new(amount),
		Cause:  cause,
		By:     by,
		After:  new(p.Damage),
		D4:     d4,
		D6:     d6,
	}
	if d4 > 0 && d6 > 0 {
		data.Sum = d4 + d6
	}
	r.emit(model.EventDamage, model.VisibilityPublic, nil, data)
	r.recordEirinMirror("damage", target, amount, by, cause)
	if cause == model.CauseAttack && amount > 0 && target != by {
		r.markAttackDamage(by)
	}
	r.checkForcedReveal()
	return amount, nil
}

// effectiveDamage 应用攻击减伤与按卡组免疫；返回最终记录到伤害值上的点数。
func (r *runner) effectiveDamage(target *model.Player, amount int, cause string) int {
	if amount < 0 {
		amount = 0
	}
	if r.eirinImmune(target, cause) {
		return 0
	}
	if cause == model.CausePlace && target.HasEquipment(model.CardFrogSnakeOrnament) {
		return 0
	}
	if cause == model.CauseAttack {
		return rules.AttackTaken(amount, r.engine.content.EquipmentDamageTaken(target), target.AttackImmuneUntilMove)
	}
	if cause == model.CauseCard && target.HasEquipment(model.CardOfferingBox) {
		if card, ok := r.engine.content.Card(r.cardID); ok && card.Deck == model.DeckMoriya {
			return 0
		}
	}
	return amount
}

func (r *runner) Dying(p *model.Player) bool {
	hp := r.roleHP(p)
	return hp > 0 && p.Damage >= hp
}

// pushDeathIfNeeded 在伤害达到角色 HP 时压入死亡帧。
func (r *runner) pushDeathIfNeeded(target, by, cause string) {
	p := playerByID(r.game, target)
	if p != nil && p.Alive && r.Dying(p) {
		r.pushFrame(model.Frame{Kind: model.FrameDeath, Player: target, By: by, Cause: cause})
	}
}

// stepDamage 处理伤害帧：施加伤害 → 触发反应能力 → 死亡结算。
//
// 阶段：空串=待结算；stageCounter=非致死攻击的反击已询问；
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

	// 群攻的自伤也预先入栈，先前目标的反击可能已使攻击者退场。
	if victim := playerByID(r.game, frame.Player); victim != nil && !victim.Alive {
		r.popFrame()
		return frameBusy, nil
	}

	dealt, err := r.applyDamage(frame.Player, frame.Amount, frame.Cause, frame.By, frame.D4, frame.D6)
	if err != nil {
		return frameWaiting, err
	}

	// 妖梦只有在实际受到攻击伤害且未进入濒死状态时才能反击。
	if dealt > 0 && r.canCounter(frame) {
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

// markAttackDamage 每个实际受伤的其他目标在所属攻击帧上计一次。
func (r *runner) markAttackDamage(attacker string) {
	for i := len(r.game.Stack) - 1; i >= 0; i-- {
		frame := &r.game.Stack[i]
		if frame.Kind == model.FrameAttack && frame.Player == attacker {
			frame.DamagedTargets++
			return
		}
	}
}

// applyVampireFantasy 等全部目标、反击与死亡处理完毕，按命中人数一次回复。
func (r *runner) applyVampireFantasy(frame model.Frame) error {
	if frame.DamagedTargets == 0 {
		return nil
	}
	attacker := playerByID(r.game, frame.Player)
	if !r.abilitiesUsable(attacker) || !r.hasAbility(attacker, content.AbilityRemiliaVampireFantasy) {
		return nil
	}
	return r.Heal(attacker.ID, vampireFantasyHeal*frame.DamagedTargets, model.CauseAbility, attacker.ID)
}

// canCounter 报告受害者是否可以对攻击者反击（妖梦「待宵反射卫星斩」）。
func (r *runner) canCounter(frame model.Frame) bool {
	if frame.Cause != model.CauseAttack || frame.By == "" || frame.By == frame.Player {
		return false
	}
	victim := playerByID(r.game, frame.Player)
	if victim == nil || !victim.Alive {
		return false
	}
	if r.Dying(victim) {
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
	if r.eirinImmune(p, cause) {
		amount = 0
	}

	p.Damage = rules.Heal(p.Damage, amount)
	r.emit(model.EventHeal, model.VisibilityPublic, nil, model.EventData{
		Player: target,
		Amount: new(amount),
		Cause:  cause,
		By:     by,
		After:  new(p.Damage),
	})
	r.recordEirinMirror("heal", target, amount, by, cause)
	r.checkForcedReveal()
	return nil
}

// SetDamage 把目标伤害值调整到指定值，并保留“同一效果”的语义供永琳复制。
func (r *runner) SetDamage(target string, value int, cause, by string) error {
	p := playerByID(r.game, target)
	if p == nil {
		return fmt.Errorf("engine: set damage %q: %w", target, ErrIllegalAction)
	}
	if value < 0 {
		value = 0
	}
	if r.eirinImmune(p, cause) {
		return nil
	}

	increased := value >= p.Damage
	oldSuppress := r.suppressMirror
	r.suppressMirror = true
	var err error
	if increased {
		_, err = r.applyDamage(target, value-p.Damage, cause, by, 0, 0)
	} else {
		err = r.Heal(target, p.Damage-value, cause, by)
	}
	r.suppressMirror = oldSuppress
	if err == nil {
		r.recordEirinMirror("set_damage", target, value, by, cause)
		if increased {
			r.pushDeathIfNeeded(target, by, cause)
		}
	}
	return err
}

// ResetDamage 把目标伤害值重置为 0，并保留复制造成的“重置”语义。
func (r *runner) ResetDamage(target string, cause, by string) error {
	player := playerByID(r.game, target)
	if player == nil {
		return fmt.Errorf("engine: reset damage %q: %w", target, ErrIllegalAction)
	}
	if r.eirinImmune(player, cause) {
		return nil
	}
	oldSuppress := r.suppressMirror
	r.suppressMirror = true
	err := r.Heal(target, player.Damage, cause, by)
	r.suppressMirror = oldSuppress
	if err == nil {
		r.recordEirinMirror("reset_damage", target, 0, by, cause)
	}
	return err
}

// GrantAttackImmunity 授予「三月精的隐蔽处」状态。
func (r *runner) GrantAttackImmunity(player string) {
	if p := playerByID(r.game, player); p != nil && !r.eirinImmune(p, model.CauseCard) {
		p.AttackImmuneUntilMove = true
		r.recordEirinMirror("attack_immunity", player, 0, "", model.CauseCard)
	}
}

// ImmuneToCurrentCard 报告玩家是否因永琳「Rising Game」不受当前博丽神社卡影响。
func (r *runner) ImmuneToCurrentCard(player string) bool {
	return r.eirinImmune(playerByID(r.game, player), model.CauseCard)
}

func (r *runner) eirinEffectSource(cause string) bool {
	if r.bypassEirin {
		return false
	}
	if cause == model.CausePlace {
		return true
	}
	if cause != model.CauseCard || r.cardID == "" {
		return false
	}
	card, ok := r.engine.content.Card(r.cardID)
	return ok && card.Deck == model.DeckHakurei
}

func (r *runner) eirinImmune(player *model.Player, cause string) bool {
	return player != nil &&
		player.Role == model.RoleEirin &&
		r.hasAbility(player, content.AbilityEirinRisingGame) &&
		r.abilitiesUsable(player) &&
		r.eirinEffectSource(cause)
}

func (r *runner) recordEirinMirror(kind, player string, amount int, by, cause string) {
	if r.suppressMirror || r.mirror != nil || amount < 0 || !r.eirinEffectSource(cause) {
		return
	}
	if kind != "attack_immunity" && kind != "reset_damage" && amount == 0 {
		return
	}
	p := playerByID(r.game, player)
	if p == nil || (p.Role == model.RoleEirin && r.abilitiesUsable(p)) {
		return
	}
	r.mirror = &mirroredEffect{kind: kind, amount: amount, by: by, cause: cause, player: player}
}

func (r *runner) offerEirinMirror() {
	effect := r.mirror
	r.mirror = nil
	if effect == nil || r.game.Pending != nil {
		return
	}
	var eirin *model.Player
	for _, player := range r.game.Players {
		if player.Alive &&
			player.Role == model.RoleEirin &&
			r.hasAbility(player, content.AbilityEirinRisingGame) &&
			r.abilitiesUsable(player) {
			eirin = player
			break
		}
	}
	if eirin == nil || eirin.ID == effect.player {
		return
	}

	ctx := model.PromptContext{
		Ability: content.AbilityEirinRisingGame,
		Player:  effect.player,
		Amount:  effect.amount,
		By:      effect.by,
		Effect:  effect.kind,
		Reason:  "eirin_mirror",
	}
	if r.cardID != "" {
		ctx.Card = &model.CardRef{ID: r.cardID}
		ctx.Owner = r.cardOwner
	}
	r.pushPrompt(model.PromptYesNo, eirin.ID, "是否受到相同的效果？",
		[]model.Option{boolOption(true, "受到相同效果"), boolOption(false, "不使用")},
		ctx)
}

func (r *runner) applyEirinMirror(pending *model.Pending, option model.Option) error {
	if option.Value.Bool == nil || !*option.Value.Bool {
		return nil
	}

	oldCardID, oldBypass := r.cardID, r.bypassEirin
	if pending.Context.Card != nil {
		r.cardID = pending.Context.Card.ID
	}
	r.bypassEirin = true
	defer func() {
		r.cardID = oldCardID
		r.bypassEirin = oldBypass
	}()
	cause := model.CausePlace
	if pending.Context.Card != nil {
		cause = model.CauseCard
	}

	switch pending.Context.Effect {
	case "damage":
		return r.Damage(pending.Player, pending.Context.Amount, cause, pending.Context.By)
	case "heal":
		return r.Heal(pending.Player, pending.Context.Amount, cause, pending.Context.By)
	case "set_damage":
		return r.SetDamage(pending.Player, pending.Context.Amount, cause, pending.Context.By)
	case "reset_damage":
		return r.ResetDamage(pending.Player, cause, pending.Context.By)
	case "attack_immunity":
		r.GrantAttackImmunity(pending.Player)
		return nil
	case "extra_turn":
		r.queueExtraTurns(pending.Player, pending.Context.Amount)
		return nil
	default:
		return fmt.Errorf("engine: unknown mirrored effect %q: %w", pending.Context.Effect, ErrIllegalAction)
	}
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
		FromSlot: new(from),
		ToSlot:   new(slot),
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
// 达成条件的瞬间游戏结束；docs/READING.md 的检查点也覆盖装备转移），因此这里置位胜负检查标记，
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

// AddExtraTurns 为当前玩家追加额外回合；博丽神社卡造成的追加回合也可被永琳复制。
func (r *runner) AddExtraTurns(count int) {
	if count <= 0 {
		return
	}
	r.game.Turn.ExtraTurns += count
	if r.eirinEffectSource(model.CauseCard) {
		player := r.cardOwner
		if player == "" {
			player = r.game.Turn.Player
		}
		r.recordEirinMirror("extra_turn", player, count, player, model.CauseCard)
	}
}

func (r *runner) queueExtraTurns(player string, count int) {
	for range count {
		r.game.Turn.ExtraTurnQueue = append(r.game.Turn.ExtraTurnQueue, player)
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
		d.Cards = d.Discard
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
	return model.Option{Value: model.OptionValue{Int: new(value)}, Label: label}
}

// strOption 构造取值为字符串的选项。
func strOption(value, label string) model.Option {
	return model.Option{Value: model.OptionValue{Str: value}, Label: label}
}

// boolOption 构造取值为布尔的选项。
func boolOption(value bool, label string) model.Option {
	return model.Option{Value: model.OptionValue{Bool: new(value)}, Label: label}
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
	ctx := model.PromptContext{
		Ability: abilityID,
		Params:  cloneStringMap(r.abilityParams),
	}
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
		Params:     cloneStringMap(r.abilityParams),
		Candidates: candidates,
	})
	return nil
}

// AskEquipment 挂起能力的装备选择。
func (r *runner) AskEquipment(owner, abilityID, text string, candidates []string) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask %q: pending exists: %w", abilityID, ErrIllegalAction)
	}
	if len(candidates) == 0 {
		return fmt.Errorf("engine: ask %q: no equipment: %w", abilityID, ErrIllegalAction)
	}
	options := make([]model.Option, 0, len(candidates))
	for _, cardID := range candidates {
		options = append(options, strOption(cardID, r.choiceLabel(cardID)))
	}
	r.pushPrompt(model.PromptChooseEquipment, owner, text, options, model.PromptContext{
		Ability:    abilityID,
		Params:     cloneStringMap(r.abilityParams),
		Candidates: candidates,
	})
	return nil
}

// AskCardPlayer 挂起卡牌效果的目标询问。
func (r *runner) AskCardPlayer(answerer, cardID, text string, candidates []string) error {
	return r.askCard(model.PromptChoosePlayer, answerer, cardID, text, candidates)
}

// AskCardEquipment 挂起卡牌效果的装备询问。
func (r *runner) AskCardEquipment(answerer, cardID, text string, candidates []string) error {
	return r.askCard(model.PromptChooseEquipment, answerer, cardID, text, candidates)
}

// AskCardYesNo 挂起卡牌可选效果的确认询问。
func (r *runner) AskCardYesNo(answerer, cardID, text string) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask card %q: pending exists: %w", cardID, ErrIllegalAction)
	}
	r.pushPrompt(model.PromptYesNo, answerer, text,
		[]model.Option{boolOption(true, "使用"), boolOption(false, "不使用")},
		model.PromptContext{
			Card:    &model.CardRef{ID: cardID},
			Owner:   r.cardOwner,
			Handler: r.handlerID,
			Params:  cloneStringMap(r.cardParams),
			Reason:  "card_effect",
		})
	return nil
}

// AskCardRollDice 挂起不可跳过的卡牌掷骰询问；这里只等待，不消耗随机数。
func (r *runner) AskCardRollDice(owner, cardID, text string) error {
	if r.game.Pending != nil {
		return fmt.Errorf("engine: ask card %q: pending exists: %w", cardID, ErrIllegalAction)
	}
	r.pushPrompt(model.PromptRollDice, owner, text,
		[]model.Option{boolOption(true, "掷骰")},
		model.PromptContext{
			Card:    &model.CardRef{ID: cardID},
			Owner:   r.cardOwner,
			Handler: r.handlerID,
			Params:  cloneStringMap(r.cardParams),
			Reason:  "card_effect",
		})
	return nil
}

// AskCardDiscard 只保留待舍弃的牌，不再携带能重入 handler 的选择参数。
func (r *runner) AskCardDiscard(owner, cardID, reason string) error {
	card, ok := r.engine.content.Card(cardID)
	if !ok || r.game.Pending != nil {
		return fmt.Errorf("engine: discard card %q: %w", cardID, ErrIllegalAction)
	}
	r.pushPrompt(model.PromptDiscardCard, owner, reason,
		[]model.Option{strOption("discard", "弃牌")},
		model.PromptContext{Card: &model.CardRef{ID: card.ID, Text: card.Text}})
	return nil
}

// askCard 是卡牌玩家 / 装备询问的公共实现。
func (r *runner) askCard(kind model.PromptKind, answerer, cardID, text string, candidates []string) error {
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
	r.pushPrompt(kind, answerer, text, options, model.PromptContext{
		Card:       &model.CardRef{ID: cardID},
		Owner:      r.cardOwner,
		Handler:    r.handlerID,
		Params:     cloneStringMap(r.cardParams),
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
	r.emitPrivate(model.EventRevealed, []string{viewer}, model.EventData{Player: player, Role: target.Role, By: viewer})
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

// AddProgress 累加当前能力拥有者的跨回合进度。
func (r *runner) AddProgress(abilityID string, amount int) {
	if p := playerByID(r.game, r.useOwner); p != nil {
		p.AddProgress(abilityID, amount)
	}
}

// HealAttackDamage 用当前攻击的最终伤害值回复目标，并把该攻击标记为被早苗的能力替代。
func (r *runner) HealAttackDamage(target string) error {
	idx, frame, ok := r.currentAttackFrame()
	if !ok || frame.Player != r.useOwner {
		return fmt.Errorf("engine: heal attack damage: no owned attack frame: %w", ErrIllegalAction)
	}
	player := playerByID(r.game, target)
	if player == nil || !player.Alive {
		return fmt.Errorf("engine: heal attack damage target %q: %w", target, ErrIllegalAction)
	}
	r.game.Stack[idx].Mode = attackModeSanaeHeal
	return r.Heal(target, frame.Amount, model.CauseAbility, frame.Player)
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
	r.pushPrompt(model.PromptChoosePlaceCard, owner, text, options, model.PromptContext{
		Ability: abilityID,
		Params:  cloneStringMap(r.abilityParams),
	})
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
	r.pushPrompt(model.PromptChooseMode, owner, text, options, model.PromptContext{
		Ability: abilityID,
		Player:  target,
		Params:  cloneStringMap(r.abilityParams),
	})
	return nil
}

// AskPostRollOption 把已公开的真实骰目与后续选择绑定。
func (r *runner) AskPostRollOption(owner, abilityID string, d4, d6 int, text string, choices []content.AbilityOption) error {
	if err := r.AskOption(owner, abilityID, "", text, choices); err != nil {
		return err
	}
	ctx := &r.game.Pending.Context
	ctx.Reason, ctx.D4, ctx.D6 = postRoll, d4, d6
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
	if d6 > 0 {
		for face := 1; face <= 6; face++ {
			options = append(options, diceOption(model.DieD6, face, fmt.Sprintf("把六面骰改为 %d", face)))
		}
	}
	pending := r.pushPrompt(model.PromptChooseDice, owner, "选择一颗骰子与目标点数", options,
		model.PromptContext{
			Ability: abilityID,
			Params:  cloneStringMap(r.abilityParams),
			D4:      d4,
			D6:      d6,
		})
	pending.AllowPass = true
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
	r.setAmount(idx, r.attackAmount(attacker, d4, d6, frame.Mode != attackModeBareCounter))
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

// CounterAttack 对目标再进行一次可越射程、保留装备效果的攻击。
func (r *runner) CounterAttack(by, target string) error {
	return r.pushCounterAttack(by, target, attackModeCounter)
}

// CounterAttackBare 对目标再进行一次可越射程、禁用攻击者装备效果的攻击。
func (r *runner) CounterAttackBare(by, target string) error {
	return r.pushCounterAttack(by, target, attackModeBareCounter)
}

func (r *runner) pushCounterAttack(by, target, mode string) error {
	attacker := playerByID(r.game, by)
	victim := playerByID(r.game, target)
	if attacker == nil || !attacker.Alive || victim == nil || !victim.Alive {
		return fmt.Errorf("engine: counter attack %q to %q: %w", by, target, ErrIllegalAction)
	}

	r.pushFrame(model.Frame{
		Kind:    model.FrameAttack,
		Player:  by,
		Targets: []string{target},
		Mode:    mode,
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
