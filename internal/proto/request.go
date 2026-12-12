package proto

import (
	"encoding/json"
	"fmt"

	"touranki-core/internal/model"
)

// 操作类型取值（docs/engine.md）：与 engine 的内部 ActionType 一一对应，
// 转换在 core.go 完成，proto 不 import engine（D-2）。
const (
	ActionCreate   = "create"
	ActionStart    = "start"
	ActionMove     = "move"
	ActionArea     = "area"
	ActionAttack   = "attack"
	ActionPlayCard = "play_card"
	ActionAbility  = "ability"
	ActionReveal   = "reveal"
	ActionRespond  = "respond"
	ActionPass     = "pass"
	ActionState    = "state"
	ActionAbort    = "abort"
)

// 移动方式与永远亭效果取值（docs/engine.md）。
const (
	MoveDice     = "dice"
	MoveAdjacent = "adjacent"

	AreaDamage = "damage"
	AreaHeal   = "heal"
)

// knownActions 列出协议允许的动作，值为 true 的动作可由玩家提交。
var knownActions = map[string]bool{
	ActionCreate:   false,
	ActionStart:    false,
	ActionMove:     true,
	ActionArea:     true,
	ActionAttack:   true,
	ActionPlayCard: true,
	ActionAbility:  true,
	ActionReveal:   true,
	ActionRespond:  true,
	ActionPass:     true,
	ActionState:    false,
	ActionAbort:    false,
}

// Request 是请求信封（docs/engine.md）。
type Request struct {
	Protocol  int             `json:"protocol"`
	RequestID string          `json:"request_id"`
	GameID    string          `json:"game_id"`
	From      string          `json:"from,omitempty"`
	Action    json.RawMessage `json:"action"`
}

// PlayerDTO 是 create 请求里的一个玩家。
//
// 注意事项：seat 可以省略（输入剧本里的 create 都没写），省略时按数组顺序自动分配 0..n-1。
type PlayerDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Seat *int   `json:"seat,omitempty"`
}

// RulesetDTO 是 create 请求里的规则开关。
type RulesetDTO struct {
	Mode            string `json:"mode,omitempty"`
	Abilities       bool   `json:"abilities,omitempty"`
	RevealCondition bool   `json:"reveal_condition,omitempty"`
	ShortTime       bool   `json:"short_time,omitempty"`
	NoDeckRefill    bool   `json:"no_deck_refill,omitempty"`
	HimeKomeAdjust  bool   `json:"hime_kome_adjust,omitempty"`
}

// UnmarshalJSON 允许扩展字段，但已知字段不能以 null 代替字符串或布尔值。
// 指针预先指向默认值，只有显式的 null 会将它们置空。
func (r *RulesetDTO) UnmarshalJSON(raw []byte) error {
	fields := struct {
		Mode            *string `json:"mode"`
		Abilities       *bool   `json:"abilities"`
		RevealCondition *bool   `json:"reveal_condition"`
		ShortTime       *bool   `json:"short_time"`
		NoDeckRefill    *bool   `json:"no_deck_refill"`
		HimeKomeAdjust  *bool   `json:"hime_kome_adjust"`
	}{&r.Mode, &r.Abilities, &r.RevealCondition, &r.ShortTime, &r.NoDeckRefill, &r.HimeKomeAdjust}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	// null 后即使跟着同名字段，解码器也只能重新分配指针。
	if fields.Mode != &r.Mode || fields.Abilities != &r.Abilities || fields.RevealCondition != &r.RevealCondition ||
		fields.ShortTime != &r.ShortTime || fields.NoDeckRefill != &r.NoDeckRefill || fields.HimeKomeAdjust != &r.HimeKomeAdjust {
		return fmt.Errorf("null ruleset field")
	}
	switch model.Mode(r.Mode) {
	case "", model.ModeBasic, model.ModeNormal, model.ModeHard, model.ModeLunatic:
		return nil
	default:
		return fmt.Errorf("unknown ruleset mode %q", r.Mode)
	}
}

// Ruleset 把协议字段转成模型层的规则开关（空 mode 由 model.Ruleset.Normalize 补齐）。
func (r RulesetDTO) Ruleset() model.Ruleset {
	return model.Ruleset{
		Mode:            model.Mode(r.Mode),
		Abilities:       r.Abilities,
		RevealCondition: r.RevealCondition,
		ShortTime:       r.ShortTime,
		NoDeckRefill:    r.NoDeckRefill,
		HimeKomeAdjust:  r.HimeKomeAdjust,
	}
}

// ActionDTO 是 action 的字段并集；按 Type 选择性使用。
type ActionDTO struct {
	Type      string            `json:"type"`
	Mode      string            `json:"mode,omitempty"`
	Slot      *int              `json:"slot,omitempty"`
	Place     string            `json:"place,omitempty"`
	Target    string            `json:"target,omitempty"`
	Targets   []string          `json:"targets,omitempty"`
	AttackAll bool              `json:"attack_all,omitempty"`
	Deck      string            `json:"deck,omitempty"`
	Card      string            `json:"card,omitempty"`
	Ability   string            `json:"ability,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
	PromptID  string            `json:"prompt_id,omitempty"`
	Value     json.RawMessage   `json:"value,omitempty"`
	Viewer    string            `json:"viewer,omitempty"`
	SinceSeq  int64             `json:"since_seq,omitempty"`
	Players   []PlayerDTO       `json:"players,omitempty"`
	Ruleset   *RulesetDTO       `json:"ruleset,omitempty"`
	Seed      *int64            `json:"seed,omitempty"`
}

// Decoded 是一次请求解析的结果。
type Decoded struct {
	Request      Request           // 原始信封（响应需要回带 request_id / game_id）
	Action       ActionDTO         // 动作字段并集
	Option       model.OptionValue // respond 的强类型取值；其他动作时为零值
	HasValue     bool              // respond 是否带 value（区分「空值」与「缺字段」）
	PlayerAction bool              // 玩家可提交的动作，且未指定服务端专用的投影字段
}

// Decode 解析并校验请求信封。
//
// 参数：
//   - raw []byte：一条 JSON 请求。
//
// 返回值：解析结果与错误；所有校验失败都包装了 BadRequest（core 映射为 BAD_REQUEST）。
//
// 注意事项：本函数只做协议层校验（J-4：标识符用常量比较），不 import engine——
// JSON → engine.Action 的转换由 core.go 完成（D-2）。
func Decode(raw []byte) (Decoded, error) {
	var request Request
	if err := json.Unmarshal(raw, &request); err != nil {
		return Decoded{}, fmt.Errorf("%w: invalid json: %v", BadRequest, err)
	}
	if request.Protocol != Protocol {
		return Decoded{}, fmt.Errorf("%w: unsupported protocol %d", BadRequest, request.Protocol)
	}
	if request.RequestID == "" {
		return Decoded{}, fmt.Errorf("%w: missing request_id", BadRequest)
	}
	if request.GameID == "" {
		return Decoded{}, fmt.Errorf("%w: missing game_id", BadRequest)
	}
	if len(request.Action) == 0 {
		return Decoded{}, fmt.Errorf("%w: missing action", BadRequest)
	}

	// 只解码一次动作，同时区分省略与显式的空串、0 或 null。
	var action struct {
		ActionDTO
		Viewer   json.RawMessage `json:"viewer"`
		SinceSeq json.RawMessage `json:"since_seq"`
	}
	if err := json.Unmarshal(request.Action, &action); err != nil {
		return Decoded{}, fmt.Errorf("%w: invalid action: %v", BadRequest, err)
	}
	playerAction, known := knownActions[action.Type]
	if !known {
		return Decoded{}, fmt.Errorf("%w: unknown action %q", BadRequest, action.Type)
	}

	decoded := Decoded{Request: request, Action: action.ActionDTO, PlayerAction: playerAction && action.Viewer == nil && action.SinceSeq == nil}
	if action.Viewer != nil {
		if err := json.Unmarshal(action.Viewer, &decoded.Action.Viewer); err != nil {
			return Decoded{}, fmt.Errorf("%w: invalid viewer: %v", BadRequest, err)
		}
	}
	if action.SinceSeq != nil {
		if err := json.Unmarshal(action.SinceSeq, &decoded.Action.SinceSeq); err != nil {
			return Decoded{}, fmt.Errorf("%w: invalid since_seq: %v", BadRequest, err)
		}
	}
	if err := validateAction(&decoded); err != nil {
		return Decoded{}, err
	}
	return decoded, nil
}

// validateAction 校验各 action 的必填字段。
func validateAction(decoded *Decoded) error {
	action := decoded.Action
	request := decoded.Request

	switch action.Type {
	case ActionCreate:
		if len(action.Players) == 0 {
			return fmt.Errorf("%w: create without players", BadRequest)
		}
		for _, p := range action.Players {
			if p.ID == "" {
				return fmt.Errorf("%w: create with empty player id", BadRequest)
			}
		}
		return nil
	case ActionStart, ActionState:
		// start 与 state 不带 from（docs/engine.md 的示例）。
		return nil
	}

	if request.From == "" {
		return fmt.Errorf("%w: action %q without from", BadRequest, action.Type)
	}

	switch action.Type {
	case ActionMove:
		if action.Mode != MoveDice && action.Mode != MoveAdjacent {
			return fmt.Errorf("%w: move mode %q", BadRequest, action.Mode)
		}
		if action.Mode == MoveAdjacent && action.Slot == nil {
			return fmt.Errorf("%w: adjacent move without slot", BadRequest)
		}
	case ActionArea:
		if action.Place == "" {
			return fmt.Errorf("%w: area without place", BadRequest)
		}
	case ActionAttack:
		if len(action.Targets) == 0 {
			return fmt.Errorf("%w: attack without targets", BadRequest)
		}
	case ActionPlayCard:
		if action.Card == "" {
			return fmt.Errorf("%w: play_card without card", BadRequest)
		}
	case ActionAbility:
		if action.Ability == "" {
			return fmt.Errorf("%w: ability without id", BadRequest)
		}
	case ActionRespond:
		if len(action.Params) != 0 {
			return fmt.Errorf("%w: respond cannot supply params", BadRequest)
		}
		if action.PromptID == "" {
			return fmt.Errorf("%w: respond without prompt_id", BadRequest)
		}
		if len(action.Value) == 0 {
			return fmt.Errorf("%w: respond without value", BadRequest)
		}
		value, err := decodeValue(action.Value)
		if err != nil {
			return err
		}
		decoded.Option = value
		decoded.HasValue = true
	}
	return nil
}

// decodeValue 把 respond 的 value 解析成强类型联合（model.OptionValue）。
//
// 取值类型与 prompt kind 对应（docs/engine.md）：数字 → int，字符串 → string，
// 布尔 → bool，对象 → choose_dice 的 {"die","face"}。
func decodeValue(raw json.RawMessage) (model.OptionValue, error) {
	// raw 来自已解析的非空 RawMessage。直接解码到目标类型，避免 float64
	// 丢失整数精度或将小数截断成另一个合法选项。
	var value model.OptionValue
	var dst any
	switch raw[0] {
	case '"':
		dst = &value.Str
	case 't', 'f':
		dst = &value.Bool
	case '{':
		dst = &value.Dice
	default:
		dst = &value.Int
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return model.OptionValue{}, fmt.Errorf("%w: invalid value: %v", BadRequest, err)
	}
	if value == (model.OptionValue{}) {
		return model.OptionValue{}, fmt.Errorf("%w: empty value", BadRequest)
	}
	if dice := value.Dice; dice != nil {
		valid := dice.Face >= 1 && (dice.Die == model.DieD4 && dice.Face <= 4 || dice.Die == model.DieD6 && dice.Face <= 6)
		if !valid {
			return model.OptionValue{}, fmt.Errorf("%w: invalid dice choice", BadRequest)
		}
	}
	return value, nil
}
