package model

// DeckID 是卡组种类，取值与 Core README 4.6 的 deck 列一致。
type DeckID string

// 卡组取值。
const (
	DeckHakurei DeckID = "hakurei" // 博丽神社卡组
	DeckMoriya  DeckID = "moriya"  // 守矢神社卡组
	DeckKleinji DeckID = "kleinji" // 命莲寺卡组
)

// CardKind 是卡牌种类。
type CardKind string

// 卡牌种类取值。
const (
	CardOnce      CardKind = "once"      // 一次性卡：立即公开并结算，随后进入弃牌堆
	CardEquipment CardKind = "equipment" // 装备卡：公开后常驻持有者，效果始终生效
)

// Card 是卡牌数据；效果实现由 Handler 关联到 content 的效果注册表。
//
// 注意事项：卡表是静态内容（由 content.Set 注入），不在存档路径上；对局只保存卡牌 id。
type Card struct {
	ID      string       `json:"id"`                // 卡牌 id
	Name    string       `json:"name"`              // 卡名（保留卡面原文）
	Deck    DeckID       `json:"deck"`              // 所属卡组
	Kind    CardKind     `json:"kind"`              // 一次性 / 装备
	Text    string       `json:"text"`              // 卡面文本；命莲寺卡只对当事人可见
	Set     SetID        `json:"set"`               // 所属卡包（基础版 / DLC）
	Copies  int          `json:"copies"`            // 该卡在卡组中的张数（卡面标注）
	Handler string       `json:"handler,omitempty"` // 效果 handler id（一次性卡与复杂装备）
	Equip   *EquipEffect `json:"equip,omitempty"`   // 装备卡的被动效果
	Klein   *KleinEffect `json:"klein,omitempty"`   // 命莲寺卡的判定条件与指示效果
	Pending string       `json:"pending,omitempty"` // 卡面效果尚未实现的原因；非空时该卡不参与发牌
}

// SetID 是卡包（卡牌版本）标识；DLC 通过卡包选择加入对局，卡组张数不写死。
type SetID string

// 卡包取值。
const (
	SetBase SetID = "base" // 基础版三副卡组
	SetDLC1 SetID = "dlc1" // 扩展包一（埴轮 / 红绿补牌）
)

// EquipEffect 描述装备卡持续生效的攻击、移动与回合开始效果。
type EquipEffect struct {
	DamageBonus         int  `json:"damage_bonus,omitempty"`           // 自己的攻击伤害加算值；负数表示减算
	DamageTaken         int  `json:"damage_taken,omitempty"`           // 自己受到的攻击伤害加算值；负数表示减算
	ForceAttack         bool `json:"force_attack,omitempty"`           // 有合法目标时必须攻击
	AttackD4            bool `json:"attack_d4,omitempty"`              // 攻击伤害改为 1d4
	InvertRange         bool `json:"invert_range,omitempty"`           // 攻击范围改为领域外
	AttackAll           bool `json:"attack_all,omitempty"`             // 可以攻击领域内全部目标
	AttackAllSelfDamage bool `json:"attack_all_self_damage,omitempty"` // 全体攻击时自己也受到同量伤害
	Optional            bool `json:"optional,omitempty"`               // 仅供不进牌库的历史夹具
	// TurnStart 是「自己的回合开始时触发」的卡牌 handler id（如法力经典）。
	TurnStart string `json:"turn_start,omitempty"`
}

// KleinBranch 是命莲寺卡按当前 HP 分段的效果（卡面写法「当前 HP 在 N 以下：回复 X」）。
type KleinBranch struct {
	// MaxHP 是命中的当前 HP 上限（含）；0 表示兜底分支（不限上限）。
	MaxHP int `json:"max_hp,omitempty"`
	// Heal / Damage 是该分支的回复量与伤害量。
	Heal   int `json:"heal,omitempty"`
	Damage int `json:"damage,omitempty"`
}

// KleinEffect 描述命莲寺卡的真实判定条件与效果。
//
// 判定（卡面文字）：阵营命中任一项且当前 HP 落在 [MinHP, MaxHP] 内时条件成立；
// Camps 为空表示适用于所有角色（南无三）。引擎始终按真值选择效果；只有封兽鵺宣言
// 「什么都不会发生」时可以忽略指示。
//
// 效果：Branches 非空时按当前 HP 选一个分支（顺序命中，兜底分支 MaxHP 为 0）；否则用
// Damage / Heal 固定值。ZeroDamageDamage 是「当前伤害值为 0 时不回复、改为受到该点数伤害」
// 的例外条款（D 系列）。GiveEquipment / TakeEquipment 是装备转移（E 系列）。
type KleinEffect struct {
	Camps    []Camp        `json:"camps,omitempty"`    // 卡面写着的角色属性；空表示不限阵营
	MinHP    int           `json:"min_hp,omitempty"`   // 卡面写着的 HP 下限（含）
	MaxHP    int           `json:"max_hp,omitempty"`   // 卡面写着的 HP 上限（含）
	Damage   int           `json:"damage,omitempty"`   // 遵从指示受到的伤害（固定值）
	Heal     int           `json:"heal,omitempty"`     // 遵从指示回复的伤害（固定值）
	Branches []KleinBranch `json:"branches,omitempty"` // 按当前 HP 分段的效果
	// ZeroDamageDamage：当前伤害值为 0 时不进行回复，改为受到该点数伤害。
	ZeroDamageDamage int `json:"zero_damage_damage,omitempty"`
	// GiveEquipment：命中判定时交给递卡者一件装备；自己没有装备则受到该点数伤害。
	GiveEquipment int `json:"give_equipment,omitempty"`
	// TakeEquipment：未命中判定时从递卡者处取走一件装备（递卡者没有装备则无事发生）。
	TakeEquipment int `json:"take_equipment,omitempty"`
	// RevealToGiver：把角色卡交给递卡者（南无三）——只对递卡者显示真实身份。
	RevealToGiver bool `json:"reveal_to_giver,omitempty"`
}

// Deck 是一副卡组的真值：剩余牌序与弃牌堆。
//
// 成员：
//   - Cards：剩余卡牌 id，索引 0 为最上方（下一张被抽走的牌）。
//   - Discard：弃牌堆，按进入顺序追加。
//
// 注意事项：牌序只由 rng 洗牌决定，任何包不得手工重排。
type Deck struct {
	ID      DeckID   `json:"id"`
	Cards   []string `json:"cards"`
	Discard []string `json:"discard"`
}

// Remaining 返回卡组剩余张数。
func (d *Deck) Remaining() int {
	return len(d.Cards)
}

// CardRef 是卡牌的最小引用：id + 卡面文本，用于事件与 prompt 的私有信息。
type CardRef struct {
	ID   string `json:"id"`
	Text string `json:"text,omitempty"`
}

// 规则实现需要按 id 识别的装备卡；卡表与规则求值共用这些常量，避免字符串漂移。
const (
	CardHakureiPad        = "hakurei_pad"
	CardSangetsuHideout   = "hakurei_sangetsu_hideout"
	CardOfferingBox       = "hakurei_offering_box"
	CardPendulum          = "hakurei_pendulum"
	CardHakurouken        = "hakurei_hakurouken"
	CardGungnir           = "hakurei_gungnir"
	CardFrogSnakeOrnament = "hakurei_frog_snake_ornament"
	CardPhoenix           = "moriya_phoenix"
	CardPoetAndAnimal     = "moriya_poet_and_animal"
	CardMasterSpark       = "moriya_master_spark"
	CardExpandedOnbashira = "expanded_onbashira"
)

// Dealable 报告该卡是否可以进入发牌与抽卡流程。
//
// 返回值：
//   - bool：卡面效果已实现时为 true；仍标注 Pending 的卡不参与发牌，避免出现「抽到但无效果」。
func (c Card) Dealable() bool { return c.Pending == "" }
