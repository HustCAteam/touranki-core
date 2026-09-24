package content

import (
	"fmt"

	"touranki-core/internal/model"
)

// handleParseeJealousy 实现帕露西「花咲爷『華やかなる仁者への嫉妬』」（规则 §四）。
//
// 效果：自己的伤害不是全体角色中最低时，在自己回合开始时回复 1 点伤害（每回合一次）。
func handleParseeJealousy(effects Effects, owner string, _ map[string]string) error {
	self := effects.Player(owner)
	if self == nil {
		return fmt.Errorf("%w: parsee jealousy: owner %q", ErrIllegalAbility, owner)
	}
	if hasLowerDamage(effects.Game(), self) {
		effects.AddUse(AbilityParseeJealousy)
		return effects.Heal(owner, parseeHealAmount, model.CauseAbility, owner)
	}
	return fmt.Errorf("%w: parsee jealousy: damage is the lowest", ErrIllegalAbility)
}

// handleEirinChuutenNoTenchi 实现永琳「天丸『壺中の天地』」（规则 §四）。
//
// 效果：把胜利条件改为「左手边的玩家获胜」，仅在自己回合开始时可用（1 次）。
// 求值实现在 rules/win.go，这里只记使用次数。
func handleEirinChuutenNoTenchi(effects Effects, owner string, _ map[string]string) error {
	effects.AddUse(AbilityEirinChuutenNoTenchi)
	return nil
}

// handleEirinLifeGame 实现永琳「苏活『生命游戏』」（1 次）。
//
// 效果：在自己的回合内把 1 名角色的伤害值变为 7。
func handleEirinLifeGame(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		return effects.AskPlayer(owner, AbilityEirinLifeGame,
			"选择 1 名角色，把其伤害值变为 7", alivePlayerIDs(effects.Game()))
	}
	player := effects.Player(target)
	if player == nil || !player.Alive {
		return fmt.Errorf("%w: eirin life game: target %q", ErrIllegalAbility, target)
	}
	effects.AddUse(AbilityEirinLifeGame)
	return effects.SetDamage(target, lifeGameDamage, model.CauseAbility, owner)
}

// handleCirnoFreezeAtmosphere 公开琪露诺并把伤害值重置为 0。
func handleCirnoFreezeAtmosphere(effects Effects, owner string, _ map[string]string) error {
	player := effects.Player(owner)
	if player == nil || !player.Alive || player.Damage < 9 {
		return fmt.Errorf("%w: freeze atmosphere: owner %q", ErrIllegalAbility, owner)
	}
	effects.AddUse(AbilityCirnoFreezeAtmosphere)
	if !player.Revealed {
		if err := effects.Reveal(owner); err != nil {
			return err
		}
	}
	return effects.Heal(owner, player.Damage, model.CauseAbility, owner)
}

// handleKomachiHiganRetour 实现小町「死神『ヒガンル トゥール』」（规则 §四）。
//
// 效果：攻击之后可以对自己追加 2 点伤害，然后仅对同一名目标再攻击一次。
// 触发点在引擎攻击帧结算后（由引擎询问），因此这里直接执行两步效果。
func handleKomachiHiganRetour(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	player := effects.Player(owner)
	if player == nil || !player.Alive || target == "" {
		return fmt.Errorf("%w: higan retour: owner %q target %q", ErrIllegalAbility, owner, target)
	}
	targetPlayer := effects.Player(target)
	if targetPlayer == nil || !targetPlayer.Alive {
		return fmt.Errorf("%w: higan retour: target %q is gone", ErrIllegalAbility, target)
	}

	effects.AddUse(AbilityKomachiHiganRetour)
	// 自伤 2：若因此死亡，死亡结算优先，不再进行第二次攻击（歧义 6）。
	if err := effects.Damage(owner, higanSelfDamage, model.CauseAbility, owner); err != nil {
		return err
	}
	self := effects.Player(owner)
	if self == nil || !self.Alive || self.Damage >= roleHPOf(self.Role) {
		return nil
	}
	return effects.CounterAttack(owner, target)
}

// roleHPOf 返回角色 HP；角色未登记时返回 0（视为不会因伤害死亡）。
func roleHPOf(roleID string) int {
	role, ok := Roles()[roleID]
	if !ok {
		return 0
	}
	return role.HP
}

// hasLowerDamage 报告除 self 之外是否有人伤害更低（帕露西的条件：自己的伤害不是全体最低）。
func hasLowerDamage(game *model.Game, self *model.Player) bool {
	if game == nil {
		return false
	}
	for _, p := range game.Players {
		if p == nil || p.ID == self.ID || !p.Alive {
			continue
		}
		if p.Damage < self.Damage {
			return true
		}
	}
	return false
}

// parseeJealousyAvailable 是帕露西「嫉妒」的附加可用性：自己的伤害不是全体角色中最低。
func parseeJealousyAvailable(game *model.Game, owner string) bool {
	self := findPlayer(game, owner)
	if self == nil {
		return false
	}
	return hasLowerDamage(game, self)
}

// findPlayer 返回对局内的玩家；不存在时返回 nil。
func findPlayer(game *model.Game, id string) *model.Player {
	if game == nil {
		return nil
	}
	for _, p := range game.Players {
		if p != nil && p.ID == id {
			return p
		}
	}
	return nil
}
