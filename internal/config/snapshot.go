package config

import "sync/atomic"

// Snapshot holds the last known-good config behind an atomic pointer.
// Reload means load, validate fully, then Store. A failed load keeps the old value.
type Snapshot struct {
	ptr atomic.Pointer[Config]
}

func NewSnapshot(cfg *Config) *Snapshot {
	s := &Snapshot{}
	if cfg != nil {
		s.ptr.Store(cfg)
	}
	return s
}

func (s *Snapshot) Load() *Config {
	if s == nil {
		return nil
	}
	return s.ptr.Load()
}

func (s *Snapshot) Store(cfg *Config) {
	s.ptr.Store(cfg)
}

// Reload loads path. On success it swaps the snapshot and returns the new
// config. On failure it keeps the last known good and returns the error.
func (s *Snapshot) Reload(path string) (*Config, error) {
	cfg, err := Load(path)
	if err != nil {
		return s.Load(), err
	}
	s.Store(cfg)
	return cfg, nil
}
