package store_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/store"
)

func newGame(id string, damage int) *model.Game {
	return &model.Game{
		ID:      id,
		Phase:   model.PhaseRunning,
		Players: []*model.Player{{ID: "p-1", Name: "A", Alive: true, Role: "reimu", Damage: damage}},
		Seq:     int64(damage),
	}
}

func TestMemory_SaveLoad(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory()
	game := newGame("g-1", 3)

	if err := memory.Save(ctx, game); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := memory.Load(ctx, "g-1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(loaded, game) {
		t.Fatalf("loaded = %+v, want %+v", loaded, game)
	}
}

func TestMemory_LoadUnknown(t *testing.T) {
	_, err := store.NewMemory().Load(context.Background(), "g-missing")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Load unknown game error = %v, want ErrNotFound", err)
	}
}

func TestMemory_IsolatesCallerState(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory()
	game := newGame("g-1", 3)

	if err := memory.Save(ctx, game); err != nil {
		t.Fatalf("Save: %v", err)
	}

	game.Players[0].Damage = 99
	loaded, err := memory.Load(ctx, "g-1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := loaded.Players[0].Damage; got != 3 {
		t.Errorf("after mutating the saved argument, stored damage = %d, want 3", got)
	}
}

func TestMemory_LoadReturnsCopy(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory()
	if err := memory.Save(ctx, newGame("g-1", 3)); err != nil {
		t.Fatalf("Save: %v", err)
	}

	first, err := memory.Load(ctx, "g-1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	first.Players[0].Damage = 77

	second, err := memory.Load(ctx, "g-1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := second.Players[0].Damage; got != 3 {
		t.Errorf("after mutating a loaded copy, stored damage = %d, want 3", got)
	}
}

func TestMemory_SaveOverwrites(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory()
	if err := memory.Save(ctx, newGame("g-1", 3)); err != nil {
		t.Fatalf("Save#1: %v", err)
	}
	if err := memory.Save(ctx, newGame("g-1", 8)); err != nil {
		t.Fatalf("Save#2: %v", err)
	}

	loaded, err := memory.Load(ctx, "g-1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := loaded.Players[0].Damage; got != 8 {
		t.Errorf("stored damage = %d, want 8", got)
	}
}

func TestMemory_Delete(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory()
	if err := memory.Save(ctx, newGame("g-1", 3)); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if err := memory.Delete(ctx, "g-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := memory.Load(ctx, "g-1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Load after Delete error = %v, want ErrNotFound", err)
	}
	if err := memory.Delete(ctx, "g-1"); err != nil {
		t.Fatalf("second Delete: %v", err)
	}
}

func TestMemory_ConcurrentDistinctGames(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory()

	const workers = 8
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			id := "g-" + string(rune('a'+n))
			for round := 0; round < 50; round++ {
				if err := memory.Save(ctx, newGame(id, round)); err != nil {
					t.Errorf("Save %s: %v", id, err)
					return
				}
				game, err := memory.Load(ctx, id)
				if err != nil {
					t.Errorf("Load %s: %v", id, err)
					return
				}
				if game.ID != id {
					t.Errorf("Load %s returned game %s", id, game.ID)
					return
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestMemory_ConcurrentSameGame(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory()

	const workers = 8
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for round := 0; round < 50; round++ {
				if err := memory.Save(ctx, newGame("g-1", n)); err != nil {
					t.Errorf("Save: %v", err)
					return
				}
				snapshot, err := memory.Load(ctx, "g-1")
				if err != nil {
					t.Errorf("Load: %v", err)
					return
				}
				if snapshot.Seq != int64(snapshot.Players[0].Damage) {
					t.Errorf("inconsistent snapshot: seq=%d damage=%d", snapshot.Seq, snapshot.Players[0].Damage)
					return
				}
				snapshot.Players[0].Damage = -1
			}
		}(i)
	}
	wg.Wait()

	loaded, err := memory.Load(ctx, "g-1")
	if err != nil {
		t.Fatalf("final Load: %v", err)
	}
	if got := loaded.Players[0].Damage; got < 0 || got >= workers {
		t.Errorf("final damage = %d, want one of the saved values 0..%d", got, workers-1)
	}
}

func TestMemory_ConcurrentDeleteAndPublish(t *testing.T) {
	ctx := t.Context()
	memory := store.NewMemory()
	for version := 1; version <= 32; version++ {
		previous := newGame("g-1", version-1)
		if err := memory.Save(ctx, previous); err != nil {
			t.Fatalf("Save previous: %v", err)
		}
		game := newGame("g-1", version)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			<-start
			if err := memory.Save(ctx, game); err != nil {
				t.Errorf("Save: %v", err)
			}
		})
		wg.Go(func() {
			<-start
			if err := memory.Delete(ctx, game.ID); err != nil {
				t.Errorf("Delete: %v", err)
			}
		})
		close(start)
		snapshot, err := memory.Load(ctx, game.ID)
		wg.Wait()

		// 读取可能在发布或删除的任一侧，只能看见完整快照或不存在。
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			t.Fatalf("Load while deleting and saving: %v", err)
		}
		if !reflect.DeepEqual(snapshot, previous) && !reflect.DeepEqual(snapshot, game) {
			t.Fatalf("invalid snapshot at version %d: %+v", version, snapshot)
		}
	}
}

func TestClone(t *testing.T) {
	game := newGame("g-1", 3)
	cloned, err := store.Clone(game)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	if cloned == game {
		t.Fatal("Clone returned the same pointer")
	}

	cloned.Players[0].Damage = 5
	if game.Players[0].Damage != 3 {
		t.Errorf("mutating clone changed original: %d", game.Players[0].Damage)
	}

	if _, err := store.Clone(nil); err == nil {
		t.Error("Clone(nil): expected error")
	}
}
