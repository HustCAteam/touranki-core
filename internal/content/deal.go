package content

import (
	"errors"
	"fmt"

	"touranki-core/internal/model"
	"touranki-core/internal/rng"
)

// 发牌相关的错误。
var (
	// ErrPlayerCount 表示人数不在 3..8 内（规则 §一）。
	ErrPlayerCount = errors.New("content: player count out of range")
	// ErrInsufficientRoles 表示角色池不足以按分配表发牌。
	ErrInsufficientRoles = errors.New("content: not enough roles")
)

// dealTable 是角色卡分配表（规则 §二・角色卡分配表）：人数 → 各阵营发牌张数。
var dealTable = map[int][3]int{
	3: {1, 1, 1}, // BOSS / 自机 / 野次马
	4: {1, 1, 2},
	5: {2, 2, 1},
	6: {2, 2, 2},
	7: {2, 2, 3},
	8: {3, 3, 2},
}

// excludedYajiumaForSmallGames 是 3~4 人时从野次马池中排除的角色（规则 §二・角色卡分配表备注）。
var excludedYajiumaForSmallGames = []string{model.RoleKomachi, model.RoleEirin}

// DealCounts 返回某人数下 BOSS / 自机 / 野次马各发几张角色卡；人数不在 3..8 时返回 false。
func DealCounts(playerCount int) (boss, jiki, yajiuma int, ok bool) {
	counts, found := dealTable[playerCount]
	if !found {
		return 0, 0, 0, false
	}
	return counts[0], counts[1], counts[2], true
}

// DealPool 组装普通 / 困难模式的角色池（未洗牌）。
//
// 参数：
//   - roles map[string]model.Role：角色表。
//   - playerCount int：玩家人数，3..8。
//   - hard bool：困难模式，多发 1 张角色卡；多出的那张不下发，作为审判员确认用的卡（规则 §三・困难模式）。
//
// 返回值：
//   - []string：按「BOSS → 自机 → 野次马」的固定顺序，各组无放回抽样。
//   - error：人数越界或角色不足时返回 ErrPlayerCount / ErrInsufficientRoles。
//
// 注意事项：3~4 人时野次马池排除小町与永琳；调用方负责用 rng 洗牌后再发牌。
func DealPool(roles map[string]model.Role, playerCount int, hard bool, source rng.Source) ([]string, error) {
	boss, jiki, yajiuma, ok := DealCounts(playerCount)
	if !ok {
		return nil, fmt.Errorf("content: deal pool: players=%d: %w", playerCount, ErrPlayerCount)
	}
	if hard {
		yajiuma++
	}

	grouped := RolesByCamp(roles)
	yajiumaIDs := grouped[model.CampYajiuma]
	if playerCount <= 4 {
		yajiumaIDs = ExcludeRoles(yajiumaIDs, excludedYajiumaForSmallGames)
	}

	pool := make([]string, 0, boss+jiki+yajiuma)
	var err error
	if pool, err = sampleInto(pool, grouped[model.CampBoss], boss, "boss", source); err != nil {
		return nil, err
	}
	if pool, err = sampleInto(pool, grouped[model.CampJiki], jiki, "jiki", source); err != nil {
		return nil, err
	}
	return sampleInto(pool, yajiumaIDs, yajiuma, "yajiuma", source)
}

// LunaticPool 先保证 BOSS 和自机各 1 张，再从混合余池无放回抽取。
func LunaticPool(roles map[string]model.Role, playerCount int, source rng.Source) ([]string, error) {
	if _, _, _, ok := DealCounts(playerCount); !ok {
		return nil, fmt.Errorf("content: lunatic pool: players=%d: %w", playerCount, ErrPlayerCount)
	}
	grouped := RolesByCamp(roles)
	boss, jiki := grouped[model.CampBoss], grouped[model.CampJiki]
	pool := make([]string, 0, playerCount)
	pool, err := sampleInto(pool, boss, 1, "boss", source)
	if err != nil {
		return nil, err
	}
	pool, err = sampleInto(pool, jiki, 1, "jiki", source)
	if err != nil {
		return nil, err
	}
	others := make([]string, 0, len(roles)-2)
	others = append(others, boss[1:]...)
	others = append(others, jiki[1:]...)
	others = append(others, grouped[model.CampYajiuma]...)
	if playerCount == 3 {
		others = ExcludeRoles(others, []string{model.RoleKomachi})
	}
	return sampleInto(pool, others, playerCount-2, "others", source)
}

// ExcludeRoles 返回从 ids 中移除 excluded 后的列表，保持原顺序。
func ExcludeRoles(ids []string, excluded []string) []string {
	if len(excluded) == 0 {
		return ids
	}
	drop := make(map[string]bool, len(excluded))
	for _, id := range excluded {
		drop[id] = true
	}
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		if !drop[id] {
			kept = append(kept, id)
		}
	}
	return kept
}

// sampleInto 原地部分洗牌，选出的牌位于前 n 项，后面是完整的余池。
func sampleInto(dst, pool []string, n int, camp string, source rng.Source) ([]string, error) {
	if n < 0 || len(pool) < n {
		return dst, fmt.Errorf("content: deal pool: %s: need=%d have=%d: %w", camp, n, len(pool), ErrInsufficientRoles)
	}
	for i := 0; i < n && i+1 < len(pool); i++ {
		j := i + source.Intn(len(pool)-i)
		pool[i], pool[j] = pool[j], pool[i]
	}
	return append(dst, pool[:n]...), nil
}
