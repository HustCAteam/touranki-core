package store

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"touranki-core/internal/model"
)

var _ Store = (*Memory)(nil)

// Memory 是默认的内存存储：对局表一把锁，每个对局各一把锁。
//
// 注意事项：锁内只做 map 读写与 JSON 深拷贝，不做日志、IO 或长计算（S-3）。
type Memory struct {
	mu    sync.Mutex // 保护 games 表本身
	games map[string]*memoryEntry
}

// memoryEntry 是单个对局的容器，其锁保护 entry.game 的读写。
type memoryEntry struct {
	mu   sync.Mutex
	game *model.Game
}

// NewMemory 构造默认的内存存储。
func NewMemory() *Memory {
	return &Memory{games: make(map[string]*memoryEntry)}
}

// Load 返回对局的独立副本；对局不存在时返回包装了 ErrNotFound 的错误。
func (m *Memory) Load(_ context.Context, id string) (*model.Game, error) {
	entry := m.lookup(id)
	if entry == nil {
		return nil, fmt.Errorf("store: load %q: %w", id, ErrNotFound)
	}

	entry.mu.Lock()
	defer entry.mu.Unlock()
	return Clone(entry.game)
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
	entry, ok := m.games[g.ID]
	if !ok {
		entry = &memoryEntry{}
		m.games[g.ID] = entry
	}
	m.mu.Unlock()

	entry.mu.Lock()
	defer entry.mu.Unlock()
	entry.game = cloned
	return nil
}

// Delete 删除对局；对局不存在时视为成功。
func (m *Memory) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.games, id)
	return nil
}

// lookup 返回对局的容器；不存在时返回 nil。
func (m *Memory) lookup(id string) *memoryEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.games[id]
}
