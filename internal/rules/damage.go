// Package rules 提供不持有状态的纯函数规则计算：伤害、射程与合法目标、胜利与公开条件求值。
//
// 本包只读 model 的数据，不修改对局状态（P-2）；所有函数都是确定性的（P-1）。
package rules

// Damage 计算基础骰差 |d6 − d4|；同点基础值为 0，仍可叠加装备。
func Damage(d4, d6 int) int {
	if d6 < d4 {
		return d4 - d6
	}
	return d6 - d4
}

// ApplyBonus 在已经算出的伤害上叠加装备修正，并把最终值钳制到 0。
func ApplyBonus(damage, bonus int) int {
	damage += bonus
	if damage < 0 {
		return 0
	}
	return damage
}

// AttackTaken 逐目标应用攻击免疫与承伤装备，不改变其他目标的基础伤害。
func AttackTaken(amount, modifier int, immune bool) int {
	if immune {
		return 0
	}
	return ApplyBonus(amount, modifier)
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
