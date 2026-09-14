package content_test

import (
	"errors"
	"strconv"
	"testing"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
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

func TestDealPool_Normal(t *testing.T) {
	roles := content.Roles()

	for players := 3; players <= 8; players++ {
		t.Run(strconv.Itoa(players), func(t *testing.T) {
			pool, err := content.DealPool(roles, players, false)
			if err != nil {
				t.Fatalf("DealPool(%d): %v", players, err)
			}
			if len(pool) != players {
				t.Fatalf("pool size = %d, want %d (%v)", len(pool), players, pool)
			}

			counts := campCounts(roles, pool)
			boss, jiki, yajiuma, _ := content.DealCounts(players)
			if counts[model.CampBoss] != boss || counts[model.CampJiki] != jiki || counts[model.CampYajiuma] != yajiuma {
				t.Errorf("pool camp counts = %v, want %d/%d/%d", counts, boss, jiki, yajiuma)
			}

			if players <= 4 {
				for _, id := range []string{model.RoleKomachi, model.RoleEirin} {
					if contains(pool, id) {
						t.Errorf("pool must exclude %q for %d players: %v", id, players, pool)
					}
				}
			}
			if duplicates(pool) {
				t.Errorf("pool has duplicate roles: %v", pool)
			}
		})
	}
}

func TestDealPool_Hard(t *testing.T) {
	roles := content.Roles()

	for players := 3; players <= 8; players++ {
		t.Run(strconv.Itoa(players), func(t *testing.T) {
			pool, err := content.DealPool(roles, players, true)
			if err != nil {
				t.Fatalf("DealPool(%d, hard): %v", players, err)
			}
			if len(pool) != players+1 {
				t.Fatalf("hard pool size = %d, want %d (%v)", len(pool), players+1, pool)
			}
			if duplicates(pool) {
				t.Errorf("pool has duplicate roles: %v", pool)
			}
		})
	}
}

func TestDealPool_Errors(t *testing.T) {
	if _, err := content.DealPool(content.Roles(), 2, false); !errors.Is(err, content.ErrPlayerCount) {
		t.Errorf("DealPool(2) error = %v, want ErrPlayerCount", err)
	}

	small := map[string]model.Role{
		model.RoleReimu: {ID: model.RoleReimu, Camp: model.CampJiki, HP: 11},
	}
	if _, err := content.DealPool(small, 3, false); !errors.Is(err, content.ErrInsufficientRoles) {
		t.Errorf("DealPool(tiny) error = %v, want ErrInsufficientRoles", err)
	}
}

func TestLunaticPool(t *testing.T) {
	grouped := content.RolesByCamp(content.Roles())
	boss, jiki := grouped[model.CampBoss], grouped[model.CampJiki]
	others := append(append([]string{}, grouped[model.CampJiki][1:]...), grouped[model.CampYajiuma]...)

	t.Run("five_players", func(t *testing.T) {
		pool, err := content.LunaticPool(boss, jiki, others, 5)
		if err != nil {
			t.Fatalf("LunaticPool(5): %v", err)
		}
		if len(pool) != 5 {
			t.Fatalf("pool = %v, want 5 entries", pool)
		}
		if pool[0] != boss[0] {
			t.Errorf("pool[0] = %q, want the boss %q", pool[0], boss[0])
		}
		if pool[1] != jiki[0] {
			t.Errorf("pool[1] = %q, want the jiki %q", pool[1], jiki[0])
		}
	})

	t.Run("three_players_exclude_komachi", func(t *testing.T) {
		manyOthers := append(append([]string{}, others...), model.RoleKomachi)
		pool, err := content.LunaticPool(boss, jiki, manyOthers, 3)
		if err != nil {
			t.Fatalf("LunaticPool(3): %v", err)
		}
		if len(pool) != 3 {
			t.Fatalf("pool = %v, want 3 entries", pool)
		}
	})

	t.Run("not_enough_roles", func(t *testing.T) {
		if _, err := content.LunaticPool(boss, jiki, nil, 5); !errors.Is(err, content.ErrInsufficientRoles) {
			t.Errorf("LunaticPool error = %v, want ErrInsufficientRoles", err)
		}
		if _, err := content.LunaticPool(nil, nil, others, 5); !errors.Is(err, content.ErrInsufficientRoles) {
			t.Errorf("LunaticPool(no boss) error = %v, want ErrInsufficientRoles", err)
		}
	})

	t.Run("bad_player_count", func(t *testing.T) {
		if _, err := content.LunaticPool(boss, jiki, others, 9); !errors.Is(err, content.ErrPlayerCount) {
			t.Errorf("LunaticPool(9) error = %v, want ErrPlayerCount", err)
		}
	})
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

// contains 报告 ids 中是否包含 target。
func contains(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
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

// itoa 把整数转成十进制字符串，供子测试命名使用。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
