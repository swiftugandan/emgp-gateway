package skills

import (
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

// CheckResourceURI is implemented by workstream C. F0 accepts every URI.
func CheckResourceURI(uri string) error {
	_ = uri
	return nil
}

func NewURIGuard() pipeline.Stage {
	return pipeline.NopStage{N: "skills.uri_guard", P: pipeline.PhaseExtensions}
}
