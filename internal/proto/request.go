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

// knownActions 是协议允许的 action.type 集合。
var knownActions = map[string]bool{
	ActionCreate:   true,
	ActionStart:    true,
	ActionMove:     true,
	ActionArea:     true,
	ActionAttack:   true,
	ActionPlayCard: true,
	ActionAbility:  true,
	ActionReveal:   true,
	ActionRespond:  true,
	ActionPass:     true,
	ActionState:    true,
	ActionAbort:    true,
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
	Request  Request           // 原始信封（响应需要回带 request_id / game_id）
	Action   ActionDTO         // 动作字段并集
	Option   model.OptionValue // respond 的强类型取值；其他动作时为零值
	HasValue bool              // respond 是否带 value（区分「空值」与「缺字段」）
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

	var action ActionDTO
	if err := json.Unmarshal(request.Action, &action); err != nil {
		return Decoded{}, fmt.Errorf("%w: invalid action: %v", BadRequest, err)
	}
	if !knownActions[action.Type] {
		return Decoded{}, fmt.Errorf("%w: unknown action %q", BadRequest, action.Type)
	}

	decoded := Decoded{Request: request, Action: action}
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
	var probe any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return model.OptionValue{}, fmt.Errorf("%w: invalid value: %v", BadRequest, err)
	}

	switch value := probe.(type) {
	case float64:
		number := int(value)
		return model.OptionValue{Int: &number}, nil
	case string:
		return model.OptionValue{Str: value}, nil
	case bool:
		return model.OptionValue{Bool: &value}, nil
	case map[string]any:
		die, _ := value["die"].(string)
		face, _ := value["face"].(float64)
		if die == "" {
			return model.OptionValue{}, fmt.Errorf("%w: dice option without die", BadRequest)
		}
		return model.OptionValue{Dice: &model.DiceChoice{Die: die, Face: int(face)}}, nil
	}
	return model.OptionValue{}, fmt.Errorf("%w: unsupported value type", BadRequest)
}
