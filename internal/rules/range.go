package rules

import "touranki-core/internal/model"

// SlotCount 是场所格总数；射程与相邻判断都以它为上界。
const SlotCount = 6

// InRange 报告两个场所格是否互为射程内（含同一格）。
//
// 射程由「成对的 2 张场所卡」构成，共 3 组（docs/READING.md）；因此同一场所格恒为射程内。
func InRange(board model.Board, fromSlot, toSlot int) bool {
	if !validSlot(fromSlot) || !validSlot(toSlot) {
		return false
	}
	if fromSlot == toSlot {
		return true
	}
	for _, pair := range board.Ranges {
		if (pair[0] == fromSlot && pair[1] == toSlot) || (pair[0] == toSlot && pair[1] == fromSlot) {
			return true
		}
	}
	return false
}

// Adjacent 报告两个场所格是否相邻。
//
// 定义（维护者口径 2026-09-19）：「同一块地皮的另一张场所卡」——也就是同一个區域里的另一格，
// 与射程用同一组配对（`Ranges`）。八云紫「神隐」/ 博丽灵梦「夢想封印 瞬」用它：不掷骰直接换到
// 本區域的另一张卡；自己不与自己相邻（那不是移动）。
//
// 注意事项：这是从「6 格成环」的占位改过来的 —— 实物棋盘上只有三大區域的分组，没有环状相邻。
func Adjacent(board model.Board, fromSlot, toSlot int) bool {
	if !validSlot(fromSlot) || !validSlot(toSlot) || fromSlot == toSlot {
		return false
	}
	for _, pair := range board.Ranges {
		if (pair[0] == fromSlot && pair[1] == toSlot) || (pair[1] == fromSlot && pair[0] == toSlot) {
			return true
		}
	}
	return false
}

// LegalAttackTargets 返回攻击者当前攻击范围内的存活目标，按座位顺序排列。
//
// 「歌仙和动物」把范围反转为领域外；公开的八云紫在能力开启时无视领域，能攻击任意目标。
func LegalAttackTargets(g *model.Game, attacker string) []string {
	if g == nil {
		return nil
	}
	attackerPlayer := playerByID(g, attacker)
	if attackerPlayer == nil || !attackerPlayer.Alive {
		return nil
	}

	ignoreRange := g.Ruleset.Abilities && attackerPlayer.Revealed && attackerPlayer.Role == model.RoleYukari
	invertRange := !ignoreRange && attackerPlayer.HasEquipment(model.CardPoetAndAnimal)
	targets := make([]string, 0, len(g.Players))
	for _, p := range g.Players {
		if p == nil || p.ID == attacker || !p.Alive {
			continue
		}
		inRange := InRange(g.Board, attackerPlayer.Slot, p.Slot)
		if ignoreRange || (invertRange && !inRange) || (!invertRange && inRange) {
			targets = append(targets, p.ID)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	return targets
}

// validSlot 报告场所格编号是否落在棋盘范围内。
func validSlot(slot int) bool {
	return slot >= 0 && slot < SlotCount
}
