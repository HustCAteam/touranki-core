package content

import (
	"errors"

	"touranki-core/internal/model"
)

// ErrIllegalAbility 表示能力参数不合法或时机不符；core 会把它映射成 ILLEGAL_ACTION。
var ErrIllegalAbility = errors.New("content: illegal ability")

// 能力效果用到的数值常量。
const (
	lifeGameDamage       = 7 // 永琳「生命遊戯」：把目标的伤害变为 7
	higanSelfDamage      = 2 // 小町「ヒガンル トゥール」：追加自伤 2
	parseeHealAmount     = 1 // 帕露西「嫉妒」：回复 1 点
	megaFlareDamage      = 1 // 空「メガフレア」：对场所上全体造成 1 点伤害
	nuclearRampageDamage = 3 // 空「核反应失控」：对场所上全体造成 3 点伤害
	ryuujiBowAmount      = 1 // 鵺「源三位赖政之弓」：造成或回复 1 点
)

// Abilities 返回能力注册表：能力 id → 登记信息（G-2 / docs/READING.md 的触发器一览）。
//
// 注意事项：被动能力的生效点在引擎与 rules 的对应位置；这里登记它们只是为了让
// 「角色是否拥有该能力」可被查询（例如琪露诺的强制攻击、辉夜的全拿）。
func Abilities() map[string]AbilitySpec {
	return map[string]AbilitySpec{
		// 野次马。
		AbilityCirnoDiamondBlizzard: {
			Usage:   UsageUnlimited,
			Passive: true, // 公开身份后在攻击步骤强制攻击（引擎查询）
		},
		AbilityCirnoFreezeAtmosphere: {
			Usage:   UsageUnlimited,
			Handler: handleCirnoFreezeAtmosphere, // 达到 9 点伤害时由死亡帧询问
		},
		AbilityKaguyaKinkakuji: {
			Usage:   UsageUnlimited,
			Passive: true, // 任何玩家死亡时可取一件装备；自己击杀时可全取（引擎死亡结算）
		},
		AbilityKomachiHiganRetour: {
			Usage:   UsageUnlimited,
			Handler: handleKomachiHiganRetour, // 攻击后由引擎询问
		},
		AbilityEirinLifeGame: {
			Usage:   UsageOnce,
			OwnTurn: true,
			Handler: handleEirinLifeGame,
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

		// 自机（主动部分）。
		AbilityReimuDreamSeal: {
			Usage:   UsageOnce,
			Handler: handleReimuDreamSeal, // 攻击帧的掷骰后钩子询问
		},
		AbilityMarisaMasterSpark: {
			Usage:     UsagePerTurn,
			TurnStart: true,
			Handler:   handleMarisaMasterSpark,
			Available: marisaMasterSparkAvailable,
		},
		AbilitySakuyaEternalMeek: {
			Usage:     UsageOnce,
			TurnStart: true,
			Handler:   handleSakuyaEternalMeek,
		},
		AbilityYoumuSatelliteSlash: {
			Usage:   UsageUnlimited,
			Handler: handleYoumuSatelliteSlash, // 伤害帧的受击钩子询问
		},
		AbilitySanaeMiracleFruit: {
			Usage:   UsageUnlimited,
			Handler: handleSanaeMiracleFruit, // 攻击结算中以等量回复替代普通攻击
		},
		AbilityReimuDreamSealFlash: {
			Usage:   UsageOnce,
			Passive: true, // 移动时可换成相邻移动：由引擎按使用次数放行并记次
		},

		// BOSS（主动部分）。
		AbilityYuyukoBloom: {
			Usage:     UsagePerTurn,
			OwnTurn:   true,
			Handler:   handleYuyukoBloom,
			Available: anyPlayerDead,
		},
		AbilityUtsuhoMegaFlare: {
			Usage:   UsagePerTurn,
			OwnTurn: true,
			Handler: handleUtsuhoMegaFlare,
		},
		AbilityUtsuhoNuclearRampage: {
			Usage:   UsageOnce,
			OwnTurn: true,
			Handler: handleUtsuhoNuclearRampage,
		},
		AbilityNueRyuujiBow: {
			Usage:   UsagePerTurn,
			OwnTurn: true,
			Handler: handleNueRyuujiBow,
		},

		// BOSS（被动部分）。
		AbilityRemiliaVampireFantasy: {
			Usage:   UsageUnlimited,
			Passive: true, // 攻击结算后，每实际伤害一名其他玩家回复 2
		},
		AbilityYukariShinobi: {
			Usage:   UsageUnlimited,
			Passive: true, // 攻击无视领域与射程
		},
		AbilityNueUnknownSeed: {
			Usage:   UsageUnlimited,
			Passive: true, // 即使未公开也可不遵循命莲寺卡，不放行其他技能
		},
	}
}

// anyPlayerDead 报告是否已经有玩家退场（幽幽子「開花」的可用条件）。
func anyPlayerDead(game *model.Game, _ string) bool {
	return deadPlayerCount(game) > 0
}

// CanUseRoleSkills 判断角色技能的通用门槛。命莲寺豁免和濒死公开自救由各自的结算窗口处理。
func CanUseRoleSkills(g *model.Game, p *model.Player) bool {
	return g != nil && g.Ruleset.Abilities && p != nil && p.Alive && p.Revealed
}

// AbilityUsableNow 求值某玩家此刻能否**主动**使用某能力，供视图层计算 abilities[].usable
// （docs/engine.md），也与引擎侧的询问队列同源（engine.turnStartAbilities 复用本函数）。
//
// 参数：
//   - g *model.Game：对局状态，只读。
//   - set *Set：内容集合（角色表与能力注册表）。
//   - playerID string：能力拥有者的玩家 id。
//   - abilityID string：能力 id。
//
// 返回值：是否可主动使用。
//
// 注意事项：求值含规则开关（abilities）、公开要求、拥有关系、
// 次数与时机窗口、附加可用条件；引擎钩子型（非 TurnStart 的主动能力）与纯被动型恒为
// false——它们的发动时机由引擎以 pending 询问，不提供主动入口（规则 §三・特殊能力）。
func AbilityUsableNow(g *model.Game, set *Set, playerID, abilityID string) bool {
	p := findPlayer(g, playerID)
	if !CanUseRoleSkills(g, p) || set == nil || !roleHasAbility(set, p.Role, abilityID) {
		return false
	}
	spec, ok := set.AbilitySpec(abilityID)
	if !ok || spec.Handler == nil || (!spec.TurnStart && !spec.OwnTurn) {
		return false
	}
	if g.Phase != model.PhaseRunning || g.Pending != nil || g.Turn.Player != playerID {
		return false
	}
	if spec.TurnStart && g.Turn.Step != model.StepTurnStart {
		return false
	}
	if spec.OwnTurn && (g.Turn.Step == model.StepTurnStart || g.Turn.Step == model.StepTurnEnd) {
		return false
	}
	if spec.Usage == UsageOnce || spec.Usage == UsagePerTurn {
		if p.Uses(abilityID) > 0 {
			return false
		}
	}
	if spec.Available != nil && !spec.Available(g, playerID) {
		return false
	}
	switch abilityID {
	case AbilityMarisaMasterSpark, AbilitySakuyaEternalMeek, AbilityNueRyuujiBow:
		for _, other := range g.Players {
			if other != nil && other != p && other.Alive {
				return true
			}
		}
		return false
	}
	return true
}

// roleHasAbility 报告角色的能力表里是否登记了给定能力 id。
func roleHasAbility(set *Set, roleID, abilityID string) bool {
	role, ok := set.Role(roleID)
	if !ok {
		return false
	}
	for _, id := range role.Abilities {
		if id == abilityID {
			return true
		}
	}
	return false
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
