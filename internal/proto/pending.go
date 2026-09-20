package proto

import (
	"encoding/json"
	"fmt"

	"touranki-core/internal/model"
)

// prompt kind 取值（Core README 5.4）。
const (
	PromptChoosePlace     = "choose_place"
	PromptChoosePlayer    = "choose_player"
	PromptChoosePlaceCard = "choose_place_card"
	PromptChooseDeck      = "choose_deck"
	PromptChooseMode      = "choose_mode"
	PromptChooseEquipment = "choose_equipment"
	PromptChooseDice      = "choose_dice"
	PromptYesNo           = "yes_no"
	PromptKleinResolve    = "klein_resolve"
)

// Pending 是待处理选择 DTO（Core README 5.4）。
//
// 成员：
//   - PromptID：pr-<N>，单调递增生成。
//   - Player：该谁操作。
//   - Kind：选择种类，前端按 kind 渲染。
//   - Text：面向玩家的提示文本。
//   - Options：合法选项（取值由引擎预计算）。
//   - AllowPass：是否允许用 pass 放弃。
//   - PrivateInfo：只在该玩家有权限看到时出现（如命莲寺卡内容）。
type Pending struct {
	PromptID    string       `json:"prompt_id"`
	Player      string       `json:"player"`
	Kind        string       `json:"kind"`
	Text        string       `json:"text"`
	Options     []Option     `json:"options"`
	AllowPass   bool         `json:"allow_pass"`
	PrivateInfo *PrivateInfo `json:"private_info,omitempty"`
}

// Option 是一个合法选项；Value 的 JSON 类型与 prompt kind 对应（数字 / 字符串 / 布尔 / 对象）。
type Option struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

// PrivateInfo 是选择附带的私有信息。
type PrivateInfo struct {
	Card *CardBrief `json:"card,omitempty"`
}

// BuildPending 把模型层的待处理选择转成 DTO；没有等待中的选择时返回 nil。
//
// 参数：
//   - pending *model.Pending：模型层的待处理选择。
//   - viewer string：视角玩家 id；为空（广播模式）时保留 private_info，由 Server 只把
//     pending 发给 pending.player；非空且不等于 pending.player 时省略 private_info
//     （响应直接面向该玩家，不得泄漏他人私有信息，README 5.4）。
func BuildPending(pending *model.Pending, viewer string) *Pending {
	if pending == nil {
		return nil
	}

	built := &Pending{
		PromptID:  pending.ID,
		Player:    pending.Player,
		Kind:      string(pending.Kind),
		Text:      pending.Text,
		AllowPass: pending.AllowPass,
		Options:   make([]Option, 0, len(pending.Options)),
	}
	for _, option := range pending.Options {
		built.Options = append(built.Options, Option{Value: optionValue(option.Value), Label: option.Label})
	}
	if pending.Context.Card != nil && (viewer == "" || viewer == pending.Player) {
		built.PrivateInfo = &PrivateInfo{
			Card: &CardBrief{ID: pending.Context.Card.ID, Text: pending.Context.Card.Text},
		}
	}
	return built
}

// optionValue 把强类型联合转成协议取值。
func optionValue(value model.OptionValue) any {
	switch {
	case value.Int != nil:
		return *value.Int
	case value.Dice != nil:
		return map[string]any{"die": value.Dice.Die, "face": value.Dice.Face}
	case value.Bool != nil:
		return *value.Bool
	default:
		return value.Str
	}
}

// OptionJSON 把强类型取值编码成协议 JSON。
//
// 参数：
//   - value model.OptionValue：选项取值。
//
// 返回值：
//   - json.RawMessage：一条 JSON 取值（数字 / 字符串 / 布尔 / 对象）。
//   - error：编码失败时非空（正常不可达）。
//
// 注意事项：legal_actions 里的 respond.value 与 pending.options[].value 必须逐字一致
// （前端把前者原样回发、引擎按后者校验），因此两边共用本函数。
func OptionJSON(value model.OptionValue) (json.RawMessage, error) {
	encoded, err := json.Marshal(optionValue(value))
	if err != nil {
		return nil, fmt.Errorf("proto: encode option value: %w", err)
	}
	return encoded, nil
}
