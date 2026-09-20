package rules_test

import (
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// fixedBoard 是 G-7 要求的固定棋盘：与 content/places.go 的占位默认值无关，
// 测试只依赖这份写死的场所排列与射程配对。
func fixedBoard() model.Board {
	return model.Board{
		Places: [6]model.Place{
			{ID: model.PlaceHumanVillage, Name: "人类村落", Numbers: []int{3, 9}},
			{ID: model.PlaceHakurei, Name: "博丽神社", Numbers: []int{2, 8}},
			{ID: model.PlaceKleinji, Name: "命莲寺", Numbers: []int{4, 10}},
			{ID: model.PlaceMoriya, Name: "守矢神社", Numbers: []int{5, 11}},
			{ID: model.PlaceEientei, Name: "永远亭", Numbers: []int{6, 12}},
			{ID: model.PlaceMagicForest, Name: "魔法之森", Numbers: []int{1, 13}},
		},
		// 三大區域的真实配对（与 content.Ranges 一致）；上面的号码是夹具用的合成值。
		Ranges: [3][2]int{{2, 3}, {1, 4}, {0, 5}},
	}
}

// fixedRoles 是固定的角色表快照：阵营 / HP / 胜利条件 / 公开限制按规则 §四 抄录，
// 用于验证 rules 的求值分支（content/roles.go 会提供生产用的同一份数据）。
func fixedRoles() map[string]model.Role {
	return map[string]model.Role{
		model.RoleCirno:   {ID: model.RoleCirno, Name: "琪露诺", Camp: model.CampYajiuma, HP: 9, WinCond: model.WinCirnoSurvive},
		model.RoleKaguya:  {ID: model.RoleKaguya, Name: "蓬莱山辉夜", Camp: model.CampYajiuma, HP: 10, WinCond: model.WinKaguyaEquipment},
		model.RoleKomachi: {ID: model.RoleKomachi, Name: "小野塚小町", Camp: model.CampYajiuma, HP: 11, WinCond: model.WinKomachiKills},
		model.RoleEirin:   {ID: model.RoleEirin, Name: "八意永琳", Camp: model.CampYajiuma, HP: 8, WinCond: model.WinEirinFollow},
		model.RoleKanako:  {ID: model.RoleKanako, Name: "八坂神奈子", Camp: model.CampYajiuma, HP: 12, WinCond: model.WinKanakoHpKill, Reveal: model.RevealKanakoLimit, Abilities: []string{model.AbilityKanakoKamiNoKayu}},
		model.RoleParsee:  {ID: model.RoleParsee, Name: "水桥帕露希", Camp: model.CampYajiuma, HP: 11, WinCond: model.WinParseeFirstOrTwo},

		model.RoleReimu:  {ID: model.RoleReimu, Name: "博丽灵梦", Camp: model.CampJiki, HP: 11, WinCond: model.WinJikiCamp},
		model.RoleMarisa: {ID: model.RoleMarisa, Name: "雾雨魔理沙", Camp: model.CampJiki, HP: 12, WinCond: model.WinJikiCamp},
		model.RoleSakuya: {ID: model.RoleSakuya, Name: "十六夜咲夜", Camp: model.CampJiki, HP: 14, WinCond: model.WinJikiCamp},
		model.RoleYoumu:  {ID: model.RoleYoumu, Name: "魂魄妖梦", Camp: model.CampJiki, HP: 13, WinCond: model.WinJikiCamp, Reveal: model.RevealYoumuDamage},
		model.RoleSanae:  {ID: model.RoleSanae, Name: "东风谷早苗", Camp: model.CampJiki, HP: 11, WinCond: model.WinJikiCamp},

		model.RoleRemilia: {ID: model.RoleRemilia, Name: "蕾米莉亚・斯卡蕾特", Camp: model.CampBoss, HP: 13, WinCond: model.WinBossCamp, Reveal: model.RevealRemiliaDamage},
		model.RoleYuyuko:  {ID: model.RoleYuyuko, Name: "西行寺幽幽子", Camp: model.CampBoss, HP: 14, WinCond: model.WinBossCamp},
		model.RoleYukari:  {ID: model.RoleYukari, Name: "八云紫", Camp: model.CampBoss, HP: 12, WinCond: model.WinBossCamp, Reveal: model.RevealYukariDamage},
		model.RoleUtsuho:  {ID: model.RoleUtsuho, Name: "灵乌路空", Camp: model.CampBoss, HP: 11, WinCond: model.WinBossCamp},
		model.RoleNue:     {ID: model.RoleNue, Name: "封兽鵺", Camp: model.CampBoss, HP: 11, WinCond: model.WinBossCamp},
	}
}

// newGame 用固定棋盘构造一个对局；玩家顺序即座位顺序。
func newGame(players ...*model.Player) *model.Game {
	return &model.Game{
		ID:      "g-1",
		Phase:   model.PhaseRunning,
		Players: players,
		Board:   fixedBoard(),
		Round:   1,
	}
}

// newPlayer 构造一名存活玩家；slot 为所在场所格编号。
func newPlayer(id, role string, seat, slot int) *model.Player {
	return &model.Player{ID: id, Name: id, Seat: seat, Alive: true, Role: role, Slot: slot}
}

// kill 把玩家标记为退场，并追加一条 died 事件（帕露希的「最先死亡」依据事件顺序判定）。
func kill(g *model.Game, id string) {
	for _, p := range g.Players {
		if p.ID == id {
			p.Alive = false
		}
	}
	g.Events = append(g.Events, model.Event{
		Seq:        int64(len(g.Events) + 1),
		Type:       model.EventDied,
		Visibility: model.VisibilityPublic,
		Data:       model.EventData{Player: id},
	})
}

// winnerIDs 把胜者列表压成玩家 id 切片，便于断言顺序与集合；无人获胜时返回 nil。
func winnerIDs(outcome rules.Outcome) []string {
	if len(outcome.Winners) == 0 {
		return nil
	}
	ids := make([]string, 0, len(outcome.Winners))
	for _, w := range outcome.Winners {
		ids = append(ids, w.Player)
	}
	return ids
}
