package store

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"touranki-core/internal/model"
)

var _ Store = (*Memory)(nil)

// Memory 只在锁内读写对局表。已发布的快照不再修改，深拷贝在锁外完成。
type Memory struct {
	mu    sync.RWMutex
	games map[string]*model.Game
}

// NewMemory 构造默认的内存存储。
func NewMemory() *Memory {
	return &Memory{games: make(map[string]*model.Game)}
}

// Load 返回对局的独立副本；对局不存在时返回包装了 ErrNotFound 的错误。
func (m *Memory) Load(_ context.Context, id string) (*model.Game, error) {
	m.mu.RLock()
	game := m.games[id]
	m.mu.RUnlock()
	if game == nil {
		return nil, fmt.Errorf("store: load %q: %w", id, ErrNotFound)
	}
	return Clone(game)
}

// Save 覆盖写入对局，不存在则创建；存储的是副本，因此调用方后续修改入参不影响存储。
func (m *Memory) Save(_ context.Context, g *model.Game) error {
	if g == nil {
		return errors.New("store: save: nil game")
	}

	cloned, err := Clone(g)
	if err != nil {
		return fmt.Errorf("store: save %q: %w", g.ID, err)
	}

	m.mu.Lock()
	m.games[g.ID] = cloned
	m.mu.Unlock()
	return nil
}

// Delete 删除对局；对局不存在时视为成功。
func (m *Memory) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.games, id)
	return nil
}
