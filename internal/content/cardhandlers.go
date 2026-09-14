package content

import "touranki-core/internal/model"

// 一次性卡的效果实现（规则 §二・博丽神社卡 / 命莲寺卡）。
//
// TODO(OPEN-3): 卡面数据未逐条收录，以下按规则正文与 Q&A 能确认的语义实现；
// 尚未实现语义的卡（永遠亭、电锯、怀表）不登记 handler，由引擎按「效果未登记」记 warn 日志并视为无效果。

// 卡牌效果用到的数值常量。
const (
	sakeHeal         = 1 // 酒：回复 1 点伤害
	servantFlyDamage = 1 // サーヴァントフライ：造成 1 点伤害（TODO(OPEN-3) 待核对卡面）
)

// Handlers 返回一次性卡的效果注册表：handler id → 处理函数。
//
// TODO(OPEN-3): 卡表补齐后逐张补登记（含守矢装备的主动效果）。
func Handlers() map[string]CardHandler {
	return map[string]CardHandler{
		HandlerHakureiSake:       handleSake,
		HandlerHakureiServantFly: handleServantFly,
		HandlerKleinjiDamageOne:  handleKleinjiDamageOne,
	}
}

// handleSake 实现博丽神社卡「酒」。
//
// 效果（Q3）：选择一名玩家回复伤害；对未受伤者使用也算「已使用效果」，数值不变。
//
// TODO(OPEN-3): 卡面写明可以指定玩家；目前由抽卡者对自己使用，待核对卡面后接入 choose_player。
func handleSake(effects Effects, _ model.Card, owner, target string) error {
	if target == "" {
		target = owner
	}
	return effects.Heal(target, sakeHeal, model.CauseCard, owner)
}

// handleServantFly 实现博丽神社卡「サーヴァントフライ」。
//
// 已知线索（规则 §四・蕾米莉亚的公开限制）：受到此卡伤害的蕾米莉亚可以向该玩家公开真实身份。
//
// TODO(OPEN-3): 伤害数值与目标选择待核对卡面；目前对目标造成 1 点伤害并授予公开许可。
func handleServantFly(effects Effects, _ model.Card, owner, target string) error {
	effects.GrantRevealPermission(target)
	return effects.Damage(target, servantFlyDamage, model.CauseCard, owner)
}

// handleKleinjiDamageOne 实现命莲寺范例卡「你其实是『ボス』吧。受到 1 点伤害。」的指示效果。
//
// 注意事项：是否遵从由收到卡者自行宣言（引擎不校验一致性，避免泄露其阵营）；
// 本 handler 只负责「遵从」时的效果。
func handleKleinjiDamageOne(effects Effects, card model.Card, owner, target string) error {
	if card.Klein == nil || card.Klein.Damage == 0 {
		return nil
	}
	return effects.Damage(target, card.Klein.Damage, model.CauseCard, owner)
}
