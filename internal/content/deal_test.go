package content_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
)

func TestDealCounts(t *testing.T) {
	tests := []struct {
		players int
		boss    int
		jiki    int
		yajiuma int
		ok      bool
	}{
		{players: 2, ok: false},
		{players: 3, boss: 1, jiki: 1, yajiuma: 1, ok: true},
		{players: 4, boss: 1, jiki: 1, yajiuma: 2, ok: true},
		{players: 5, boss: 2, jiki: 2, yajiuma: 1, ok: true},
		{players: 6, boss: 2, jiki: 2, yajiuma: 2, ok: true},
		{players: 7, boss: 2, jiki: 2, yajiuma: 3, ok: true},
		{players: 8, boss: 3, jiki: 3, yajiuma: 2, ok: true},
		{players: 9, ok: false},
	}

	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.players), func(t *testing.T) {
			boss, jiki, yajiuma, ok := content.DealCounts(tt.players)
			if ok != tt.ok {
				t.Fatalf("DealCounts(%d) ok = %v, want %v", tt.players, ok, tt.ok)
			}
			if boss != tt.boss || jiki != tt.jiki || yajiuma != tt.yajiuma {
				t.Errorf("DealCounts(%d) = %d/%d/%d, want %d/%d/%d",
					tt.players, boss, jiki, yajiuma, tt.boss, tt.jiki, tt.yajiuma)
			}
		})
	}
}

func TestDealPool(t *testing.T) {
	roles := content.Roles()
	for players := 3; players <= 8; players++ {
		t.Run(strconv.Itoa(players), func(t *testing.T) {
			boss, jiki, yajiuma, _ := content.DealCounts(players)
			for _, hard := range []bool{false, true} {
				pool, err := content.DealPool(roles, players, hard, rng.New(42))
				if err != nil {
					t.Fatalf("DealPool(hard=%v): %v", hard, err)
				}
				wantYajiuma := yajiuma
				if hard {
					wantYajiuma++
				}
				if len(pool) != boss+jiki+wantYajiuma || duplicates(pool) {
					t.Fatalf("hard=%v: wrong size or duplicate roles: %v", hard, pool)
				}
				counts := campCounts(roles, pool)
				if counts[model.CampBoss] != boss || counts[model.CampJiki] != jiki || counts[model.CampYajiuma] != wantYajiuma {
					t.Errorf("hard=%v: camp counts = %v, want %d/%d/%d", hard, counts, boss, jiki, wantYajiuma)
				}
				if players <= 4 && (slices.Contains(pool, model.RoleKomachi) || slices.Contains(pool, model.RoleEirin)) {
					t.Errorf("hard=%v: dealt an excluded role: %v", hard, pool)
				}
			}
		})
	}
}

// 每一步指定候选数和抽取下标；只有一个候选时不应再抽。
type poolScript struct {
	t     *testing.T
	draws [][2]int
}

func (s *poolScript) Intn(n int) int {
	s.t.Helper()
	if len(s.draws) == 0 || s.draws[0][0] != n {
		s.t.Fatalf("unexpected Intn(%d), remaining (bound, index) draws: %v", n, s.draws)
	}
	index := s.draws[0][1]
	s.draws = s.draws[1:]
	return index
}

func roleSubset(ids ...string) map[string]model.Role {
	all := content.Roles()
	roles := make(map[string]model.Role, len(ids))
	for _, id := range ids {
		roles[id] = all[id]
	}
	return roles
}

func TestDealPool_OrderedSamples(t *testing.T) {
	// 普通四人和困难三人都从三个合法候选中抽两张；六条等概率路径应覆盖六种有序结果。
	roles := roleSubset(model.RoleRemilia, model.RoleReimu, model.RoleKomachi, model.RoleEirin,
		model.RoleCirno, model.RoleKaguya, model.RoleParsee)
	for _, players := range []int{3, 4} {
		t.Run(strconv.Itoa(players), func(t *testing.T) {
			seen := map[[2]string]bool{}
			for i := range 3 {
				for j := range 2 {
					source := &poolScript{t, [][2]int{{3, i}, {2, j}}}
					pool, err := content.DealPool(roles, players, players == 3, source)
					if err != nil || len(source.draws) != 0 || len(pool) != 4 || pool[0] != model.RoleRemilia || pool[1] != model.RoleReimu {
						t.Fatalf("draws %d/%d: pool = %v, err = %v, unused draws = %v", i, j, pool, err, source.draws)
					}
					pair := [2]string{pool[2], pool[3]}
					for _, id := range pair {
						if roles[id].Camp != model.CampYajiuma || id == model.RoleKomachi || id == model.RoleEirin {
							t.Fatalf("draws %d/%d: ineligible role %q", i, j, id)
						}
					}
					if pair[0] == pair[1] || seen[pair] {
						t.Fatalf("draws %d/%d: repeated role or ordered sample %v", i, j, pair)
					}
					seen[pair] = true
				}
			}
		})
	}
}

func TestLunaticPool(t *testing.T) {
	// 三人局去掉小町后，第三张可以是另一个 BOSS、另一个自机或永琳。
	roles := roleSubset(model.RoleRemilia, model.RoleYuyuko, model.RoleReimu, model.RoleYoumu, model.RoleEirin, model.RoleKomachi)
	grouped := content.RolesByCamp(roles)
	boss, jiki := grouped[model.CampBoss], grouped[model.CampJiki]
	for b := range 2 {
		for j := range 2 {
			remaining := []string{boss[1-b], jiki[1-j], model.RoleEirin}
			for k, want := range remaining {
				source := &poolScript{t, [][2]int{{2, b}, {2, j}, {3, k}}}
				pool, err := content.LunaticPool(roles, 3, source)
				if err != nil || len(source.draws) != 0 || !slices.Equal(pool, []string{boss[b], jiki[j], want}) {
					t.Fatalf("draws %d/%d/%d: pool = %v, err = %v, unused draws = %v", b, j, k, pool, err, source.draws)
				}
			}
		}
	}
}

func TestDealPool_Errors(t *testing.T) {
	for _, players := range []int{2, 9} {
		if _, err := content.DealPool(nil, players, false, &poolScript{t: t}); !errors.Is(err, content.ErrPlayerCount) {
			t.Errorf("DealPool(%d) error = %v, want ErrPlayerCount", players, err)
		}
		if _, err := content.LunaticPool(nil, players, &poolScript{t: t}); !errors.Is(err, content.ErrPlayerCount) {
			t.Errorf("LunaticPool(%d) error = %v, want ErrPlayerCount", players, err)
		}
	}

	for name, roles := range map[string]map[string]model.Role{
		"no_boss":       roleSubset(model.RoleReimu, model.RoleKaguya, model.RoleCirno),
		"no_jiki":       roleSubset(model.RoleRemilia, model.RoleKaguya, model.RoleCirno),
		"excluded_only": roleSubset(model.RoleRemilia, model.RoleReimu, model.RoleKomachi),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := content.DealPool(roles, 3, false, &poolScript{t: t}); !errors.Is(err, content.ErrInsufficientRoles) {
				t.Errorf("DealPool error = %v, want ErrInsufficientRoles", err)
			}
			if _, err := content.LunaticPool(roles, 3, &poolScript{t: t}); !errors.Is(err, content.ErrInsufficientRoles) {
				t.Errorf("LunaticPool error = %v, want ErrInsufficientRoles", err)
			}
		})
	}
	roles := roleSubset(model.RoleRemilia, model.RoleReimu, model.RoleKaguya, model.RoleCirno)
	if _, err := content.DealPool(roles, 4, true, &poolScript{t: t}); !errors.Is(err, content.ErrInsufficientRoles) {
		t.Errorf("DealPool(short hard pool) error = %v, want ErrInsufficientRoles", err)
	}
	if _, err := content.LunaticPool(roles, 5, &poolScript{t: t}); !errors.Is(err, content.ErrInsufficientRoles) {
		t.Errorf("LunaticPool(short mixed pool) error = %v, want ErrInsufficientRoles", err)
	}
}

func TestExcludeRoles(t *testing.T) {
	got := content.ExcludeRoles([]string{"a", "b", "c"}, []string{"b", "z"})
	want := []string{"a", "c"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("ExcludeRoles = %v, want %v", got, want)
	}
	if got := content.ExcludeRoles([]string{"a"}, nil); len(got) != 1 {
		t.Errorf("ExcludeRoles with no exclusions = %v, want unchanged", got)
	}
}

// campCounts 统计 id 列表中各阵营的角色数量。
func campCounts(roles map[string]model.Role, ids []string) map[model.Camp]int {
	counts := map[model.Camp]int{}
	for _, id := range ids {
		counts[roles[id].Camp]++
	}
	return counts
}

// duplicates 报告 ids 中是否存在重复项。
func duplicates(ids []string) bool {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return true
		}
		seen[id] = true
	}
	return false
}
