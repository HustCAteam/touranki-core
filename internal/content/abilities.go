package content

import (
	"errors"

	"touranki-core/internal/model"
)

// ErrIllegalAbility 表示能力参数不合法或时机不符；core 会把它映射成 ILLEGAL_ACTION。
var ErrIllegalAbility = errors.New("content: illegal ability")

// 能力效果用到的数值常量。
const (
	lifeGameDamage   = 7 // 永琳「生命遊戯」：把目标的伤害变为 7
	higanSelfDamage  = 2 // 小町「ヒガンル トゥール」：追加自伤 2
	parseeHealAmount = 1 // 帕露希「嫉妒」：回复 1 点
)

// Abilities 返回能力注册表：能力 id → 登记信息（G-2 / DESIGN §5.1 的触发器一览）。
//
// 注意事项：被动能力的生效点在引擎与 rules 的对应位置；这里登记它们只是为了让
// 「角色是否拥有该能力」可被查询（例如琪露诺的强制攻击、辉夜的全拿）。
//
// TODO(Phase 7B): 自机 5 人与 BOSS 5 人的主动能力在 abilities_jiki.go / abilities_boss.go 里登记。
func Abilities() map[string]AbilitySpec {
	return map[string]AbilitySpec{
		// 野次马。
		AbilityCirnoDiamondBlizzard: {
			Usage:   UsageUnlimited,
			Passive: true, // 公开身份后在攻击步骤强制攻击（引擎查询）
		},
		AbilityCirnoFreezeAtmosphere: {
			Usage:   UsageUnlimited,
			Passive: true, // 受到致命伤害且伤害 >= 9 时自动公开并归零（引擎伤害路径）
		},
		AbilityKaguyaKinkakuji: {
			Usage:   UsageUnlimited,
			Passive: true, // 击杀时全拿装备（引擎死亡结算）
		},
		AbilityKomachiHiganRetour: {
			Usage:   UsageUnlimited,
			Handler: handleKomachiHiganRetour, // 攻击后由引擎询问
		},
		AbilityEirinLifeGame: {
			Usage:     UsageOnce,
			TurnStart: true,
			Handler:   handleEirinLifeGame,
		},
		AbilityEirinRisingGame: {
			Usage:   UsageUnlimited,
			Passive: true, // 「永遠亭」的免疫 / 同受（卡牌结算处理）
		},
		AbilityEirinChuutenNoTenchi: {
			Usage:     UsageOnce,
			TurnStart: true,
			Handler:   handleEirinChuutenNoTenchi,
		},
		AbilityKanakoKamiNoKayu: {
			Usage:   UsageUnlimited,
			Passive: true, // 胜利条件追加（rules 求值）
		},
		AbilityParseeJealousy: {
			Usage:     UsagePerTurn,
			TurnStart: true,
			Handler:   handleParseeJealousy,
			Available: parseeJealousyAvailable,
		},

		// 自机（被动部分：生效点在引擎，登记后即可被查询）。
		AbilityReimuDreamSealFlash: {
			Usage:   UsageOnce,
			Passive: true, // 移动时可换成相邻移动：由引擎按使用次数放行并记次
		},

		// BOSS（被动部分）。
		AbilityRemiliaVampireFantasy: {
			Usage:   UsageUnlimited,
			Passive: true, // 以攻击造成伤害时自回 2（引擎伤害路径）
		},
		AbilityYukariShinobi: {
			Usage:   UsageUnlimited,
			Passive: true, // 移动时可换成相邻移动
		},
		AbilityNueUnknownSeed: {
			Usage:   UsageUnlimited,
			Passive: true, // 命莲寺卡可任意撒谎；未公开也可使用能力
		},
	}
}

// Handlers 返回一次性卡与需要主动发动的装备卡的效果注册表：handler id → 处理函数。
//
// TODO(Phase 7B): 酒、永遠亭、サーヴァントフライ、电锯、怀表、命莲寺卡的语义在此实现。
func Handlers() map[string]CardHandler {
	return map[string]CardHandler{}
}

// alivePlayerIDs 返回按座位顺序排列的存活玩家 id（供成对象的能力使用）。
func alivePlayerIDs(game *model.Game) []string {
	if game == nil {
		return nil
	}
	ids := make([]string, 0, len(game.Players))
	for _, p := range game.Players {
		if p != nil && p.Alive {
			ids = append(ids, p.ID)
		}
	}
	return ids
}
