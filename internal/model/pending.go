package model

// PromptKind 是待处理选择的种类，取值与 Core README 5.4 的 kind 一致。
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
// 注意事项：不使用 any，保证 Pending 可无损 JSON roundtrip（DESIGN 4.3）。
type OptionValue struct {
	Int  *int        `json:"int,omitempty"`  // choose_place / choose_place_card：场所格编号
	Str  string      `json:"str,omitempty"`  // choose_player / choose_deck / choose_mode / choose_equipment / klein_resolve
	Bool *bool       `json:"bool,omitempty"` // yes_no
	Dice *DiceChoice `json:"dice,omitempty"` // choose_dice
}

// Option 是待处理选择的一个合法选项；选项由引擎预计算，前端只做渲染（J-8）。
type Option struct {
	Value OptionValue `json:"value"`
	Label string      `json:"label"` // 面向玩家的显示文本
}

// PromptContext 是待处理选择的展示上下文。
//
// 注意事项：字段按各 prompt 的展示需要增补，全部可选；不使用 map[string]any（DESIGN 4.3）。
type PromptContext struct {
	Ability    string   `json:"ability,omitempty"`    // yes_no：询问的能力 id
	Card       *CardRef `json:"card,omitempty"`       // klein_resolve：卡面（仅当事人可见）
	Player     string   `json:"player,omitempty"`     // 相关玩家 id
	Candidates []string `json:"candidates,omitempty"` // 候选 id（玩家 id 或卡牌 id）
	Place      string   `json:"place,omitempty"`      // 相关场所 id
	Slot       *int     `json:"slot,omitempty"`       // 相关场所格（如当前所在格）
	D4         int      `json:"d4,omitempty"`         // choose_dice：改骰前已掷出的四面骰
	D6         int      `json:"d6,omitempty"`         // choose_dice：改骰前已掷出的六面骰
	Reason     string   `json:"reason,omitempty"`     // 提问原因的简短标识（供前端本地化）
	Handler    string   `json:"handler,omitempty"`    // card_effect：回应后要回到的卡牌 handler id
}

// Pending 是当前阻塞等待的玩家选择；同一时刻最多 1 个（DESIGN 4.3）。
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
