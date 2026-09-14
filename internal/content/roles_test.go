package content_test

import (
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// wantRoles 是规则 §四 的角色数据期望值（HP / 阵营），用于核对角色表录入无误。
var wantRoles = map[string]struct {
	hp   int
	camp model.Camp
}{
	model.RoleCirno:   {hp: 9, camp: model.CampYajiuma},
	model.RoleKaguya:  {hp: 10, camp: model.CampYajiuma},
	model.RoleKomachi: {hp: 11, camp: model.CampYajiuma},
	model.RoleEirin:   {hp: 8, camp: model.CampYajiuma},
	model.RoleKanako:  {hp: 12, camp: model.CampYajiuma},
	model.RoleParsee:  {hp: 11, camp: model.CampYajiuma},
	model.RoleReimu:   {hp: 11, camp: model.CampJiki},
	model.RoleMarisa:  {hp: 12, camp: model.CampJiki},
	model.RoleSakuya:  {hp: 14, camp: model.CampJiki},
	model.RoleYoumu:   {hp: 13, camp: model.CampJiki},
	model.RoleSanae:   {hp: 11, camp: model.CampJiki},
	model.RoleRemilia: {hp: 13, camp: model.CampBoss},
	model.RoleYuyuko:  {hp: 14, camp: model.CampBoss},
	model.RoleYukari:  {hp: 12, camp: model.CampBoss},
	model.RoleUtsuho:  {hp: 11, camp: model.CampBoss},
	model.RoleNue:     {hp: 11, camp: model.CampBoss},
}

func TestRoles_AllSixteen(t *testing.T) {
	roles := content.Roles()
	if len(roles) != 16 {
		t.Fatalf("len(Roles()) = %d, want 16", len(roles))
	}

	for id, want := range wantRoles {
		role, ok := roles[id]
		if !ok {
			t.Errorf("role %q missing", id)
			continue
		}
		if role.ID != id {
			t.Errorf("role %q has ID %q", id, role.ID)
		}
		if role.HP != want.hp {
			t.Errorf("role %q HP = %d, want %d", id, role.HP, want.hp)
		}
		if role.Camp != want.camp {
			t.Errorf("role %q camp = %q, want %q", id, role.Camp, want.camp)
		}
		if role.Name == "" {
			t.Errorf("role %q has no name", id)
		}
		if role.WinCond == "" {
			t.Errorf("role %q has no win condition", id)
		}
		if len(role.Abilities) == 0 {
			t.Errorf("role %q has no abilities", id)
		}
	}
}

func TestRoles_CampCounts(t *testing.T) {
	counts := map[model.Camp]int{}
	for _, role := range content.Roles() {
		counts[role.Camp]++
	}

	want := map[model.Camp]int{model.CampBoss: 5, model.CampJiki: 5, model.CampYajiuma: 6}
	for camp, n := range want {
		if counts[camp] != n {
			t.Errorf("camp %q count = %d, want %d", camp, counts[camp], n)
		}
	}
}

func TestRoles_RevealLimits(t *testing.T) {
	want := map[string]string{
		model.RoleYoumu:   model.RevealYoumuDamage,
		model.RoleRemilia: model.RevealRemiliaDamage,
		model.RoleYukari:  model.RevealYukariDamage,
		model.RoleKanako:  model.RevealKanakoLimit,
		model.RoleReimu:   "",
		model.RoleParsee:  "",
		model.RoleNue:     "",
	}

	roles := content.Roles()
	for id, wantReveal := range want {
		if got := roles[id].Reveal; got != wantReveal {
			t.Errorf("role %q reveal = %q, want %q", id, got, wantReveal)
		}
	}
}

func TestRolesByCamp(t *testing.T) {
	grouped := content.RolesByCamp(content.Roles())

	tests := []struct {
		camp model.Camp
		want []string
	}{
		{
			camp: model.CampBoss,
			want: []string{model.RoleNue, model.RoleRemilia, model.RoleUtsuho, model.RoleYukari, model.RoleYuyuko},
		},
		{
			camp: model.CampJiki,
			want: []string{model.RoleMarisa, model.RoleReimu, model.RoleSakuya, model.RoleSanae, model.RoleYoumu},
		},
		{
			camp: model.CampYajiuma,
			want: []string{model.RoleCirno, model.RoleEirin, model.RoleKaguya, model.RoleKanako, model.RoleKomachi, model.RoleParsee},
		},
	}

	for _, tt := range tests {
		t.Run(string(tt.camp), func(t *testing.T) {
			got := grouped[tt.camp]
			if len(got) != len(tt.want) {
				t.Fatalf("camp %q ids = %v, want %v", tt.camp, got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Fatalf("camp %q ids = %v, want %v (sorted)", tt.camp, got, tt.want)
				}
			}
		})
	}
}
