package tasks

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryStoreStub(t *testing.T) {
	s := NewMemoryStore(1, time.Now)
	if err := s.Put(context.Background(), Ownership{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(context.Background(), "r", "t"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_ = s.Delete(context.Background(), "r", "t")
	_ = s.Close()
	g := NewGuard(s)
	if g.Name() == "" {
		t.Fatal("name")
	}
	h := NewRecorder(s, time.Hour)
	if h.Applies(nil) {
		t.Fatal("applies")
	}
}
