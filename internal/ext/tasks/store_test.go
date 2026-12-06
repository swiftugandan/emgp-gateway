package tasks

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestMemoryStorePutGetDelete(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	s := NewMemoryStore(8, func() time.Time { return now })
	ctx := context.Background()
	o := Ownership{RouteID: "r", TaskID: "t1", PrincipalKey: "alice", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := s.Put(ctx, o); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "r", "t1")
	if err != nil || got.PrincipalKey != "alice" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.Delete(ctx, "r", "t1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "r", "t1"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryStoreExpiryAndLRU(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	clock := now
	s := NewMemoryStore(2, func() time.Time { return clock })
	ctx := context.Background()
	put := func(id, owner string, exp time.Time) {
		t.Helper()
		if err := s.Put(ctx, Ownership{RouteID: "r", TaskID: id, PrincipalKey: owner, ExpiresAt: exp}); err != nil {
			t.Fatal(err)
		}
	}
	put("a", "alice", clock.Add(time.Hour))
	put("b", "bob", clock.Add(time.Hour))
	put("c", "carol", clock.Add(time.Hour))
	if _, err := s.Get(ctx, "r", "a"); !errors.Is(err, ErrNotFound) {
		t.Fatal("LRU should have evicted a")
	}
	if _, err := s.Get(ctx, "r", "b"); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(2 * time.Hour)
	if _, err := s.Get(ctx, "r", "b"); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired b")
	}
}

func TestMemoryStoreReplaceAndNilNow(t *testing.T) {
	s := NewMemoryStore(0, nil)
	ctx := context.Background()
	if err := s.Put(ctx, Ownership{RouteID: "r", TaskID: "t", PrincipalKey: "a", ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, Ownership{RouteID: "r", TaskID: "t", PrincipalKey: "b", ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "r", "t")
	if err != nil || got.PrincipalKey != "b" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestMemoryStoreClosedAndCanceled(t *testing.T) {
	s := NewMemoryStore(1, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Put(ctx, Ownership{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "r", "t"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "r", "t"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	live := context.Background()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(live, Ownership{TaskID: "x"}); !errors.Is(err, errClosed) {
		t.Fatal(err)
	}
	if _, err := s.Get(live, "r", "t"); !errors.Is(err, errClosed) {
		t.Fatal(err)
	}
	if err := s.Delete(live, "r", "t"); !errors.Is(err, errClosed) {
		t.Fatal(err)
	}
}

func TestMemoryStoreConcurrent(t *testing.T) {
	s := NewMemoryStore(256, time.Now)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := string(rune('A' + (i % 26)))
			owner := "p" + id
			_ = s.Put(ctx, Ownership{RouteID: "r", TaskID: id, PrincipalKey: owner, ExpiresAt: time.Now().Add(time.Minute)})
			_, _ = s.Get(ctx, "r", id)
			_ = s.Delete(ctx, "r", id)
		}(i)
	}
	wg.Wait()
	_ = s.Close()
}
