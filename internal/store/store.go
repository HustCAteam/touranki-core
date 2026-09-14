// Package store 定义对局存储的契约，并提供默认的内存实现。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"touranki-core/internal/model"
)

// ErrNotFound 表示请求的对局不存在；proto 层据此映射错误码 UNKNOWN_GAME。
var ErrNotFound = errors.New("store: game not found")

// Store 是对局存储的契约，键为 game_id。
//
// 成员方法契约：
//   - Load：返回对局的独立副本；对局不存在时返回包装了 ErrNotFound 的错误。
//   - Save：覆盖写入对局，不存在则创建；入参不会被后续调用方的修改影响。
//   - Delete：删除对局；对局不存在时视为成功（幂等）。
//
// 注意事项：实现必须并发安全（S-3）；调用方按 game_id 串行化读改写（S-2），
// 但不得假设实现会自动合并并发写。内存实现不做 IO，不会因 ctx 取消而中断。
type Store interface {
	Load(ctx context.Context, id string) (*model.Game, error)
	Save(ctx context.Context, g *model.Game) error
	Delete(ctx context.Context, id string) error
}

// Clone 深拷贝对局，用于隔离存储与调用方之间的可变状态。
//
// 实现用 JSON 编解码：Game 的存档路径字段全部强类型且可无损 roundtrip（model 包有对应测试），
// 因此不需要手写易与 model 脱节的深拷贝；单局规模很小（≤8 人），开销可接受。
func Clone(g *model.Game) (*model.Game, error) {
	if g == nil {
		return nil, errors.New("store: clone: nil game")
	}

	encoded, err := json.Marshal(g)
	if err != nil {
		return nil, fmt.Errorf("store: clone: %w", err)
	}

	var cloned model.Game
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return nil, fmt.Errorf("store: clone: %w", err)
	}
	return &cloned, nil
}
