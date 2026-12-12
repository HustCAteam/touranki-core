package model

// PromptKind 是待处理选择的种类，取值与 docs/engine.md 的 kind 一致。
type PromptKind string

// 待处理选择种类取值。
const (
	PromptChoosePlace     PromptKind = "choose_place"      // 骰目 7：选择移动目的地
	PromptChoosePlayer    PromptKind = "choose_player"     // 选择一名玩家
	PromptChoosePlaceCard PromptKind = "choose_place_card" // 指定一张场所卡（灵乌路空）
	PromptChooseDeck      PromptKind = "choose_deck"       // 人类村落：选择卡组
	PromptChooseMode      PromptKind = "choose_mode"       // 永远亭：造成伤害 / 回复
	PromptChooseEquipment PromptKind = "choose_equipment"  // 夺取装备 / 战利品：选一件
	PromptChooseDice      PromptKind = "choose_dice"       // 灵梦改骰：选骰子与点数
	PromptRollDice        PromptKind = "roll_dice"         // 必须由持有者确认后掷骰，不选择骰目
	PromptDiscardCard     PromptKind = "discard_card"      // 抽卡者确认舍弃未生效的神社卡
	PromptYesNo           PromptKind = "yes_no"            // 是否发动可选能力
	PromptKleinResolve    PromptKind = "klein_resolve"     // 命莲寺卡：遵从 / 宣言「什么都不会发生」
)

// 骰子名称取值，用于 choose_dice 的选项。
const (
	DieD4 = "d4" // 四面骰
	DieD6 = "d6" // 六面骰
)

// DiceChoice 是 choose_dice 的取值：把哪颗骰子改成几点。
type DiceChoice struct {
	Die  string `json:"die"`  // d4 或 d6
	Face int    `json:"face"` // 目标点数
}

// OptionValue 是选项取值的强类型联合：同一 prompt 内所有选项只使用其中一个字段。
//
// 注意事项：不使用 any，保证 Pending 可无损 JSON roundtrip（docs/READING.md）。
type OptionValue struct {
	Int  *int        `json:"int,omitempty"`  // choose_place / choose_place_card：场所格编号
	Str  string      `json:"str,omitempty"`  // choose_player / choose_deck / choose_mode / choose_equipment / klein_resolve / discard_card
	Bool *bool       `json:"bool,omitempty"` // yes_no / roll_dice（只能为 true）
	Dice *DiceChoice `json:"dice,omitempty"` // choose_dice
}

// Option 是待处理选择的一个合法选项；选项由引擎预计算，前端只做渲染（J-8）。
type Option struct {
	Value OptionValue `json:"value"`
	Label string      `json:"label"` // 面向玩家的显示文本
}

// MoveRoll 把灵摆候选目的地与产生它的骰目绑定，供回应后记录正确的移动事件。
type MoveRoll struct {
	Slot int `json:"slot"`
	D4   int `json:"d4"`
	D6   int `json:"d6"`
}

// KleinContext 关联本次交付的具体抽牌与收牌记录。记录位置从 1 开始，
// 0 表示没有记录；这些内部索引不进入客户端协议。
type KleinContext struct {
	FromHand       bool `json:"from_hand,omitempty"`
	DrawRecord     int  `json:"draw_record,omitempty"`
	ReceivedRecord int  `json:"received_record,omitempty"`
}

// PromptContext 保存跨多步选择继续结算所需的强类型上下文。
type PromptContext struct {
	Ability    string            `json:"ability,omitempty"`
	Card       *CardRef          `json:"card,omitempty"`
	Owner      string            `json:"owner,omitempty"`  // 卡牌效果原始持有者；可与回答者不同
	Player     string            `json:"player,omitempty"` // 相关玩家 id
	Candidates []string          `json:"candidates,omitempty"`
	Targets    []string          `json:"targets,omitempty"`
	AttackAll  bool              `json:"attack_all,omitempty"`
	Place      string            `json:"place,omitempty"`
	Slot       *int              `json:"slot,omitempty"`
	D4         int               `json:"d4,omitempty"`
	D6         int               `json:"d6,omitempty"`
	Amount     int               `json:"amount,omitempty"`
	By         string            `json:"by,omitempty"`
	Effect     string            `json:"effect,omitempty"`
	Reason     string            `json:"reason,omitempty"`
	Handler    string            `json:"handler,omitempty"`
	Params     map[string]string `json:"params,omitempty"`     // 卡牌多步选择已收集的参数
	MoveRolls  []MoveRoll        `json:"move_rolls,omitempty"` // 灵摆各目的地对应的骰目
	Klein      *KleinContext     `json:"klein,omitempty"`
}

// Pending 是当前阻塞等待的玩家选择；同一时刻最多 1 个（docs/READING.md）。
type Pending struct {
	ID        string        `json:"id"`         // prompt_id：pr-<N>，由 Game.PromptSeq 单调生成
	Player    string        `json:"player"`     // 该谁操作
	Kind      PromptKind    `json:"kind"`       // 选择种类
	Text      string        `json:"text"`       // 面向玩家的提示文本
	Options   []Option      `json:"options"`    // 合法选项，已按规则预计算
	AllowPass bool          `json:"allow_pass"` // 是否允许用 pass 放弃（可选能力）
	Context   PromptContext `json:"context"`    // 展示上下文
}

// OptionByInt 返回取值为整数的选项值列表，供 place / slot 类 prompt 的校验使用。
func (p *Pending) OptionByInt() []int {
	values := make([]int, 0, len(p.Options))
	for _, opt := range p.Options {
		if opt.Value.Int != nil {
			values = append(values, *opt.Value.Int)
		}
	}
	return values
}
