package app

import "github.com/swiftugandan/emgp-gateway/internal/audit"

// AuditReader returns the ring behind App.Audit.
// audit.New returns a Sink that also implements Reader. A nil App, a nil
// sink, or a sink that does not implement Reader yields nil.
func (a *App) AuditReader() audit.Reader {
	if a == nil || a.Audit == nil {
		return nil
	}
	r, ok := a.Audit.(audit.Reader)
	if !ok {
		return nil
	}
	return r
}
