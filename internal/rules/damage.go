// Package rules 提供不持有状态的纯函数规则计算：伤害、射程与合法目标、胜利与公开条件求值。
//
// 本包只读 model 的数据，不修改对局状态（P-2）；所有函数都是确定性的（P-1）。
package rules

// Damage 计算一次攻击的骰差伤害，即 |d6 − d4|；两骰相同时为 0（攻击失败）。
func Damage(d4, d6 int) int {
	if d6 < d4 {
		return d4 - d6
	}
	return d6 - d4
}

// ApplyBonus 在已经算出的伤害上叠加装备加成（Q1：多件装备的「伤害 +○」依次累加）。
//
// 参数：
//   - damage int：骰差伤害（或「掷一颗骰子造成等量伤害」类效果的骰目）。
//   - bonus int：装备加成之和，负数按 0 处理。
//
// 返回值：加成后的伤害。
//
// 注意事项：攻击失败（骰差为 0）时调用方不应调用本函数——规则书写明「攻击失败，完全不造成伤害」，
// 因此失败不享受装备加成。
func ApplyBonus(damage, bonus int) int {
	if bonus < 0 {
		bonus = 0
	}
	return damage + bonus
}

// Heal 返回回复后的伤害计数，钳制到 0（GRAZE）。
//
// 参数：
//   - damage int：当前伤害计数。
//   - amount int：回复量，<= 0 时数值不变。
//
// 返回值：回复后的伤害计数，最小为 0。
//
// 注意事项：对伤害为 0 的角色使用回复效果不报错，视为「效果已使用但数值不变」（Q3）。
func Heal(damage, amount int) int {
	if amount <= 0 {
		return damage
	}
	if amount >= damage {
		return 0
	}
	return damage - amount
}

// RerollHeal 计算早苗「ミラクルフルーツ」重掷后的回复量：|d6 − d4| − 1，最小 0。
func RerollHeal(d4, d6 int) int {
	diff := Damage(d4, d6)
	if diff <= 0 {
		return 0
	}
	return diff - 1
}
