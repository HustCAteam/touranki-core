package content

import "touranki-core/internal/model"

// Effects 是能力与卡牌 handler 可以调用的引擎效果 API。
//
// 端口声明在 content 侧的原因：handler 只依赖本接口，引擎的结算上下文实现它即可，
// 从而保证 content 不 import engine（D-2 / docs/READING.md 的依赖方向）。
//
// 注意事项（D-5 / G-3）：handler 只能通过本接口改变世界，不得直接读写 *model.Game 的字段，
// 也不得自行掷骰；所有状态变更都会经过引擎的同一条结算流水线。
type Effects interface {
	// Game 返回只读的对局状态；handler 不得修改其内容。
	Game() *model.Game
	// Player 返回玩家 id 对应的玩家；不存在时返回 nil。
	Player(id string) *model.Player
	// RollDice 掷四面骰与六面骰，返回两颗骰子的骰目。
	RollDice() (d4, d6 int)
	// RollFace 掷一颗按骰目取值的效果骰（火鸟与魔理沙用 d4、咲夜与魔理沙用 d6 等）。
	RollFace(faces int) int
	// Emit 追加一条公开事件，seq 由引擎分配。
	Emit(eventType model.EventType, data model.EventData)
	// EmitPrivate 追加一条只对 to 中玩家可见的事件。
	EmitPrivate(eventType model.EventType, to []string, data model.EventData)
	// Damage 对目标造成伤害，并完成随之而来的死亡与胜负结算。
	Damage(target string, amount int, cause string, by string) error
	// DamageWithDice 与 Damage 相同，但把来源骰目记入事件（R-3：魔理沙 / 笑夜 / 空等能力伤害）。
	DamageWithDice(target string, amount int, cause string, by string, d4, d6 int) error
	// Dying 报告玩家的伤害是否已达退场阈值，此时应先结算濒死反应。
	Dying(player *model.Player) bool
	// Heal 为玩家回复伤害（钳制到 0）。
	Heal(target string, amount int, cause string, by string) error
	// SetDamage 把目标伤害值调整到指定数值。
	SetDamage(target string, value int, cause string, by string) error
	// ResetDamage 把目标伤害值重置为 0。
	ResetDamage(target string, cause string, by string) error
	// GrantAttackImmunity 使玩家免疫攻击伤害，直到其下一次移动开始。
	GrantAttackImmunity(player string)
	// ImmuneToCurrentCard 报告目标是否不受当前正在结算的卡牌影响。
	ImmuneToCurrentCard(player string) bool
	// Move 把玩家移动到指定场所格。
	Move(player string, slot int) error
	// CanReveal 检查主动公开的限制；强制公开不受此门槛影响。
	CanReveal(player string) bool
	// Reveal 公开玩家的角色卡。
	Reveal(player string) error
	// Draw 从卡组抽一张牌交给玩家，返回抽到的卡牌引用；卡组耗尽时按规则决定是否补充。
	Draw(deck model.DeckID, player string) (model.CardRef, error)
	// GainEquipment 让玩家获得一件装备；by 是装备的来源玩家 id（转移类效果填发起者，
	// 抽卡 / 战利品等没有来源时填空）。实现只发一条 equipment_gained 事件。
	GainEquipment(player string, cardID string, by string) error
	// LoseEquipment 让玩家失去一件装备。
	LoseEquipment(player string, cardID string) error
	// PushPrompt 挂起一个待处理选择；同一时刻最多一个。
	PushPrompt(pending *model.Pending) error
	// AskYesNo 挂起一个是非询问；回应为 true 时引擎会再次调用同一能力的 handler，
	// 并在 target 非空时以 params["target"] 交回目标。
	AskYesNo(owner, abilityID, target, text string) error
	// AskPlayer 挂起「选择一名玩家」的询问；回应后以 params["target"] 再次调用 handler。
	AskPlayer(owner, abilityID, text string, candidates []string) error
	// AskEquipment 挂起能力的装备选择；回应后以 params["card"] 回到同一 handler。
	AskEquipment(owner, abilityID, text string, candidates []string) error
	// AskCardPlayer / AskCardEquipment / AskCardYesNo 挂起卡牌效果选择；引擎保留已收集
	// 参数，回应后以 params["target"] / ["card"] / ["confirm"] 回到同一 handler。
	AskCardPlayer(owner, cardID, text string, candidates []string) error
	AskCardEquipment(owner, cardID, text string, candidates []string) error
	AskCardYesNo(owner, cardID, text string) error
	// AskCardRollDice 挂起必须由持有者确认的掷骰询问；回应 true 后以 params["roll"]=true 续接。
	AskCardRollDice(owner, cardID, text string) error
	// AskCardDiscard 告知抽卡者本次神社卡未生效的原因，等其确认后由场所帧收尾。
	AskCardDiscard(owner, cardID, reason string) error
	// AskPlaceCard 挂起「指定一张场所卡」的询问；回应后以 params["slot"] 再次调用 handler。
	AskPlaceCard(owner, abilityID, text string, slots []int) error
	// AskOption 挂起「从给定选项里选一个」的询问；回应后以 params["option"]（与之前选定的 target）再次调用 handler。
	AskOption(owner, abilityID, target, text string, options []AbilityOption) error
	// AskPostRollOption 把已掷骰目保存在询问上下文；玩家只决定是否结算。
	AskPostRollOption(owner, abilityID string, d4, d6 int, text string, options []AbilityOption) error
	// AskDice 挂起「选骰子与点数」的询问；回应后以 params["die"]/["face"] 再次调用 handler。
	AskDice(owner, abilityID string, d4, d6 int) error
	// ModifyAttackDice 改写当前攻击帧的一颗骰子并按新骰目重算伤害（灵梦「夢想封印」）。
	ModifyAttackDice(die string, face int) error
	// GrantRevealPermission 授予「可无视公开限制公开身份」的许可（蕾米莉亚受『サーヴァントフライ』）。
	GrantRevealPermission(player string)
	// ShowRoleTo 把 player 的角色卡展示给 viewer（南无三：交给递卡者）。
	//
	// 注意事项：这是一次性的私有告知，不改变公开身份状态（Player.Revealed 不变）。
	ShowRoleTo(player, viewer string) error
	// KleinInstruction 按本局角色表和双方当前状态判定命莲寺卡的指示。
	KleinInstruction(effect *model.KleinEffect, giver, receiver string) KleinInstruction
	// GiveKleinjiCard 抽一张命莲寺卡交给 target（命莲寺卡流程：抽卡者看到卡面，收卡者宣言）。
	GiveKleinjiCard(giver, target string) error
	// AddUse 记一次能力使用（handler 在真正生效时调用；次数限制由引擎预先校验）。
	AddUse(abilityID string)
	// AddProgress 累加能力的跨回合进度。
	AddProgress(abilityID string, amount int)
	// HealAttackDamage 以当前攻击伤害值回复目标，并取消该次普通攻击。
	HealAttackDamage(target string) error
	// CounterAttack 对目标再进行一次可越射程的攻击。
	CounterAttack(by, target string) error
	// CounterAttackBare 对目标再进行一次不使用装备效果的可越射程攻击。
	CounterAttackBare(by, target string) error
	// AddExtraTurns 追加额外回合数（幽幽子「開花」）。
	AddExtraTurns(count int)
	// Finish 立即以给定原因结束对局。
	Finish(reason string) error
}

// AbilityOption 是能力自己的选择项（值 + 显示文本），用于 AskOption。
type AbilityOption struct {
	Value string
	Label string
}

// AbilityUsage 是能力的使用次数约束（规则 §四：标注「（1 次）」的只用一次，未标注的不限次数）。
type AbilityUsage string

// 使用次数取值。
const (
	UsageOnce      AbilityUsage = "once"      // 整局一次
	UsagePerTurn   AbilityUsage = "per_turn"  // 每个自己的回合一次（回合开始时重置计数）
	UsageUnlimited AbilityUsage = "unlimited" // 不限次数
)

// AbilitySpec 是一条能力登记信息：次数约束、触发时机与处理函数。//
// 成员：
//   - Usage：使用次数约束。
//   - TurnStart：是否在自己回合开始时逐个询问（主动能力）。
//   - Passive：被动能力（自动生效），没有可发动的 handler。
//   - Handler：主动 / 反应型能力的处理函数。
//   - Available：可选的附加可用性条件（回合开始询问前检查，如帕露西的「伤害不是最低」）。
type AbilitySpec struct {
	Usage     AbilityUsage
	TurnStart bool
	OwnTurn   bool
	Passive   bool
	Handler   AbilityHandler
	Available func(game *model.Game, owner string) bool
}

// AbilityHandler 处理一次特殊能力的发动。
//
// 参数：
//   - effects Effects：引擎效果 API。
//   - owner string：能力拥有者（发动者）的玩家 id。
//   - params map[string]string：本次发动的参数；需要选择对象的能力先得到空参数，
//     由 handler 通过 effects.AskPlayer 挂起选择，回应后引擎以 params["target"] 再次调用同一个 handler。
//
// 返回值：参数不合法、时机不符或次数用尽时返回错误，由引擎映射为协议错误码。
type AbilityHandler func(effects Effects, owner string, params map[string]string) error

// CardHandler 处理一张一次性卡或装备的主动效果。params 保存多步选择结果：
// target（玩家）、card（装备）、confirm（可选效果确认）、roll（必须掷骰确认）。
type CardHandler func(effects Effects, card model.Card, owner string, params map[string]string) error
