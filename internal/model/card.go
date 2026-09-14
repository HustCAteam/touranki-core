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

// Card 是卡牌数据；效果实现由 Handler 关联到 content 注册的处理函数。
type Card struct {
	ID      string   `json:"id"`                // 卡牌 id
	Name    string   `json:"name"`              // 卡名（保留卡面原文）
	Deck    DeckID   `json:"deck"`              // 所属卡组
	Kind    CardKind `json:"kind"`              // 一次性 / 装备
	Text    string   `json:"text"`              // 卡面文本；命莲寺卡只对当事人可见
	Handler string   `json:"handler,omitempty"` // 效果 handler id；空表示无额外效果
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

// 规则实现需要按 id 识别的卡牌；卡表由 content 提供，id 取值统一在这里定义，避免两处漂移。
const (
	// CardExpandedOnbashira 是守矢神社装备「エクスパンデッド・オンバシラ」：
	// 八坂神奈子的公开限制与胜利条件追加判定都要按 id 识别它（规则 §四・八坂神奈子）。
	CardExpandedOnbashira = "expanded_onbashira"
)
