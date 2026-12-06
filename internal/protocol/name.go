package protocol

import (
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

func checkName(ex *pipeline.Exchange) error {
	param, required := mcp.NameParam(ex.Req.Method)
	if !required {
		return nil
	}
	expected, _ := ex.Req.StringParam(param)
	if !ex.Transport.HasName {
		return gwerr.HeaderMissing(gwerr.HeaderName, expected)
	}
	if ex.Transport.Name != expected {
		return gwerr.HeaderNameMismatch(param, expected, ex.Transport.Name)
	}
	return nil
}
