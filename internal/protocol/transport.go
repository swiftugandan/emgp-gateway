package protocol

import (
	"context"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type transportStage struct {
	supported    []string
	supportedSet map[string]struct{}
	allowLegacy  bool
}

// NewTransportStage returns the PhaseTransport stage. Check order is
// Mcp-Method, then MCP-Protocol-Version (missing, mismatch, unsupported),
// then Mcp-Name.
func NewTransportStage(cfg config.Protocol) pipeline.Stage {
	supported := append([]string(nil), cfg.SupportedVersions...)
	set := make(map[string]struct{}, len(supported))
	for _, v := range supported {
		set[v] = struct{}{}
	}
	return &transportStage{
		supported:    supported,
		supportedSet: set,
		allowLegacy:  cfg.AllowLegacyClients,
	}
}

func (s *transportStage) Name() string { return "protocol.transport" }

func (s *transportStage) Phase() pipeline.Phase { return pipeline.PhaseTransport }

func (s *transportStage) Handle(_ context.Context, ex *pipeline.Exchange) error {
	if ex == nil || ex.Req == nil {
		return gwerr.Internal(nil)
	}
	if err := checkMethod(ex); err != nil {
		return err
	}
	if err := s.checkProtocol(ex); err != nil {
		return err
	}
	return checkName(ex)
}

func checkMethod(ex *pipeline.Exchange) error {
	body := ex.Req.Method
	if !ex.Transport.HasMethod {
		return gwerr.HeaderMissing(gwerr.HeaderMethod, body)
	}
	if ex.Transport.Method != body {
		return gwerr.HeaderMismatch(gwerr.HeaderMethod, body, ex.Transport.Method)
	}
	return nil
}

func (s *transportStage) checkProtocol(ex *pipeline.Exchange) error {
	meta, err := ex.Req.Meta()
	if err != nil {
		return err
	}
	if !ex.Transport.HasProtocolVersion {
		if s.allowLegacy {
			return nil
		}
		return gwerr.HeaderMissing(gwerr.HeaderProtocolVersion, meta.ProtocolVersion)
	}
	if meta.ProtocolVersion != "" && ex.Transport.ProtocolVersion != meta.ProtocolVersion {
		return gwerr.HeaderMismatch(gwerr.HeaderProtocolVersion, meta.ProtocolVersion, ex.Transport.ProtocolVersion)
	}
	if _, ok := s.supportedSet[ex.Transport.ProtocolVersion]; !ok {
		return gwerr.UnsupportedProtocolVersion(ex.Transport.ProtocolVersion, s.supported)
	}
	return nil
}
