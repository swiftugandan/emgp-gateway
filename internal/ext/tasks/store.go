package tasks

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"time"
)

const defaultMaxEntries = 8192

var (
	ErrNotFound = errors.New("task ownership not found")
	errClosed   = errors.New("task store closed")
)

type Ownership struct {
	RouteID      string
	TaskID       string
	PrincipalKey string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

type Store interface {
	Put(ctx context.Context, o Ownership) error
	Get(ctx context.Context, routeID, taskID string) (Ownership, error)
	Delete(ctx context.Context, routeID, taskID string) error
	Close() error
}

type memoryStore struct {
	mu     sync.Mutex
	max    int
	now    func() time.Time
	items  map[string]*list.Element
	order  *list.List
	closed bool
}

type memEntry struct {
	key string
	o   Ownership
}

// NewMemoryStore is an in-process LRU ownership map with expiry.
// maxEntries <= 0 uses 8192. now nil uses time.Now.
// The store is not shared across replicas.
func NewMemoryStore(maxEntries int, now func() time.Time) Store {
	if maxEntries <= 0 {
		maxEntries = defaultMaxEntries
	}
	if now == nil {
		now = time.Now
	}
	return &memoryStore{
		max:   maxEntries,
		now:   now,
		items: make(map[string]*list.Element),
		order: list.New(),
	}
}

func storeKey(routeID, taskID string) string {
	return routeID + "\x00" + taskID
}

func (s *memoryStore) Put(ctx context.Context, o Ownership) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errClosed
	}
	now := s.now()
	s.sweepLocked(now)
	k := storeKey(o.RouteID, o.TaskID)
	if el, ok := s.items[k]; ok {
		ent := el.Value.(*memEntry)
		ent.o = o
		s.order.MoveToFront(el)
		return nil
	}
	for s.order.Len() >= s.max {
		s.evictLRULocked()
	}
	ent := &memEntry{key: k, o: o}
	s.items[k] = s.order.PushFront(ent)
	return nil
}

func (s *memoryStore) Get(ctx context.Context, routeID, taskID string) (Ownership, error) {
	if err := ctx.Err(); err != nil {
		return Ownership{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Ownership{}, errClosed
	}
	now := s.now()
	k := storeKey(routeID, taskID)
	el, ok := s.items[k]
	if !ok {
		return Ownership{}, ErrNotFound
	}
	ent := el.Value.(*memEntry)
	if expired(ent.o, now) {
		s.removeLocked(el)
		return Ownership{}, ErrNotFound
	}
	s.order.MoveToFront(el)
	return ent.o, nil
}

func (s *memoryStore) Delete(ctx context.Context, routeID, taskID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errClosed
	}
	k := storeKey(routeID, taskID)
	if el, ok := s.items[k]; ok {
		s.removeLocked(el)
	}
	return nil
}

func (s *memoryStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.items = nil
	s.order = list.New()
	return nil
}

func (s *memoryStore) sweepLocked(now time.Time) {
	for el := s.order.Back(); el != nil; {
		prev := el.Prev()
		ent := el.Value.(*memEntry)
		if expired(ent.o, now) {
			s.removeLocked(el)
		}
		el = prev
	}
}

func (s *memoryStore) evictLRULocked() {
	el := s.order.Back()
	if el == nil {
		return
	}
	s.removeLocked(el)
}

func (s *memoryStore) removeLocked(el *list.Element) {
	ent := el.Value.(*memEntry)
	s.order.Remove(el)
	delete(s.items, ent.key)
}

func expired(o Ownership, now time.Time) bool {
	return !o.ExpiresAt.IsZero() && !o.ExpiresAt.After(now)
}
