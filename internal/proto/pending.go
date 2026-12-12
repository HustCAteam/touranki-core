package proto

import (
	"encoding/json"
	"fmt"

	"touranki-core/internal/model"
)

// prompt kind 取值（docs/engine.md）。
const (
	PromptChoosePlace     = "choose_place"
	PromptChoosePlayer    = "choose_player"
	PromptChoosePlaceCard = "choose_place_card"
	PromptChooseDeck      = "choose_deck"
	PromptChooseMode      = "choose_mode"
	PromptChooseEquipment = "choose_equipment"
	PromptChooseDice      = "choose_dice"
	PromptRollDice        = "roll_dice"
	PromptDiscardCard     = "discard_card"
	PromptYesNo           = "yes_no"
	PromptKleinResolve    = "klein_resolve"
)

// Pending 是待处理选择 DTO（docs/engine.md）。
//
// 成员：
//   - PromptID：pr-<N>，单调递增生成。
//   - Player：该谁操作。
//   - Kind：选择种类，前端按 kind 渲染。
//   - Text：面向玩家的提示文本。
//   - Options：合法选项（取值由引擎预计算）。
//   - AllowPass：是否允许用 pass 放弃。
//   - Context：仅答复者可见的能力来源与骰目，用于在实体符卡/场地绑定操作。
//   - PrivateInfo：答复者才可见的卡牌信息。
type Pending struct {
	PromptID    string          `json:"prompt_id"`
	Player      string          `json:"player"`
	Kind        string          `json:"kind"`
	Text        string          `json:"text"`
	Options     []Option        `json:"options"`
	AllowPass   bool            `json:"allow_pass"`
	Context     *PendingContext `json:"context,omitempty"`
	PrivateInfo *PrivateInfo    `json:"private_info,omitempty"`
}

// PendingContext 只投影前端定位交互对象所需的信息，不传内部结算参数。
type PendingContext struct {
	Ability   string           `json:"ability,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	Player    string           `json:"player,omitempty"`
	Amount    int              `json:"amount,omitempty"`
	Effect    string           `json:"effect,omitempty"`
	Targets   []string         `json:"targets,omitempty"`
	AttackAll bool             `json:"attack_all,omitempty"`
	D4        int              `json:"d4,omitempty"`
	D6        int              `json:"d6,omitempty"`
	MoveRolls []model.MoveRoll `json:"move_rolls,omitempty"`
}

// Option 是一个合法选项；Value 的 JSON 类型与 prompt kind 对应（数字 / 字符串 / 布尔 / 对象）。
type Option struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

// PrivateInfo 是选择附带的私有信息。
// Held describes this responder's pending card, never the giver's retained copy.
type PrivateInfo struct {
	Card *CardBrief `json:"card,omitempty"`
	Held bool       `json:"held"`
}

// BuildPending 把模型层的待处理选择转成 DTO；没有等待中的选择时返回 nil。
//
// 参数：
//   - pending *model.Pending：模型层的待处理选择。
//   - viewer string：视角玩家 id；为空（广播模式）时保留 context / private_info，由 Server 只把
//     pending 发给 pending.player；非空且不等于 pending.player 时省略这两项
//     （响应直接面向该玩家，不得泄漏他人私有信息，docs/engine.md）。
func BuildPending(pending *model.Pending, viewer string) *Pending {
	if pending == nil {
		return nil
	}

	built := &Pending{
		PromptID: pending.ID,
		Player:   pending.Player,
		Kind:     string(pending.Kind),
		Options:  []Option{},
	}
	if viewer != "" && viewer != pending.Player {
		return built
	}
	built.Text = pending.Text
	built.AllowPass = pending.AllowPass
	built.Options = make([]Option, 0, len(pending.Options))
	for _, option := range pending.Options {
		built.Options = append(built.Options, Option{Value: optionValue(option.Value), Label: option.Label})
	}
	ctx := &pending.Context
	if ctx.Ability != "" || ctx.Reason != "" || ctx.Player != "" || ctx.Effect != "" || ctx.D4 != 0 || ctx.D6 != 0 || len(ctx.MoveRolls) > 0 {
		built.Context = &PendingContext{
			Ability: ctx.Ability, Reason: ctx.Reason, Player: ctx.Player, Effect: ctx.Effect, Amount: ctx.Amount,
			Targets: ctx.Targets, AttackAll: ctx.AttackAll, D4: ctx.D4, D6: ctx.D6, MoveRolls: ctx.MoveRolls,
		}
	}
	if pending.Context.Card != nil {
		built.PrivateInfo = &PrivateInfo{
			Card: &CardBrief{ID: pending.Context.Card.ID, Text: pending.Context.Card.Text},
			Held: pending.Kind != model.PromptKleinResolve &&
				pending.Context.Klein != nil && pending.Context.Klein.FromHand,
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
