package model

// Place 是摆在某个场所格上的场所卡。
//
// 注意事项：本结构只描述卡面数据与摆放位置；占用者由 Player.Slot 推导
// （视角层计算），不在此重复存储，避免出现两个真源。
type Place struct {
	ID      string `json:"id"`      // 场所 id，取值见 Core README 4.6 的 place 列
	Name    string `json:"name"`    // 场所名（面向玩家的文本）
	Numbers []int  `json:"numbers"` // 该场所卡上印有的骰目号码
}

// Board 是 6 格棋盘的真值：场所排列、骰目分布与射程配对。
//
// 成员：
//   - Places：slot → 场所卡；准备阶段随机排列后不再变动。
//   - DiceMap：骰目合计 2..10 → slot；合计 7 由玩家自由选择，不在此表内。
//   - Ranges：射程配对，共 3 组；同一组的两个 slot 互为射程内。
//
// 注意事项：准备阶段结束后视为只读，engine 之外不得写入。
type Board struct {
	Places  [6]Place    `json:"places"`
	DiceMap map[int]int `json:"dice_map"`
	Ranges  [3][2]int   `json:"ranges"`
}

// PlaceAt 返回指定场所格的场所卡；slot 越界时返回零值 Place。
func (b Board) PlaceAt(slot int) Place {
	if slot < 0 || slot >= len(b.Places) {
		return Place{}
	}
	return b.Places[slot]
}
