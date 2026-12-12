package proto_test

import (
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

func TestView_CurrentWinConditions(t *testing.T) {
	set := content.Default()
	g := &model.Game{
		Phase:   model.PhaseRunning,
		Ruleset: model.Ruleset{Mode: model.ModeNormal, Abilities: true},
		Players: []*model.Player{
			{ID: "e", Seat: 0, Role: model.RoleEirin, Alive: true, Revealed: true},
			{ID: "k", Seat: 1, Role: model.RoleKomachi, Alive: true},
			{ID: "h", Seat: 2, Role: model.RoleKaguya, Alive: true},
			{ID: "r", Seat: 3, Role: model.RoleRemilia, Alive: true},
			{ID: "j", Seat: 4, Role: model.RoleReimu, Alive: true},
		},
	}
	check := func(views map[string]proto.View, id, want string) {
		t.Helper()
		card := views[id].Private.RoleCard
		if card == nil || card.WinCondition != want {
			t.Errorf("%s: card = %+v, want win condition %q", id, card, want)
		}
	}

	_, views, _ := proto.Build(g, set, proto.ViewOptions{})
	check(views, "e", "你右手边的玩家获胜")
	check(views, "k", "至少 1 名角色死亡后，以自己的攻击使任意角色死亡")
	check(views, "h", "持有 4 件以上装备品")

	g.Ruleset.HimeKomeAdjust = true
	g.Players[0].AddUse(model.AbilityEirinChuutenNoTenchi)
	_, views, _ = proto.Build(g, set, proto.ViewOptions{})
	check(views, "e", "你左手边的玩家获胜")
	check(views, "k", "以自己的攻击使至少 2 名角色死亡")
	check(views, "h", "持有 3 件以上装备品")

	// 退场者仍计入开局人数，六人局不能因为仅余五人就启用调整规则。
	g.Players = append(g.Players, &model.Player{ID: "c", Seat: 5, Role: model.RoleCirno})
	_, views, _ = proto.Build(g, set, proto.ViewOptions{})
	check(views, "k", "至少 2 名角色死亡后，以自己的攻击使任意角色死亡")
	check(views, "h", "持有 4 件以上装备品")
}
