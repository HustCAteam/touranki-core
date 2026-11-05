package engine

import (
	"sort"
	"strings"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// 合法动作枚举：把「这名玩家此刻可以提交哪些 action」从引擎自己的判定里投影出来，
// 供调用方（Server → 前端）只提供合法操作 —— 调用方不复制规则、不靠试错。
//
// 设计（与 Do / Handle 共用同一份判定）：
//   - 候选动作由状态机推导：轮到谁、走到哪一步、pending 有哪些选项、当前场所有哪些参数维度；
//   - 合法性一律由引擎自己的校验函数（validateMove / validateArea / validateAttack / ...）判定，
//     与提交时的判定是同一份代码，因此不存在「枚举说可以、提交却被拒」的第二套规则；
//   - 能力的参数形状由 handler 自己回答（在副本上试跑），这里不写死任何一张能力的参数。
//
// 注意事项：本文件不改动传入的对局真值：能力试跑一律在 model.Clone 出来的副本上进行（E-6）。

// maxAbilityParamDepth 是能力参数试跑的最大层数（目标 → 效果选项 → 卡牌）。
const maxAbilityParamDepth = 3

// LegalActions 返回该玩家此刻可以合法提交的全部 action（调用方原样回发即可）。
//
// 参数：
//   - g *model.Game：对局状态，只读；本方法不会改动它。
//   - playerID string：收件玩家 id。
//
// 返回值：可以提交的 action 列表，顺序稳定且无重复；空切片表示此刻只能等待
// （例如别人正在处理 pending 询问）。
//
// 注意事项：
//   - 返回的每一条都能被 Do / Handle 接受（同一条流水线，E-6）；
//   - 不包含 create / start / abort / state：它们不是「对局内的玩家操作」，由调用方
//     自己驱动（docs/engine.md），因此也不属于任何玩家的可提交动作。
func (e *Engine) LegalActions(g *model.Game, playerID string) []Action {
	if g == nil || playerID == "" {
		return nil
	}
	return e.newRunner(g).legalActions(playerID)
}

// legalActions 是枚举的内部实现：候选动作 + 引擎自己的校验过滤。
func (r *runner) legalActions(playerID string) []Action {
	candidates := r.candidateActions(playerID)
	legal := make([]Action, 0, len(candidates))
	for _, action := range candidates {
		if err := r.validate(action); err != nil {
			continue
		}
		legal = append(legal, action)
	}
	return legal
}

// candidateActions 按状态机推导候选动作；不能提交的会被 legalActions 的校验过滤掉。
func (r *runner) candidateActions(playerID string) []Action {
	switch r.game.Phase {
	case model.PhaseWaiting, model.PhaseFinished:
		// 未开局 / 已结束：没有属于玩家的对局内操作（start 由调用方驱动）。
		return nil
	}

	if r.game.Pending != nil {
		if r.game.Pending.Player != playerID {
			// 别人正在处理询问：此刻谁都不能提交任何 action（只能等待）。
			return nil
		}
		return r.promptActions(r.game.Pending)
	}

	if r.game.Turn.Player != playerID {
		return nil
	}

	// 公开自己的角色卡是随时随地可用的动作（validate 会按公开限制与是否已公开过滤）。
	return append(r.stepActions(playerID), Action{Type: ActionReveal, From: playerID})
}

// promptActions 枚举 pending 询问下的可选动作：每个选项一条 respond，允许放弃时再给一条 pass。
func (r *runner) promptActions(pending *model.Pending) []Action {
	actions := make([]Action, 0, len(pending.Options)+2)
	for _, option := range pending.Options {
		actions = append(actions, Action{
			Type:     ActionRespond,
			From:     pending.Player,
			PromptID: pending.ID,
			Value:    option.Value,
		})
	}
	if pending.AllowPass {
		actions = append(actions, Action{Type: ActionPass, From: pending.Player, PromptID: pending.ID})
	}
	// 询问期间当事人仍然可以公开自己的角色卡（引擎允许时由 validate 放行）。
	actions = append(actions, Action{Type: ActionReveal, From: pending.Player})
	return actions
}

// stepActions 按当前步骤枚举候选动作。
//
// 注意事项：「必须攻击」这类限制不在这里判断 —— 一条 pass 候选照样给出，由 validatePass
// 决定它此刻是否合法（否则会出现「不允许攻击但也不允许 pass」的死角）。
func (r *runner) stepActions(playerID string) []Action {
	abilities := r.abilityActions(playerID)
	cards := r.handCardActions(playerID)
	switch r.game.Turn.Step {
	case model.StepMove:
		actions := append(r.moveActions(playerID), cards...)
		return append(actions, abilities...)
	case model.StepArea:
		actions := append(r.areaActions(playerID), Action{Type: ActionPass, From: playerID})
		actions = append(actions, cards...)
		return append(actions, abilities...)
	case model.StepAttack:
		actions := append(r.attackActions(playerID), Action{Type: ActionPass, From: playerID})
		actions = append(actions, cards...)
		return append(actions, abilities...)
	case model.StepTurnStart:
		return r.abilityActions(playerID)
	}
	return nil
}

// handCardActions 枚举本人持有的命莲寺手牌。相同 id 的多张牌共享一条动作，
// 执行时只移除其中一张。
func (r *runner) handCardActions(playerID string) []Action {
	p := playerByID(r.game, playerID)
	if p == nil || !p.Alive {
		return nil
	}
	seen := make(map[string]bool, len(p.Hand))
	actions := make([]Action, 0, len(p.Hand))
	for _, cardID := range p.Hand {
		if cardID == "" || seen[cardID] {
			continue
		}
		seen[cardID] = true
		actions = append(actions, Action{Type: ActionPlayCard, From: playerID, Card: cardID})
	}
	return actions
}

// moveActions 枚举移动步骤的候选：掷骰一条 + 每个场所格一条相邻移动。
//
// 注意事项：相邻移动的资格（灵梦「夢想封印 瞬」）与「必须换到同區域的另一格」
// 都由 validateMove 判定，这里不做预筛。
func (r *runner) moveActions(playerID string) []Action {
	actions := make([]Action, 0, len(r.game.Board.Places)+1)
	actions = append(actions, Action{Type: ActionMove, From: playerID, MoveMode: MoveDice})
	for slot := range r.game.Board.Places {
		actions = append(actions, Action{
			Type:     ActionMove,
			From:     playerID,
			MoveMode: MoveAdjacent,
			Slot:     new(slot),
		})
	}
	return actions
}

// areaActions 枚举当前场所的场所行动候选（参数取值域按场所形状给出，合法性由 validateArea 判定）。
//
// 规则依据（docs/engine.md）：场所行动只能在自己所在的场所执行，各场所的参数不同：
//   - 命莲寺：抽牌进入私有手牌；玩家之后用 play_card 主动打出；
//   - 人类村落：先选卡组，抽到命莲寺卡时同样进入私有手牌；
//   - 永远亭：效果（damage / heal）× 目标玩家（含自己）；
//   - 魔法之森：夺取的装备（不给卡牌时视为已执行效果）；
//   - 博丽神社 / 守矢神社：无参数。
func (r *runner) areaActions(playerID string) []Action {
	p := playerByID(r.game, playerID)
	if p == nil {
		return nil
	}
	place := r.currentPlace(p)
	if place == "" {
		return nil
	}
	base := Action{Type: ActionArea, From: playerID, Place: place}

	switch place {
	case model.PlaceEientei:
		modes := []AreaMode{AreaDamage, AreaHeal}
		actions := make([]Action, 0, len(modes)*len(r.game.Players))
		for _, mode := range modes {
			for _, target := range r.aliveIDs() {
				action := base
				action.AreaMode = mode
				action.Target = target
				actions = append(actions, action)
			}
		}
		return actions
	case model.PlaceHumanVillage:
		actions := make([]Action, 0, 3)
		for _, deck := range []model.DeckID{model.DeckHakurei, model.DeckMoriya, model.DeckKleinji} {
			action := base
			action.Deck = deck
			actions = append(actions, action)
		}
		return actions
	case model.PlaceKleinji:
		return []Action{base}
	case model.PlaceMagicForest:
		actions := make([]Action, 0, 1+len(r.game.Players))
		actions = append(actions, base) // 未指定卡牌：视为已执行效果（规则 §二・魔法之森）
		for _, cardID := range r.otherHeldEquipment(playerID) {
			action := base
			action.Card = cardID
			actions = append(actions, action)
		}
		return actions
	}
	return []Action{base}
}

// attackActions 枚举普通单目标攻击；持有 Master Spark 时另给出显式全体攻击动作。
func (r *runner) attackActions(playerID string) []Action {
	legal := rules.LegalAttackTargets(r.game, playerID)
	if len(legal) == 0 {
		return nil
	}

	actions := make([]Action, 0, len(legal)+1)
	for _, target := range legal {
		actions = append(actions, Action{Type: ActionAttack, From: playerID, Targets: []string{target}})
	}
	player := playerByID(r.game, playerID)
	if player != nil && r.engine.content.EquipmentAttacksAllInRange(player) {
		actions = append(actions, Action{
			Type:      ActionAttack,
			From:      playerID,
			Targets:   append([]string(nil), legal...),
			AttackAll: true,
		})
	}
	return actions
}

// abilityActions 枚举此刻可以主动使用的特殊能力，每个能力的每个合法参数组合各一条。
//
// 注意事项：可用性求值复用 content.AbilityUsableNow —— 与视图的 abilities[].usable、
// 回合开始的逐个询问队列同源，避免两份判定脱节。钩子型能力（灵梦改骰、妖梦反击、
// 早苗治疗替代、小町再攻击）与纯被动型不在此列：它们由引擎在自己的结算帧里以 pending
// 询问，没有主动入口（绕过询问直接提交不是规则允许的用法，规则 §三・特殊能力）。
func (r *runner) abilityActions(playerID string) []Action {
	p := playerByID(r.game, playerID)
	if p == nil {
		return nil
	}
	role, ok := r.role(p)
	if !ok {
		return nil
	}

	actions := make([]Action, 0, len(role.Abilities))
	for _, abilityID := range role.Abilities {
		if !content.AbilityUsableNow(r.game, r.engine.content, playerID, abilityID) {
			continue
		}
		actions = append(actions, r.probeAbility(playerID, abilityID)...)
	}
	return actions
}

// probeAbility 求出一张能力此刻的全部合法参数组合。
//
// 做法：从「不带参数」开始，在副本上试跑这张能力 ——
//   - handler 报错 ⇒ 这组参数不合法，丢弃；
//   - handler 直接结算完 ⇒ 这组参数可用，收进结果；
//   - handler 挂起了属于这张能力的询问 ⇒ 按该询问的选项（引擎自己的「选项 → 能力参数」
//     映射，见 abilityParams）展开下一层参数，逐层问下去。
//
// 返回值：可以提交的能力 action；一张能力都没走通时退回「不带参数」那一条（它一定被接受，
// 引擎会按自己的流程继续询问）。
func (r *runner) probeAbility(playerID, abilityID string) []Action {
	start := Action{Type: ActionAbility, From: playerID, Ability: abilityID}
	frontier := []Action{start}
	seen := map[string]bool{paramsKey(start.Params): true}
	settled := make([]Action, 0, 8)
	asked := false

	for depth := 0; depth < maxAbilityParamDepth && len(frontier) > 0; depth++ {
		next := make([]Action, 0, len(frontier))
		for _, action := range frontier {
			pending, err := r.probe(action)
			if err != nil {
				continue
			}
			if pending == nil {
				settled = append(settled, action)
				continue
			}
			if pending.Context.Ability != abilityID {
				// 询问不属于这张能力（理论上不会发生）：无法据此推导参数，丢弃。
				continue
			}
			if pending.Context.Reason == "post_roll" {
				settled = append(settled, action)
				continue
			}
			if depth == 0 {
				asked = true
			}
			for _, option := range pending.Options {
				params, ok := abilityParams(pending, option)
				if !ok {
					continue
				}
				child := action
				child.Params = mergeParams(action.Params, params)
				key := paramsKey(child.Params)
				if seen[key] {
					continue
				}
				seen[key] = true
				next = append(next, child)
			}
		}
		frontier = next
	}

	if len(settled) == 0 && asked {
		return []Action{start}
	}
	return settled
}

// probe 在副本上试跑一次 action，报告它是否会被 Handle 接受、以及试跑后留下的 pending。
//
// 注意事项：试跑走的是 Do —— 与提交时同一条流水线（校验 + 结算）；因为跑在副本上，
// 对局真值、随机源都不会被改动（R-3：骰目仍然来自副本自己的随机源）。
func (r *runner) probe(action Action) (*model.Pending, error) {
	clone, err := r.probeClone()
	if err != nil {
		return nil, err
	}
	if _, err := r.engine.Do(clone, action); err != nil {
		return nil, err
	}
	return clone.Pending, nil
}

// probeClone 返回一份用于试跑的对局副本。
//
// 注意事项：副本不带事件日志 —— handler 不读事件，而事件是唯一会随对局变长而变大的字段
// （试跑次数与候选参数成正比，这里必须避免白拷）。
func (r *runner) probeClone() (*model.Game, error) {
	trimmed := *r.game
	trimmed.Events = nil
	return trimmed.Clone()
}

// otherAliveIDs 返回除自己以外的存活玩家 id（按座位顺序）。
func (r *runner) otherAliveIDs(self string) []string {
	ids := make([]string, 0, len(r.game.Players))
	for _, id := range r.aliveIDs() {
		if id != self {
			ids = append(ids, id)
		}
	}
	return ids
}

// otherHeldEquipment 返回其他存活玩家持有的装备卡 id（去重、保持玩家与装备顺序）。
func (r *runner) otherHeldEquipment(self string) []string {
	ids := make([]string, 0, len(r.game.Players))
	seen := make(map[string]bool, len(r.game.Players))
	for _, p := range r.game.Players {
		if p == nil || p.ID == self || !p.Alive {
			continue
		}
		for _, cardID := range p.Equipment {
			if seen[cardID] {
				continue
			}
			seen[cardID] = true
			ids = append(ids, cardID)
		}
	}
	return ids
}

// mergeParams 合并两组能力参数（extra 覆盖同名键）。
func mergeParams(base, extra map[string]string) map[string]string {
	if len(extra) == 0 {
		return base
	}
	merged := make(map[string]string, len(base)+len(extra))
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range extra {
		merged[key] = value
	}
	return merged
}

// paramsKey 把参数字典编码成稳定字符串，用于去重（map 的迭代顺序随机，必须先排序）。
func paramsKey(params map[string]string) string {
	if len(params) == 0 {
		return ""
	}
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var builder strings.Builder
	for _, key := range keys {
		builder.WriteString(key)
		builder.WriteByte('=')
		builder.WriteString(params[key])
		builder.WriteByte(';')
	}
	return builder.String()
}
