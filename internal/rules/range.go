package rules

import "touranki-core/internal/model"

// SlotCount 是场所格总数；射程与相邻判断都以它为上界。
const SlotCount = 6

// InRange 报告两个场所格是否互为射程内（含同一格）。
//
// 射程由「成对的 2 张场所卡」构成，共 3 组（DESIGN 6.3）；因此同一场所格恒为射程内。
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

// AttacksAllowed 报告当前是否允许宣言攻击。
//
// 规则依据：**第一轮是放置与相认的回合，不能攻击**（同大场地内两张场所卡之间的互殴从
// 第二轮开始）。攻击校验、强制攻击的「是否有可能攻击」判定、以及 state.turn 的
// legal_attack_targets 都走这一个判据 —— 否则会出现「不允许攻击但也不允许 pass」的死角
// （持有「火の鳥」这类强制攻击装备的玩家会卡死）。
//
// 注意事项：规则正文尚未入库（见 docs/PROGRESS.md 的 OPEN-2/场地数据一节），本轮按维护者
// 确认的口径实现；若与实物不符，只需改这里。
func AttacksAllowed(g *model.Game) bool {
	return g != nil && g.Round > 1
}

// LegalAttackTargets 返回攻击者此刻可选的攻击目标，按座位顺序排列。
//
// 参数：
//   - g *model.Game：对局状态，只读。
//   - attacker string：攻击者玩家 id。
//
// 返回值：射程内两个场所（含攻击者所在场所）中的其他存活玩家 id；攻击者不存在或已死亡时返回 nil。
//
// 注意事项：装备「歌仙与动物」时要求攻击上述全部目标，属于攻击结算的强制多目标要求（Q1），
// 目标集合本身与本函数返回值一致，由引擎决定是否全部命中。
func LegalAttackTargets(g *model.Game, attacker string) []string {
	if g == nil {
		return nil
	}
	attackerPlayer := playerByID(g, attacker)
	if attackerPlayer == nil || !attackerPlayer.Alive {
		return nil
	}

	targets := make([]string, 0, len(g.Players))
	for _, p := range g.Players {
		if p == nil || p.ID == attacker || !p.Alive {
			continue
		}
		if InRange(g.Board, attackerPlayer.Slot, p.Slot) {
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
