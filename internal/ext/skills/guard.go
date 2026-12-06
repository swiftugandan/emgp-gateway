package skills

import (
	"context"

	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type uriGuard struct{}

// NewURIGuard returns a Phase 600 stage that rejects unsafe resource
// URIs on resources/read and skills/get.
func NewURIGuard() pipeline.Stage {
	return uriGuard{}
}

func (uriGuard) Name() string          { return "skills.uri_guard" }
func (uriGuard) Phase() pipeline.Phase { return pipeline.PhaseExtensions }

func (uriGuard) Handle(_ context.Context, ex *pipeline.Exchange) error {
	if ex == nil || ex.Req == nil {
		return nil
	}
	switch ex.Req.Method {
	case "resources/read", "skills/get":
	default:
		return nil
	}
	uri, ok := ex.Req.StringParam("uri")
	if !ok {
		return nil
	}
	return CheckResourceURI(uri)
}
