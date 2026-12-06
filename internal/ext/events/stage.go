package events

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type openStage struct {
	sealer Sealer
}

func NewOpenStage(s Sealer) pipeline.Stage {
	return openStage{sealer: s}
}

func (openStage) Name() string          { return "events.open" }
func (openStage) Phase() pipeline.Phase { return pipeline.PhaseExtensions }

func (o openStage) Handle(_ context.Context, ex *pipeline.Exchange) error {
	if ex == nil || ex.Req == nil || ex.Req.Method != "events/poll" || o.sealer == nil {
		return nil
	}
	raw, ok := ex.Req.Params["cursor"]
	if !ok {
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	sealed, isString := ex.Req.StringParam("cursor")
	if !isString || sealed == "" {
		return gwerr.InvalidCursor()
	}
	up, err := o.sealer.Open(bindingOf(ex), sealed)
	if err != nil {
		if errors.Is(err, ErrCursorForeign) {
			return gwerr.CursorNotOwned()
		}
		return gwerr.InvalidCursor()
	}
	return ex.Req.SetParam("cursor", up)
}

type sealHook struct {
	sealer Sealer
}

func NewSealHook(s Sealer) pipeline.ResponseHook {
	return sealHook{sealer: s}
}

func (sealHook) Name() string { return "events.seal" }

func (h sealHook) Applies(ex *pipeline.Exchange) bool {
	return ex != nil && ex.Req != nil && ex.Req.Method == "events/poll"
}

func (h sealHook) OnResponse(_ context.Context, ex *pipeline.Exchange, resp *mcp.Response) error {
	if h.sealer == nil || resp == nil {
		return nil
	}
	result, ok, err := resp.Result()
	if err != nil || !ok {
		return nil
	}
	raw, found := result["cursor"]
	if !found {
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	var upstream string
	if err := json.Unmarshal(raw, &upstream); err != nil {
		return nil
	}
	sealed, err := h.sealer.Seal(bindingOf(ex), upstream)
	if err != nil {
		return gwerr.Internal(err)
	}
	return resp.SetResultField("cursor", sealed)
}

func bindingOf(ex *pipeline.Exchange) Binding {
	b := Binding{}
	if ex == nil {
		return b
	}
	if ex.Route != nil {
		b.RouteID = ex.Route.ID
	}
	if ex.Principal != nil {
		b.PrincipalKey = ex.Principal.Key()
	}
	if ex.Req != nil {
		b.EventName, _ = ex.Req.StringParam("name")
	}
	return b
}
