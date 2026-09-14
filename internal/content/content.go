package content

import "touranki-core/internal/model"

// Set 是一次对局可注入的内容集合：角色表、卡牌表、场所表与效果注册表。
//
// 注意事项：Default() 返回内置全集；测试可以构造只含所需条目的 Set（G-7）。
type Set struct {
	Roles     map[string]model.Role  // 角色表，键为角色 id
	Cards     map[string]model.Card  // 卡牌表，键为卡牌 id
	Places    []model.Place          // 6 张场所卡（未排布）
	Ranges    [3][2]int              // 射程配对
	Abilities map[string]AbilitySpec // 能力注册表（含次数与时机元数据）
	Handlers  map[string]CardHandler // 卡牌效果注册表
}

// Default 返回内置内容全集。
func Default() *Set {
	return &Set{
		Roles:     Roles(),
		Cards:     Cards(),
		Places:    Places(),
		Ranges:    Ranges(),
		Abilities: Abilities(),
		Handlers:  Handlers(),
	}
}

// Role 返回角色 id 对应的角色数据；不存在时返回 false。
func (s *Set) Role(id string) (model.Role, bool) {
	role, ok := s.Roles[id]
	return role, ok
}

// Card 返回卡牌 id 对应的卡牌数据；不存在时返回 false。
func (s *Set) Card(id string) (model.Card, bool) {
	card, ok := s.Cards[id]
	return card, ok
}

// Board 返回按本集合的场所与射程组装的默认棋盘（骰目分布由卡面号码推导）。
func (s *Set) Board() model.Board {
	places := s.Places
	if len(places) == 0 {
		places = Places()
	}
	board := model.Board{DiceMap: DiceMap(places)}
	for slot, card := range places {
		if slot >= placeSlotCount {
			break
		}
		board.Places[slot] = card
	}
	board.Ranges = s.Ranges
	if board.Ranges == ([3][2]int{}) {
		board.Ranges = Ranges()
	}
	return board
}

// DeckCards 返回某卡组的卡牌 id 列表（未洗牌）。
func (s *Set) DeckCards(deck model.DeckID) []string {
	return DeckCards(s.Cards, deck)
}

// AbilitySpec 返回某能力 id 的登记信息；未登记时返回 false。
func (s *Set) AbilitySpec(id string) (AbilitySpec, bool) {
	spec, ok := s.Abilities[id]
	return spec, ok
}

// AbilityHandler 返回某能力的处理函数；未登记或为被动能力时返回 false。
func (s *Set) AbilityHandler(id string) (AbilityHandler, bool) {
	spec, ok := s.Abilities[id]
	if !ok || spec.Handler == nil {
		return nil, false
	}
	return spec.Handler, true
}

// CardHandler 返回某卡牌 handler id 的处理函数；未实现时返回 false。
func (s *Set) CardHandler(id string) (CardHandler, bool) {
	handler, ok := s.Handlers[id]
	return handler, ok
}

// EquipmentBonus 汇总玩家全部装备的伤害加算（Q1：多件叠加）；玩家为空时返回 0。
func (s *Set) EquipmentBonus(p *model.Player) int {
	if p == nil {
		return 0
	}
	bonus := 0
	for _, cardID := range p.Equipment {
		card, ok := s.Cards[cardID]
		if !ok || card.Equip == nil {
			continue
		}
		bonus += card.Equip.DamageBonus
	}
	return bonus
}

// EquipmentForcesAttack 报告玩家是否因装备（如「不死『火の鳥 -鳳翼天翔-』」）而必须攻击。
//
// 注意事项：琪露诺公开身份后的强制攻击属于能力，不在此处（Phase 7）。
func (s *Set) EquipmentForcesAttack(p *model.Player) bool {
	return s.anyEquipment(p, func(e *model.EquipEffect) bool { return e.ForceAttack })
}

// EquipmentAttacksAllInRange 报告玩家的攻击是否覆盖射程内的全体玩家（「歌仙与动物」）。
func (s *Set) EquipmentAttacksAllInRange(p *model.Player) bool {
	return s.anyEquipment(p, func(e *model.EquipEffect) bool { return e.AttackAll })
}

// OptionalEquipment 返回玩家持有的「可由自己决定是否发动」的装备 id 列表，按持有顺序排列（Q5：仅怀表）。
func (s *Set) OptionalEquipment(p *model.Player) []string {
	if p == nil {
		return nil
	}
	optional := make([]string, 0, len(p.Equipment))
	for _, cardID := range p.Equipment {
		card, ok := s.Cards[cardID]
		if ok && card.Equip != nil && card.Equip.Optional {
			optional = append(optional, cardID)
		}
	}
	return optional
}

// anyEquipment 报告玩家的任一装备是否满足条件。
func (s *Set) anyEquipment(p *model.Player, match func(*model.EquipEffect) bool) bool {
	if p == nil {
		return false
	}
	for _, cardID := range p.Equipment {
		card, ok := s.Cards[cardID]
		if ok && card.Equip != nil && match(card.Equip) {
			return true
		}
	}
	return false
}
