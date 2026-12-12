package tourankicore

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"testing"
	"time"

	"go.uber.org/zap"

	"touranki-core/internal/model"
	"touranki-core/internal/store"
)

func TestUnknownGamesDoNotRetainLocks(t *testing.T) {
	core := New(Options{Logger: zap.NewNop()})
	for i := range 32 {
		id := fmt.Sprintf("missing-%d", i)
		req := `{"protocol":1,"request_id":"r","game_id":"` + id + `","action":{"type":"state"}}`
		if _, err := core.Handle(t.Context(), []byte(req)); err != nil {
			t.Fatal(err)
		}
		if _, err := core.LegalActions(id, "p"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("LegalActions(%q): %v, want ErrNotFound", id, err)
		}
		if err := core.DeleteGame(t.Context(), "delete-"+id); err != nil {
			t.Fatalf("DeleteGame(delete-%s): %v", id, err)
		}
	}
	if n := len(core.locks); n != 0 {
		t.Fatalf("unknown games retained %d lock entries", n)
	}
}

// 在写入和删除前分别暂停，确保下一项请求已排队才放行当前请求。
type disposalStore struct {
	store.Store
	saving, deleting, resume chan struct{}
}

func (s *disposalStore) Save(ctx context.Context, game *model.Game) error {
	close(s.saving)
	<-s.resume
	return s.Store.Save(ctx, game)
}

func (s *disposalStore) Delete(ctx context.Context, id string) error {
	close(s.deleting)
	<-s.resume
	return s.Store.Delete(ctx, id)
}

func TestDeleteGameSerializesWithCreateAndLegalActions(t *testing.T) {
	s := &disposalStore{
		Store:    store.NewMemory(),
		saving:   make(chan struct{}),
		deleting: make(chan struct{}),
		resume:   make(chan struct{}),
	}
	defer close(s.resume)
	core := New(Options{Store: s, Logger: zap.NewNop()})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	waitForQueue := func() {
		t.Helper()
		for {
			core.mu.Lock()
			lock := core.locks["g"]
			queued := lock != nil && lock.refs == 2
			core.mu.Unlock()
			if queued {
				return
			}
			if ctx.Err() != nil {
				t.Fatal("request did not queue on the in-flight game's lock")
			}
			runtime.Gosched()
		}
	}

	created := make(chan error, 1)
	go func() {
		_, err := core.Handle(ctx, []byte(`{"protocol":1,"request_id":"r","game_id":"g","action":{"type":"create","seed":0,
			"players":[{"id":"a","name":"A"},{"id":"b","name":"B"},{"id":"c","name":"C"}]}}`))
		created <- err
	}()
	select {
	case <-s.saving:
	case err := <-created:
		t.Fatalf("create returned without saving: %v", err)
	}
	deleted := make(chan error, 1)
	go func() { deleted <- core.DeleteGame(ctx, "g") }()
	waitForQueue()
	s.resume <- struct{}{}
	if err := <-created; err != nil {
		t.Fatal(err)
	}
	<-s.deleting
	if _, err := core.LegalActions("other", "a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("independent query: %v", err)
	}
	queried := make(chan error, 1)
	go func() {
		_, err := core.LegalActions("g", "a")
		queried <- err
	}()
	waitForQueue()
	s.resume <- struct{}{}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	if err := <-queried; !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("LegalActions behind DeleteGame: %v, want ErrNotFound", err)
	}
	if n := len(core.locks); n != 0 {
		t.Fatalf("after draining requests, %d locks remain", n)
	}
}
