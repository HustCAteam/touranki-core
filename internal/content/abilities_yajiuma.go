package content

import (
	"fmt"

	"touranki-core/internal/model"
)

// handleParseeJealousy 实现帕露希「花咲爷『華やかなる仁者への嫉妬』」（规则 §四）。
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

// handleEirinLifeGame 实现永琳「蘇活『生命遊戯 -ライフゲーム-』」（规则 §四）。
//
// 效果：把 1 名角色的伤害变为 7（1 次）。目标通过 AskPlayer 选择。
func handleEirinLifeGame(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		return effects.AskPlayer(owner, AbilityEirinLifeGame,
			"选择 1 名角色，把其伤害变为 7", alivePlayerIDs(effects.Game()))
	}

	player := effects.Player(target)
	if player == nil || !player.Alive {
		return fmt.Errorf("%w: eirin life game: target %q", ErrIllegalAbility, target)
	}
	effects.AddUse(AbilityEirinLifeGame)

	switch {
	case player.Damage > lifeGameDamage:
		return effects.Heal(target, player.Damage-lifeGameDamage, model.CauseAbility, owner)
	case player.Damage < lifeGameDamage:
		return effects.Damage(target, lifeGameDamage-player.Damage, model.CauseAbility, owner)
	}
	// 伤害已经是 7：效果已使用但数值不变。
	effects.Emit(model.EventHeal, model.EventData{
		Player: target,
		Amount: model.Ptr(0),
		Cause:  model.CauseAbility,
		By:     owner,
		After:  model.Ptr(player.Damage),
	})
	return nil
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

// hasLowerDamage 报告除 self 之外是否有人伤害更低（帕露希的条件：自己的伤害不是全体最低）。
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

// parseeJealousyAvailable 是帕露希「嫉妒」的附加可用性：自己的伤害不是全体角色中最低。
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
