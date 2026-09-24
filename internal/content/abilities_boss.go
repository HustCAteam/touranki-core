package content

import (
	"fmt"
	"strconv"

	"touranki-core/internal/model"
)

// BOSS 5 人的特殊能力实现（规则 §四）。蕾米莉亚 / 八云紫 / 封兽鵺的被动能力在引擎侧生效。

// handleYuyukoBloom 实现幽幽子「樱符『完全墨染的樱花』」。
//
// 效果：按已经死亡的角色数量，追加进行相应次数的回合。
func handleYuyukoBloom(effects Effects, owner string, _ map[string]string) error {
	count := deadPlayerCount(effects.Game())
	if count <= 0 {
		return fmt.Errorf("%w: bloom: nobody died yet", ErrIllegalAbility)
	}

	effects.AddUse(AbilityYuyukoBloom)
	effects.AddExtraTurns(count)
	effects.Emit(model.EventExtraTurn, model.EventData{
		Player: owner,
		Amount: new(count),
		Round:  effects.Game().Round,
	})
	return nil
}

// handleUtsuhoMegaFlare 实现空「爆符『メガフレア』」（每个自己的回合 1 次）。
//
// 效果：指定 1 张场所卡，对该场所卡上的所有角色造成 1 点伤害。
// 场所由 params["slot"] 指定；缺省时挂起 choose_place_card（歧义 9：可选发动）。
func handleUtsuhoMegaFlare(effects Effects, owner string, params map[string]string) error {
	slotText := params["slot"]
	if slotText == "" {
		return effects.AskPlaceCard(owner, AbilityUtsuhoMegaFlare,
			"指定 1 张场所卡，对其上所有角色造成 1 点伤害", allSlots())
	}
	slot, err := strconv.Atoi(slotText)
	if err != nil || slot < 0 || slot >= placeSlotCount {
		return fmt.Errorf("%w: mega flare: bad slot %q", ErrIllegalAbility, slotText)
	}

	effects.AddUse(AbilityUtsuhoMegaFlare)
	return damageOccupants(effects, slot, megaFlareDamage, owner)
}

// handleUtsuhoNuclearRampage 实现空「核热『核反应失控』」（1 次）。
//
// 掷骰后由空选择结算或防止伤害；合计 7 没有对应场所，因此不造成伤害。
func handleUtsuhoNuclearRampage(effects Effects, owner string, params map[string]string) error {
	if params["d4"] == "" || params["d6"] == "" {
		d4, d6 := effects.RollDice()
		params["d4"] = strconv.Itoa(d4)
		params["d6"] = strconv.Itoa(d6)
		effects.AddUse(AbilityUtsuhoNuclearRampage)
		return effects.AskPostRollOption(owner, AbilityUtsuhoNuclearRampage,
			fmt.Sprintf("骰目为 %d 与 %d：是否防止这次伤害？", d4, d6),
			[]AbilityOption{
				{Value: "apply", Label: "造成伤害"},
				{Value: "prevent", Label: "防止伤害"},
			})
	}

	d4, err4 := strconv.Atoi(params["d4"])
	d6, err6 := strconv.Atoi(params["d6"])
	if err4 != nil || err6 != nil || d4 < 1 || d4 > 4 || d6 < 1 || d6 > 6 {
		return fmt.Errorf("%w: nuclear rampage: invalid dice", ErrIllegalAbility)
	}
	if params["option"] == "prevent" {
		effects.Emit(model.EventDamage, model.EventData{
			Player: owner,
			Amount: new(0),
			Cause:  model.CauseAbility,
			By:     owner,
			D4:     d4,
			D6:     d6,
			Sum:    d4 + d6,
		})
		return nil
	}
	if params["option"] != "apply" {
		return fmt.Errorf("%w: nuclear rampage: missing choice", ErrIllegalAbility)
	}

	slot, ok := effects.Game().Board.DiceMap[d4+d6]
	if !ok {
		effects.Emit(model.EventDamage, model.EventData{
			Player: owner,
			Amount: new(0),
			Cause:  model.CauseAbility,
			By:     owner,
			D4:     d4,
			D6:     d6,
			Sum:    d4 + d6,
		})
		return nil
	}
	for _, id := range effects.Game().PlayerIDsAt(slot) {
		if err := effects.DamageWithDice(id, nuclearRampageDamage, model.CauseAbility, owner, d4, d6); err != nil {
			return err
		}
	}
	return nil
}

// handleNueRyuujiBow 实现鵺「恨弓『源三位赖政之弓』」。
//
// 每个自己的回合可对一名其他玩家造成 1 点伤害；本局首次发动时可改为回复 1 点。
func handleNueRyuujiBow(effects Effects, owner string, params map[string]string) error {
	target := params["target"]
	if target == "" {
		return effects.AskPlayer(owner, AbilityNueRyuujiBow,
			"指定 1 名其他玩家", otherAliveIDs(effects, owner))
	}
	if player := effects.Player(target); player == nil || !player.Alive || target == owner {
		return fmt.Errorf("%w: ryuuji bow: target %q", ErrIllegalAbility, target)
	}

	firstUse := effects.Player(owner).Progress(AbilityNueRyuujiBow) == 0
	if firstUse && params["option"] == "" {
		return effects.AskOption(owner, AbilityNueRyuujiBow, target,
			"本局第一次发动：选择造成 1 点伤害或回复 1 点",
			[]AbilityOption{
				{Value: "damage", Label: "造成 1 点伤害"},
				{Value: "heal", Label: "回复 1 点伤害"},
			})
	}

	effects.AddUse(AbilityNueRyuujiBow)
	effects.AddProgress(AbilityNueRyuujiBow, 1)
	if firstUse && params["option"] == "heal" {
		return effects.Heal(target, ryuujiBowAmount, model.CauseAbility, owner)
	}
	return effects.Damage(target, ryuujiBowAmount, model.CauseAbility, owner)
}

// damageOccupants 对某场所格上的全部存活玩家造成等量伤害。
func damageOccupants(effects Effects, slot, amount int, by string) error {
	for _, id := range effects.Game().PlayerIDsAt(slot) {
		if err := effects.Damage(id, amount, model.CauseAbility, by); err != nil {
			return err
		}
	}
	return nil
}

// allSlots 返回全部场所格编号。
func allSlots() []int {
	slots := make([]int, 0, placeSlotCount)
	for slot := range placeSlotCount {
		slots = append(slots, slot)
	}
	return slots
}

// deadPlayerCount 返回已死亡（退场）的玩家数。
func deadPlayerCount(game *model.Game) int {
	count := 0
	if game == nil {
		return count
	}
	for _, p := range game.Players {
		if p != nil && !p.Alive {
			count++
		}
	}
	return count
}
