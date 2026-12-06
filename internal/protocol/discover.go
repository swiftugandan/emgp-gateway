package protocol

import (
	"context"
	"encoding/json"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

const (
	extTasks  = "io.modelcontextprotocol/tasks"
	extSkills = "io.modelcontextprotocol/skills"
	extUI     = "io.modelcontextprotocol/ui"
	extEvents = "io.modelcontextprotocol/events"
)

type discoverFilter struct {
	allowed    map[string]bool
	eventsPoll bool
}

// NewDiscoverFilter returns a response hook that keeps only extensions the
// route mediates. It buffers server/discover only.
func NewDiscoverFilter(route *config.Route) pipeline.ResponseHook {
	f := &discoverFilter{allowed: map[string]bool{}}
	if route == nil {
		return f
	}
	if route.Extensions.Tasks.Enabled {
		f.allowed[extTasks] = true
	}
	if route.Extensions.Skills.Enabled {
		f.allowed[extSkills] = true
	}
	if route.Extensions.UI.Enabled {
		f.allowed[extUI] = true
	}
	if route.Extensions.Events.Enabled {
		f.allowed[extEvents] = true
		if len(route.Extensions.Events.Delivery) == 0 {
			f.eventsPoll = true
		}
		for _, d := range route.Extensions.Events.Delivery {
			if d == "poll" {
				f.eventsPoll = true
			}
		}
	}
	return f
}

func (f *discoverFilter) Name() string { return "protocol.discover" }

func (f *discoverFilter) Applies(ex *pipeline.Exchange) bool {
	return ex != nil && ex.Req != nil && ex.Req.Method == "server/discover"
}

func (f *discoverFilter) OnResponse(_ context.Context, _ *pipeline.Exchange, resp *mcp.Response) error {
	if resp == nil || resp.Stream != nil {
		return nil
	}
	result, ok, err := resp.Result()
	if err != nil || !ok {
		return nil
	}
	rawCaps, ok := result["capabilities"]
	if !ok {
		return nil
	}
	var caps map[string]json.RawMessage
	if json.Unmarshal(rawCaps, &caps) != nil {
		return nil
	}
	rawExt, ok := caps["extensions"]
	if !ok {
		return nil
	}
	var ext map[string]json.RawMessage
	if json.Unmarshal(rawExt, &ext) != nil {
		return nil
	}
	filtered := make(map[string]json.RawMessage, len(f.allowed))
	for k, v := range ext {
		if !f.allowed[k] {
			continue
		}
		if k == extEvents {
			if !f.eventsPoll {
				continue
			}
			v = filterEventsDelivery(v)
		}
		filtered[k] = v
	}
	encoded, err := json.Marshal(filtered)
	if err != nil {
		return nil
	}
	caps["extensions"] = encoded
	return resp.SetResultField("capabilities", caps)
}

func filterEventsDelivery(raw json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return raw
	}
	if delivery, ok := obj["delivery"]; ok {
		var items []string
		if json.Unmarshal(delivery, &items) == nil {
			kept := make([]string, 0, len(items))
			for _, d := range items {
				if d == "poll" {
					kept = append(kept, d)
				}
			}
			if len(kept) == 0 {
				delete(obj, "delivery")
			} else {
				encoded, err := json.Marshal(kept)
				if err != nil {
					return raw
				}
				obj["delivery"] = encoded
			}
		}
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}
