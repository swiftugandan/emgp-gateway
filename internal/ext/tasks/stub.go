package tasks

import (
	"context"
	"errors"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type Ownership struct {
	RouteID       string
	TaskID        string
	PrincipalKey  string
	CreatedAt     time.Time
	ExpiresAt     time.Time
}

var ErrNotFound = errors.New("task ownership not found")

type Store interface {
	Put(ctx context.Context, o Ownership) error
	Get(ctx context.Context, routeID, taskID string) (Ownership, error)
	Delete(ctx context.Context, routeID, taskID string) error
	Close() error
}

type memoryStore struct{}

func (memoryStore) Put(context.Context, Ownership) error { return nil }
func (memoryStore) Get(context.Context, string, string) (Ownership, error) {
	return Ownership{}, ErrNotFound
}
func (memoryStore) Delete(context.Context, string, string) error { return nil }
func (memoryStore) Close() error                                 { return nil }

func NewMemoryStore(maxEntries int, now func() time.Time) Store {
	_ = maxEntries
	_ = now
	return memoryStore{}
}

func NewGuard(store Store) pipeline.Stage {
	_ = store
	return pipeline.NopStage{N: "tasks.guard", P: pipeline.PhaseExtensions}
}

func NewRecorder(store Store, maxTTL time.Duration) pipeline.ResponseHook {
	_ = store
	_ = maxTTL
	return pipeline.NopHook{N: "tasks.recorder"}
}
