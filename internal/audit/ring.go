package audit

import "sync"

// DefaultRingCapacity is the number of sanitized events kept for Reader.Recent.
const DefaultRingCapacity = 1024

// ring is a fixed-capacity buffer of the most recent events. Recent returns
// newest first.
type ring struct {
	mu   sync.Mutex
	buf  []Event
	next int
	full bool
}

func newRing(n int) *ring {
	if n <= 0 {
		n = DefaultRingCapacity
	}
	return &ring{buf: make([]Event, n)}
}

func (r *ring) add(e Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf[r.next] = e
	r.next++
	if r.next == len(r.buf) {
		r.next = 0
		r.full = true
	}
}

func (r *ring) Recent(limit int, f Filter) []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.next
	if r.full {
		n = len(r.buf)
	}
	if n == 0 {
		return nil
	}
	if limit <= 0 || limit > n {
		limit = n
	}
	out := make([]Event, 0, limit)
	idx := r.next - 1
	if idx < 0 {
		idx = len(r.buf) - 1
	}
	for seen := 0; seen < n && len(out) < limit; seen++ {
		ev := r.buf[idx]
		if matchFilter(ev, f) {
			out = append(out, ev)
		}
		idx--
		if idx < 0 {
			idx = len(r.buf) - 1
		}
	}
	return out
}

func matchFilter(e Event, f Filter) bool {
	if f.Outcome != "" && e.Outcome != f.Outcome {
		return false
	}
	if f.Reason != "" && e.Reason != f.Reason {
		return false
	}
	if f.Route != "" && e.Route != f.Route {
		return false
	}
	return true
}
