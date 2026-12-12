package content

import (
	"fmt"

	"touranki-core/internal/model"
)

// winConditionTexts 是各角色胜利条件的玩家可见文本（来源：规则 §一 与 §四）。
//
// 注意事项：文本按角色 id 索引，与 model.Role.WinCond 的求值器 id 一一对应（G-6：面向玩家的文本集中在此）。
var winConditionTexts = map[string]string{
	model.RoleCirno:   "活到游戏结束",
	model.RoleKaguya:  "持有 4 件以上装备品",
	model.RoleEirin:   "你右手边的玩家获胜",
	model.RoleKanako:  "以自己的攻击使最大 HP 13 以上的角色死亡，或游戏结束时位于守矢神社",
	model.RoleParsee:  "你最先死亡，或存活到场上只剩 2 人",
	model.RoleReimu:   "消灭 BOSS 阵营的全部成员",
	model.RoleMarisa:  "消灭 BOSS 阵营的全部成员",
	model.RoleSakuya:  "消灭 BOSS 阵营的全部成员",
	model.RoleYoumu:   "消灭 BOSS 阵营的全部成员",
	model.RoleSanae:   "消灭 BOSS 阵营的全部成员",
	model.RoleRemilia: "消灭自机阵营的全部成员，或使野次马阵营死亡 3 人以上",
	model.RoleYuyuko:  "消灭自机阵营的全部成员，或使野次马阵营死亡 3 人以上",
	model.RoleYukari:  "消灭自机阵营的全部成员，或使野次马阵营死亡 3 人以上",
	model.RoleUtsuho:  "消灭自机阵营的全部成员，或使野次马阵营死亡 3 人以上",
	model.RoleNue:     "消灭自机阵营的全部成员，或使野次马阵营死亡 3 人以上",
}

// WinConditionText 返回角色的胜利条件文本。
//
// 参数：
//   - roleID string：角色 id。
//   - rs model.Ruleset：本局规则开关——选择规则「辉夜道具数改 3 / 小町杀害数改 2」会改写对应角色的文本（G-1）。
//   - playerCount int：本局人数（该选择规则限定 3~5 人生效）。
//
// 返回值：玩家可见的胜利条件文本；角色未登记时返回空串。
func WinConditionText(roleID string, rs model.Ruleset, playerCount int) string {
	switch roleID {
	case model.RoleKaguya:
		if rs.HimeKomeApplies(playerCount) {
			return "持有 3 件以上装备品"
		}
	case model.RoleKomachi:
		if rs.HimeKomeApplies(playerCount) {
			return "以自己的攻击使至少 2 名角色死亡"
		}
		return fmt.Sprintf("至少 %d 名角色死亡后，以自己的攻击使任意角色死亡", playerCount/3)
	}
	return winConditionTexts[roleID]
}

// PlayerWinConditionText 在角色原有条件上计入本局已发动的能力。
func PlayerWinConditionText(g *model.Game, p *model.Player) string {
	if p.Role == model.RoleEirin && p.Uses(model.AbilityEirinChuutenNoTenchi) > 0 {
		return "你左手边的玩家获胜"
	}
	return WinConditionText(p.Role, g.Ruleset, len(g.Players))
}
