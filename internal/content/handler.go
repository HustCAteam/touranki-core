package content

import "touranki-core/internal/model"

// Effects 是能力与卡牌 handler 可以调用的引擎效果 API。
//
// 端口声明在 content 侧的原因：handler 只依赖本接口，引擎的结算上下文实现它即可，
// 从而保证 content 不 import engine（D-2 / DESIGN §2 的依赖方向）。
//
// 注意事项（D-5 / G-3）：handler 只能通过本接口改变世界，不得直接读写 *model.Game 的字段，
// 也不得自行掷骰；所有状态变更都会经过引擎的同一条结算流水线。
// Phase 7 会按能力实现的需要继续补充方法。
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
	// Heal 为玩家回复伤害（钳制到 0）。
	Heal(target string, amount int, cause string, by string) error
	// Move 把玩家移动到指定场所格。
	Move(player string, slot int) error
	// Reveal 公开玩家的角色卡。
	Reveal(player string) error
	// Draw 从卡组抽一张牌交给玩家，返回抽到的卡牌引用；卡组耗尽时按规则决定是否补充。
	Draw(deck model.DeckID, player string) (model.CardRef, error)
	// GainEquipment 让玩家获得一件装备。
	GainEquipment(player string, cardID string) error
	// LoseEquipment 让玩家失去一件装备。
	LoseEquipment(player string, cardID string) error
	// PushPrompt 挂起一个待处理选择；同一时刻最多一个。
	PushPrompt(pending *model.Pending) error
	// AddExtraTurns 追加额外回合数（幽幽子「開花」）。
	AddExtraTurns(count int)
	// Finish 立即以给定原因结束对局。
	Finish(reason string) error
}

// AbilityHandler 处理一次特殊能力的发动。
//
// 参数：
//   - effects Effects：引擎效果 API。
//   - owner string：能力拥有者（发动者）的玩家 id。
//   - params map[string]string：本次发动的参数，取自请求 action.params（J-7：可选参数缺省有合理语义）。
//
// 返回值：参数不合法或时机不符时返回错误，由引擎映射为协议错误码。
type AbilityHandler func(effects Effects, owner string, params map[string]string) error

// CardHandler 处理一张一次性卡（或需要主动发动的装备卡）的效果。
//
// 参数：
//   - effects Effects：引擎效果 API。
//   - card model.Card：被处理的卡牌数据。
//   - owner string：持有 / 抽到该卡的玩家 id。
//   - target string：效果指定的目标玩家 id；不需要目标时为空。
//
// 返回值：处理失败时返回错误。
type CardHandler func(effects Effects, card model.Card, owner string, target string) error
