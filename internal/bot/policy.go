// Package bot 只使用单席可见信息评分；不持有引擎、真值或随机源。
package bot

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
	"touranki-core/internal/rules"
)

type AutomationMode int

const (
	Competitive AutomationMode = iota
	Conservative
)

type Memory struct {
	Roles     map[string]string
	Deaths    int
	Kills     map[string]int
	ExtraTurn bool
}

type DecisionView struct {
	PlayerID string
	Seq      int64
	State    proto.State
	Private  proto.Private
	Pending  *proto.Pending
	Ruleset  proto.RulesetDTO
	Legal    []proto.ActionDTO
	Memory   Memory
}

type Policy struct {
	set   *content.Set
	roles []model.Role
}

func NewPolicy() *Policy {
	p := &Policy{set: &content.Set{Roles: content.Roles(), Cards: content.Cards()}}
	groups := content.RolesByCamp(p.set.Roles)
	for _, camp := range [...]model.Camp{model.CampBoss, model.CampJiki, model.CampYajiuma} {
		for _, id := range groups[camp] {
			p.roles = append(p.roles, p.set.Roles[id])
		}
	}
	return p
}

type seat struct {
	proto.PlayerState
	role        model.Role
	hp, defense int
	enemy       float64
	guesses     []guess
}

func (p *seat) pawn() *model.Player {
	return &model.Player{ID: p.ID, Role: p.role.ID, Alive: p.Alive, Revealed: p.Revealed, Damage: p.Damage, Slot: p.Slot, Equipment: p.Equipment, AttackImmuneUntilMove: p.AttackImmune}
}

type decision struct {
	*Policy
	view               DecisionView
	mode               AutomationMode
	players            []seat
	me                 *seat
	alive, deadNeutral int
}

func (d *decision) player(id string) *seat {
	for i := range d.players {
		if d.players[i].ID == id {
			return &d.players[i]
		}
	}
	return nil
}
func (d *decision) abilities() bool {
	return d.view.Ruleset.Abilities && d.view.State.Mode != string(model.ModeBasic) && d.view.Ruleset.Mode != string(model.ModeBasic)
}
func (d *decision) used(id string) bool {
	for _, a := range d.view.Private.Abilities {
		if a.ID == id {
			return a.Used || a.Uses > 0
		}
	}
	return false
}
func (d *decision) adjacent(a, b int) bool {
	if a < 0 || b < 0 {
		return false
	}
	if a == b {
		return true
	}
	for _, pair := range d.view.State.Board.Ranges {
		if pair == [2]int{a, b} || pair == [2]int{b, a} {
			return true
		}
	}
	return false
}
func (d *decision) place(slot int) string {
	for _, p := range d.view.State.Board.Places {
		if p.Slot == slot {
			return p.Place
		}
	}
	return ""
}
func (d *decision) threshold() int {
	if d.view.Ruleset.Ruleset().HimeKomeApplies(len(d.players)) {
		return rules.KaguyaEquipmentAdjust
	}
	return rules.KaguyaEquipmentNormal
}
func (d *decision) follow(left bool) *seat {
	offset := -1
	if left {
		offset = 1
	}
	n := len(d.players)
	return &d.players[(d.me.Seat+offset+n)%n]
}

// Rank 只产生候选下标，不重建 action；所有同分项按相对座位和操作语义打破平局。
func (p *Policy) Rank(view DecisionView, mode AutomationMode) []int {
	if len(view.Legal) == 0 {
		return nil
	}
	d := decision{Policy: p, view: view, mode: mode}
	d.observe()
	if d.me == nil {
		return nil
	}
	order := make([]int, 0, len(view.Legal))
	scores := make([]float64, len(view.Legal))
	for i, a := range view.Legal {
		if view.Pending != nil && (a.PromptID != view.Pending.PromptID || (a.Type != proto.ActionRespond && a.Type != proto.ActionPass)) {
			continue
		}
		// 真人托管不主动暴露身份或使用一次性资源。强制反应仍根据实际风险选择。
		if (mode == Conservative && (a.Type == proto.ActionReveal || a.Type == proto.ActionPlayCard || a.Type == proto.ActionAbility || a.Type == proto.ActionMove && a.Mode == proto.MoveAdjacent)) || (a.Ability == content.AbilityYuyukoBloom && (view.Memory.ExtraTurn || view.State.Turn.ExtraTurns > 0)) {
			continue
		}
		scores[i] = d.score(a)
		order = append(order, i)
	}
	slices.SortFunc(order, func(i, j int) int {
		if c := cmp.Compare(scores[j], scores[i]); c != 0 {
			return c
		}
		return cmp.Compare(d.tie(view.Legal[i]), d.tie(view.Legal[j]))
	})
	return order
}

func (d *decision) score(a proto.ActionDTO) float64 {
	switch a.Type {
	case proto.ActionPass:
		if d.mode == Conservative {
			return 9999
		}
		return 0
	case proto.ActionMove:
		return d.move(a)
	case proto.ActionArea:
		return d.area(a)
	case proto.ActionAttack:
		return d.attack(a.Targets, a.AttackAll)
	case proto.ActionPlayCard:
		return d.play(a.Card)
	case proto.ActionReveal:
		return d.reveal()
	case proto.ActionAbility:
		return d.ability(a)
	case proto.ActionRespond:
		return d.respond(a)
	}
	return -1e6
}

func (d *decision) relative(id string) string {
	if p := d.player(id); p != nil {
		return strconv.Itoa((p.Seat - d.me.Seat + len(d.players)) % len(d.players))
	}
	return ""
}

func (d *decision) tie(a proto.ActionDTO) string {
	target := d.relative(a.Target) + d.relative(a.Params["target"])
	for _, id := range a.Targets {
		target += d.relative(id)
	}
	value := string(a.Value)
	if d.view.Pending != nil && d.view.Pending.Kind == proto.PromptChoosePlayer {
		var id string
		if json.Unmarshal(a.Value, &id) == nil {
			target = d.relative(id)
			value = ""
		}
	}
	slot := a.Params["slot"]
	if a.Slot != nil {
		slot = strconv.Itoa(*a.Slot)
	}
	return target + "/" + a.Type + "/" + a.Mode + "/" + a.Ability + "/" + a.Params["option"] + "/" + a.Card + a.Params["card"] + "/" + a.Deck + "/" + slot + "/" + value + strconv.FormatBool(a.AttackAll)
}
