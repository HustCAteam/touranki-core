package rules

import "touranki-core/internal/model"

// 胜负与公开条件求值用到的阈值，全部来自规则 §一与 §四。
const (
	BossYajiumaDeathThreshold = 3  // BOSS 阵营条件：野次马阵营死亡人数下限
	KaguyaEquipmentNormal     = 4  // 辉夜：持有装备件数下限
	KaguyaEquipmentAdjust     = 3  // 辉夜（hime_kome_adjust 开启）
	KomachiKillsAdjust        = 2  // 小町：调整规则下本人攻击的击杀人数下限
	KanakoKillMinHP           = 13 // 神奈子：需要击杀的 HP 下限
	KanakoForcedRevealMaxHP   = 12 // 神奈子：击杀该 HP 以下角色时被迫公开
	RemiliaRevealMinDamage    = 9  // 蕾米莉亚：当前伤害达到 9 即可主动公开
	YukariMustRevealMinDamage = 8  // 八云紫：必须公开的伤害区间下限
	YukariMustRevealMaxDamage = 9  // 八云紫：必须公开的伤害区间上限
)

// Outcome 是一次胜负检查的结果。
//
// 成员：
//   - Winners：达成胜利条件的玩家，按座位顺序排列；阵营条件获胜时包含该阵营的全部玩家（含已死亡者）。
//   - Reason：结束原因，取值见 model.ReasonBossAllDead 等常量。
type Outcome struct {
	Winners []model.Winner
	Reason  string
}

// CampVictory 选出唯一候选阵营。整批结算同时全灭时，沿用自机全灭优先的顺序。
// 这里只处理阵营条件，达成个人条件的野次马会在终局裁决时优先获胜。
func CampVictory(jikiWiped, bossWiped bool, yajiumaDeaths int) (model.Camp, string) {
	switch {
	case jikiWiped:
		return model.CampBoss, model.ReasonJikiAllDead
	case bossWiped:
		return model.CampJiki, model.ReasonBossAllDead
	case yajiumaDeaths >= BossYajiumaDeathThreshold:
		return model.CampBoss, model.ReasonYajiumaDeaths
	default:
		return "", ""
	}
}

// Evaluate 在检查点求值胜负。
//
// 参数：
//   - g *model.Game：对局状态，只读。
//   - roles map[string]model.Role：角色表，由 content 注入（rules 不持有角色数据）。
//   - gameEnd bool：是否为终局检查点；为 true 时额外计入只在「游戏结束时」成立的条件
//     （琪露诺存活、神奈子的所在场所），依据 docs/READING.md 与规则歧义 8。
//
// 返回值：
//   - Outcome：胜者列表与结束原因。
//   - bool：是否有玩家达成胜利条件；false 时 Outcome 为零值。
//
// 注意事项：先计算达标者，再按野次马个人胜利优先裁决；不同阵营不会共享胜利。
func Evaluate(g *model.Game, roles map[string]model.Role, gameEnd bool) (Outcome, bool) {
	if g == nil {
		return Outcome{}, false
	}
	cp := &checkpoint{game: g, roles: roles, gameEnd: gameEnd}
	camp, reason := CampVictory(cp.campWipedOut(model.CampJiki), cp.campWipedOut(model.CampBoss), cp.deadCount(model.CampYajiuma))
	winners := make(map[string]bool)
	for _, p := range g.Players {
		if p != nil && cp.personalWin(p) {
			winners[p.ID] = true
		}
	}
	if camp == "" && len(winners) == 0 {
		return Outcome{}, false
	}

	// 永琳看的是邻座是否达标；不能先把阵营从候选中移除，也不能把邻座整队带入最终名单。
	cp.resolveFollow(winners, camp)
	if len(winners) > 0 {
		reason = model.ReasonYajiumaWin
	} else {
		cp.addCamp(winners, camp)
	}

	if len(winners) == 0 {
		return Outcome{}, false
	}
	return Outcome{Winners: cp.winnerList(winners), Reason: reason}, true
}

// CanReveal 报告玩家此刻能否**主动**公开真实身份（公开限制）。
//
// 参数：
//   - g *model.Game：对局状态，只读。
//   - roles map[string]model.Role：角色表。
//   - playerID string：玩家 id。
//
// 返回值：是否允许主动公开。蕾米莉亚的通常能力不受可选规则 reveal_condition 控制。
//
// 注意事项：本函数只回答「公开限制是否允许」；是否已公开、是否存活、是否轮到自己由调用方判断。
func CanReveal(g *model.Game, roles map[string]model.Role, playerID string) bool {
	p := playerByID(g, playerID)
	if p == nil {
		return false
	}
	if p.RevealPermission || (!g.Ruleset.RevealCondition && p.Role != model.RoleRemilia) {
		return true
	}
	role, ok := roles[p.Role]
	if !ok || role.Reveal == "" {
		return true
	}
	if p.HasEquipment(model.CardGungnir) && (role.Camp == model.CampJiki || p.Role == model.RoleRemilia) {
		return true
	}
	switch role.Reveal {
	case model.RevealYoumuDamage:
		return youmuDamageAllowsReveal(p.Damage)
	case model.RevealRemiliaDamage:
		return p.Damage >= RemiliaRevealMinDamage
	case model.RevealYukariDamage:
		return true // 八云紫只有强制公开，没有主动公开限制
	case model.RevealKanakoLimit:
		return kanakoCanReveal(g, p)
	}
	return true
}

// MustReveal 报告玩家此刻是否**必须**公开真实身份（强制公开）。
//
// 触发来源：八云紫的伤害为 8~9；八坂神奈子以攻击击杀了 HP 12 以下的角色。
//
// 注意事项：仅当 reveal_condition 开关开启时生效；已公开的玩家返回 false。
func MustReveal(g *model.Game, roles map[string]model.Role, playerID string) bool {
	if g == nil || !g.Ruleset.RevealCondition {
		return false
	}
	p := playerByID(g, playerID)
	if p == nil || p.Revealed {
		return false
	}
	role, ok := roles[p.Role]
	if !ok {
		return false
	}
	switch role.Reveal {
	case model.RevealYukariDamage:
		return p.Damage >= YukariMustRevealMinDamage && p.Damage <= YukariMustRevealMaxDamage
	case model.RevealKanakoLimit:
		return kanakoMustReveal(p)
	}
	return false
}

// checkpoint 缓存一次胜负求值所需的只读派生数据。
type checkpoint struct {
	game    *model.Game
	roles   map[string]model.Role
	gameEnd bool
}

// roleOf 返回玩家的角色卡数据；角色 id 未登记时返回 false。
func (cp *checkpoint) roleOf(p *model.Player) (model.Role, bool) {
	role, ok := cp.roles[p.Role]
	return role, ok
}

// personalWin 求值一名玩家的个人胜利条件；阵营条件与跟随型条件不在此处理。
func (cp *checkpoint) personalWin(p *model.Player) bool {
	role, ok := cp.roleOf(p)
	if !ok {
		return false
	}
	switch role.WinCond {
	case model.WinCirnoSurvive:
		// 「活到游戏结束」：只有终局检查点才成立。
		return cp.gameEnd && p.Alive
	case model.WinKaguyaEquipment:
		return len(p.Equipment) >= cp.kaguyaThreshold()
	case model.WinKomachiKills:
		return cp.komachiQualifiedKill(p)
	case model.WinKanakoHpKill:
		return cp.kanakoKilledTarget(p) || (cp.gameEnd && cp.kanakoAtShrine(p))
	case model.WinParseeFirstOrTwo:
		return cp.parseeDiedFirst(p) || cp.parseeLastTwo(p)
	}
	return false
}

// kaguyaThreshold 返回辉夜需要的装备件数（受 hime_kome_adjust 影响）。
func (cp *checkpoint) kaguyaThreshold() int {
	if cp.game.Ruleset.HimeKomeApplies(len(cp.game.Players)) {
		return KaguyaEquipmentAdjust
	}
	return KaguyaEquipmentNormal
}

// deadCount 返回某阵营的死亡人数。
func (cp *checkpoint) deadCount(camp model.Camp) int {
	count := 0
	for _, p := range cp.game.Players {
		if p == nil || p.Alive {
			continue
		}
		if role, ok := cp.roleOf(p); ok && role.Camp == camp {
			count++
		}
	}
	return count
}

// campWipedOut 报告某阵营是否已经全灭；该阵营没有任何玩家时返回 false。
func (cp *checkpoint) campWipedOut(camp model.Camp) bool {
	total := 0
	for _, p := range cp.game.Players {
		if p == nil {
			continue
		}
		role, ok := cp.roleOf(p)
		if !ok || role.Camp != camp {
			continue
		}
		total++
		if p.Alive {
			return false
		}
	}
	return total > 0
}

// aliveCount 返回仍存活（未退场）的玩家数。
func (cp *checkpoint) aliveCount() int {
	count := 0
	for _, p := range cp.game.Players {
		if p != nil && p.Alive {
			count++
		}
	}
	return count
}

// addCamp 把某阵营的全部玩家（含已死亡者）加入胜者集合。
func (cp *checkpoint) addCamp(winners map[string]bool, camp model.Camp) {
	for _, p := range cp.game.Players {
		if p == nil {
			continue
		}
		if role, ok := cp.roleOf(p); ok && role.Camp == camp {
			winners[p.ID] = true
		}
	}
}

// winnerList 把胜者集合按座位顺序整理成结果列表。
func (cp *checkpoint) winnerList(winners map[string]bool) []model.Winner {
	list := make([]model.Winner, 0, len(winners))
	for _, p := range cp.game.Players {
		if p == nil || !winners[p.ID] {
			continue
		}
		camp := model.Camp("")
		if role, ok := cp.roleOf(p); ok {
			camp = role.Camp
		}
		list = append(list, model.Winner{Player: p.ID, Camp: camp})
	}
	return list
}

// kanakoKilledTarget 报告神奈子是否曾以自己的攻击击杀 HP 13 以上的角色。
func (cp *checkpoint) kanakoKilledTarget(p *model.Player) bool {
	for _, kill := range p.Kills {
		if kill.HP >= KanakoKillMinHP {
			return true
		}
	}
	return false
}

// kanakoAtShrine 报告终局时神奈子是否满足守矢神社场所条件。
// 位于神社本身是基础胜利条件；能力开启、未被强制公开且持有扩展御柱时，扩大到神社所在领域。
func (cp *checkpoint) kanakoAtShrine(p *model.Player) bool {
	shrine, ok := cp.game.Board.SlotOf(model.PlaceMoriya)
	if !ok {
		return false
	}
	if p.Slot == shrine {
		return true
	}
	role, ok := cp.roleOf(p)
	if !ok ||
		!cp.game.Ruleset.Abilities ||
		!hasAbility(role, model.AbilityKanakoKamiNoKayu) ||
		p.ForcedReveal ||
		!p.HasEquipment(model.CardExpandedOnbashira) {
		return false
	}
	return InRange(cp.game.Board, p.Slot, shrine)
}

// komachiQualifiedKill 在调整规则下只计本人攻击击杀数；通常规则看每次击杀前的退场人数。
func (cp *checkpoint) komachiQualifiedKill(p *model.Player) bool {
	count := len(cp.game.Players)
	if cp.game.Ruleset.HimeKomeApplies(count) {
		return p.KillCount() >= KomachiKillsAdjust
	}
	threshold := count / 3
	for _, kill := range p.Kills {
		if kill.PriorDeaths >= threshold {
			return true
		}
	}
	return false
}

// hasAbility 报告角色能力表里是否登记了给定能力 id。
func hasAbility(role model.Role, abilityID string) bool {
	for _, id := range role.Abilities {
		if id == abilityID {
			return true
		}
	}
	return false
}

// parseeDiedFirst 报告帕露西是否为对局中第一个死亡的角色。
func (cp *checkpoint) parseeDiedFirst(p *model.Player) bool {
	if p.Alive {
		return false
	}
	for _, event := range cp.game.Events {
		if event.Type == model.EventDied {
			return event.Data.Player == p.ID
		}
	}
	return false
}

// parseeLastTwo 报告是否「未死亡的角色只剩下帕露西与另外 1 人」。
func (cp *checkpoint) parseeLastTwo(p *model.Player) bool {
	return p.Alive && cp.aliveCount() == 2
}

// resolveFollow 按固定座位跟随达标的个人或候选阵营成员，不跳过死者。
func (cp *checkpoint) resolveFollow(winners map[string]bool, camp model.Camp) {
	players := cp.game.Players
	for changed := true; changed; {
		changed = false
		for i, p := range players {
			if p == nil || winners[p.ID] {
				continue
			}
			if role, ok := cp.roleOf(p); !ok || role.WinCond != model.WinEirinFollow {
				continue
			}
			// 默认右手边是前一席；使用「壺中の天地」后改为左手边（后一席）。
			target := (i + len(players) - 1) % len(players)
			if p.Uses(model.AbilityEirinChuutenNoTenchi) > 0 {
				target = (i + 1) % len(players)
			}
			neighbor := players[target]
			if neighbor != nil && (winners[neighbor.ID] || camp != "" && cp.roles[neighbor.Role].Camp == camp) {
				winners[p.ID] = true
				changed = true
			}
		}
	}
}

// youmuDamageAllowsReveal 报告妖梦的伤害是否属于可主动公开的集合 4,5,6,8,9。
func youmuDamageAllowsReveal(damage int) bool {
	switch damage {
	case 4, 5, 6, 8, 9:
		return true
	}
	return false
}

// kanakoCanReveal 报告神奈子此刻能否主动公开：仅限自己回合开始、且装备着オンバシラ。
func kanakoCanReveal(g *model.Game, p *model.Player) bool {
	if g.Turn.Player != p.ID || g.Turn.Step != model.StepTurnStart {
		return false
	}
	return p.HasEquipment(model.CardExpandedOnbashira)
}

// kanakoMustReveal 报告神奈子是否因攻击击杀 HP 12 以下的角色而必须公开。
func kanakoMustReveal(p *model.Player) bool {
	for _, kill := range p.Kills {
		if kill.HP <= KanakoForcedRevealMaxHP {
			return true
		}
	}
	return false
}

// playerByID 返回玩家指针；对局或玩家不存在时返回 nil。
func playerByID(g *model.Game, playerID string) *model.Player {
	if g == nil {
		return nil
	}
	for _, p := range g.Players {
		if p != nil && p.ID == playerID {
			return p
		}
	}
	return nil
}
