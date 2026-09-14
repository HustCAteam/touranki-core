package content

// Abilities 返回能力注册表：能力 id → 处理函数。
//
// TODO(Phase 7): 本步只建注册表骨架，16 名角色与装备的能力实现在此逐条登记（G-2 / G-5）。
func Abilities() map[string]AbilityHandler {
	return map[string]AbilityHandler{}
}

// Handlers 返回一次性卡与需要主动发动的装备卡的效果注册表：handler id → 处理函数。
//
// TODO(Phase 7): 已知卡的语义（酒、永遠亭、サーヴァントフライ、电锯、怀表、命莲寺卡）在此实现。
func Handlers() map[string]CardHandler {
	return map[string]CardHandler{}
}
