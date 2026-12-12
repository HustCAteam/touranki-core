package bot

import (
	"slices"
	"strconv"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
	"touranki-core/internal/rules"
)

const (
	dreamSealReserve = 6.0
	exposureCost     = 4.0
)

// 只评价当前动作。公开后由下一版合法集决定是否真的发动技能。
func (d *decision) reveal() float64 {
	if d.me.role.ID == model.RoleCirno {
		// 火鸟强制攻击时没有 pass，不能因攻击负收益而先浪费濒死自救。
		return -1e6
	}
	gain := 0.0
	if d.abilities() {
		gain = d.revealSkill()
	}
	if slices.Contains(d.me.Equipment, model.CardGungnir) && (d.me.role.Camp == model.CampJiki || d.me.role.ID == model.RoleRemilia) {
		gain += 18
	}
	// 公开不消耗攻击步骤。在本次决策的本地投影上计算公开后攻击的实际期望，
	// 由 Rank 与暗置攻击比较，涵盖改骰、吸血、治疗替代和装备加值。
	if gain <= 0 {
		switch d.me.role.ID {
		case model.RoleRemilia, model.RoleReimu, model.RoleSanae, model.RoleYukari:
			if !d.abilities() {
				return -1e6
			}
		default:
			return -1e6
		}
	}
	best := 0.0
	if d.me.role.ID == model.RoleYukari && d.abilities() && d.view.State.Turn.Step == string(model.StepAttack) {
		for i := range d.players {
			p := &d.players[i]
			if p != d.me && p.Alive && !d.reaches(d.me, p.Slot) {
				best = max(best, d.attack([]string{p.ID}, false))
			}
		}
	}
	d.me.Revealed = true
	for i := range d.view.Legal {
		a := &d.view.Legal[i]
		if a.Type == proto.ActionAttack {
			best = max(best, d.attack(a.Targets, a.AttackAll))
		}
	}
	d.me.Revealed = false
	if best+gain <= exposureCost {
		return -1e6
	}
	return best + gain - exposureCost
}

func (d *decision) revealSkill() float64 {
	switch d.me.role.ID {
	case model.RoleNue:
		return max(d.bestTarget(content.AbilityNueRyuujiBow, "damage"), d.bestTarget(content.AbilityNueRyuujiBow, "heal"))
	case model.RoleUtsuho:
		best := d.nuclear()
		for slot := range rules.SlotCount {
			best = max(best, d.flare(slot, 1))
		}
		return best
	case model.RoleYuyuko:
		return d.bloom()
	case model.RoleEirin:
		return max(d.switchNeighbor(), d.bestTarget(content.AbilityEirinLifeGame, ""), 9) // 永远亭及博丽卡免疫
	case model.RoleParsee:
		if d.view.Memory.Deaths > 0 {
			return d.heal(d.me, 1)
		}
	case model.RoleKanako:
		return d.kanakoReveal()
	case model.RoleKaguya:
		for i := range d.players {
			p := &d.players[i]
			if p != d.me && p.Alive && len(p.Equipment) != 0 {
				return 15
			}
		}
	case model.RoleMarisa:
		return d.bestTarget(content.AbilityMarisaMasterSpark, "")
	case model.RoleSakuya:
		return d.meek()
	case model.RoleYoumu:
		for i := range d.players {
			p := &d.players[i]
			if p.Alive && p.enemy > 0 && !p.AttackImmune {
				return 11
			}
		}
	case model.RoleKomachi:
		if d.me.hp-d.me.Damage > 2 && d.komachiWindow() {
			return 10
		}
	}
	return 0
}

// 主动公开后，不会再因击杀低 HP 角色被强制公开而失去御柱的领域加成。
func (d *decision) kanakoReveal() float64 {
	if d.abilities() && d.view.Ruleset.RevealCondition && slices.Contains(d.me.Equipment, model.CardExpandedOnbashira) {
		return 12
	}
	return 0
}

func (d *decision) ability(a proto.ActionDTO) float64 {
	switch a.Ability {
	case content.AbilityUtsuhoMegaFlare:
		slot, _ := strconv.Atoi(a.Params["slot"])
		return d.flare(slot, 1) - 0.01 // 平手时不向空地发射
	case content.AbilityUtsuhoNuclearRampage:
		return d.nuclear()
	case content.AbilityYuyukoBloom:
		return d.bloom()
	case content.AbilityParseeJealousy:
		return d.heal(d.me, 1)
	case content.AbilityEirinChuutenNoTenchi:
		return d.switchNeighbor()
	case content.AbilitySakuyaEternalMeek:
		if a.Params["option"] == "equipment" {
			return d.takeFrom(d.player(a.Params["target"]), a.Params["card"])
		}
	}
	return d.skillTarget(a.Ability, a.Params["option"], d.player(a.Params["target"]))
}

func (d *decision) bloom() float64 {
	// 额外回合也会重置发动次数，不能用本回合的 used 推断是否已追加过。
	if d.view.Memory.ExtraTurn || d.view.State.Turn.ExtraTurns > 0 {
		return -1
	}
	return 40 * float64(d.view.Memory.Deaths)
}

func (d *decision) flare(slot, amount int) float64 {
	var b damageBatch
	// 能力与群体卡按座位压入死亡帧，后压入的先退场。
	for i := len(d.players) - 1; i >= 0; i-- {
		p := &d.players[i]
		if p.Slot == slot {
			d.hit(&b, p, amount)
		}
	}
	return d.settle(&b)
}

func (d *decision) nuclear() float64 {
	// 同一场所内共用一次判定，掷后可以整组防止。合计 7 不映射到任何场所。
	value := 0.0
	for _, place := range d.view.State.Board.Places {
		if ways := rollWeight(place.Numbers); ways > 0 {
			value += ways * max(0, d.flare(place.Slot, 3))
		}
	}
	return value/24 - 2 // 只有一次机会，保留给有收益的落点
}

func (d *decision) setDamage(p *seat, amount int) float64 {
	if amount < p.Damage {
		return d.heal(p, p.Damage-amount)
	}
	return d.harm(p, amount-p.Damage)
}

func (d *decision) skillTarget(id, option string, p *seat) float64 {
	if p == nil {
		return 0
	}
	switch id {
	case content.AbilityNueRyuujiBow:
		if option == "heal" {
			return d.heal(p, 1)
		}
		return d.harm(p, 1)
	case content.AbilityEirinLifeGame:
		return d.setDamage(p, 7)
	case content.AbilityMarisaMasterSpark, content.AbilitySakuyaEternalMeek:
		faces := 6
		if id == content.AbilitySakuyaEternalMeek {
			if option == "equipment" {
				best := 0.0
				for _, card := range p.Equipment {
					best = max(best, d.takeFrom(p, card))
				}
				return best
			}
			faces = 4
		}
		value := 0.0
		for amount := 1; amount <= faces; amount++ {
			value += d.harm(p, amount)
		}
		return value / float64(faces)
	}
	return 0
}

func (d *decision) bestTarget(id, option string) float64 {
	best := 0.0
	for i := range d.players {
		p := &d.players[i]
		if p.Alive && (p != d.me || id == content.AbilityEirinLifeGame) {
			best = max(best, d.skillTarget(id, option, p))
		}
	}
	return best
}

func (d *decision) meek() float64 {
	return max(d.bestTarget(content.AbilitySakuyaEternalMeek, "damage"), d.bestSteal())
}

func (d *decision) komachiWindow() bool {
	return d.view.Ruleset.Ruleset().HimeKomeApplies(len(d.players)) || d.view.Memory.Deaths >= len(d.players)/3
}

// 比较固定左右席各自的获胜机会，而不是当前的敌友关系（会随换边改变）。
func (d *decision) switchNeighbor() float64 {
	return d.neighborValue(d.follow(true)) - d.neighborValue(d.follow(false)) - 4
}

func (d *decision) neighborValue(p *seat) float64 {
	if p == nil {
		return 0
	}
	if !p.Alive {
		// 神奈子退场后场所固定，若就在神社则不会再失去终局条件。
		if p.role.ID == model.RoleKanako && d.kanakoAtShrine(p) {
			return 5000
		}
		// 阵营胜利可以包含已退场的成员。
		if p.role.Camp == model.CampJiki || p.role.Camp == model.CampBoss {
			for i := range d.players {
				if ally := &d.players[i]; ally.Alive && ally.role.Camp == p.role.Camp {
					return 12
				}
			}
		}
		return 0
	}
	value := float64(2*(p.hp-p.Damage) + 3*len(p.Equipment))
	switch p.role.ID {
	case model.RoleKaguya:
		value += 25 / float64(max(1, d.threshold()-len(p.Equipment)))
	case model.RoleKanako:
		if d.kanakoAtShrine(p) {
			value += 15
		}
	case model.RoleCirno:
		if !p.Revealed && d.abilities() {
			value += 18
		}
	}
	return value
}
