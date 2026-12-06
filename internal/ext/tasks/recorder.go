package tasks

import (
	"context"
	"encoding/json"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type recorder struct {
	store  Store
	maxTTL time.Duration
}

// NewRecorder records (routeID, taskId) → principal on any buffered
// result with resultType=task. Applies only to tools/call so other
// methods can stream.
func NewRecorder(store Store, maxTTL time.Duration) pipeline.ResponseHook {
	return recorder{store: store, maxTTL: maxTTL}
}

func (r recorder) Name() string { return "tasks.recorder" }

func (r recorder) Applies(ex *pipeline.Exchange) bool {
	return ex != nil && ex.Req != nil && ex.Req.Method == "tools/call"
}

func (r recorder) OnResponse(ctx context.Context, ex *pipeline.Exchange, resp *mcp.Response) error {
	if r.store == nil || resp == nil || ex == nil {
		return nil
	}
	result, ok, err := resp.Result()
	if err != nil || !ok {
		return nil
	}
	var resultType string
	if raw, found := result["resultType"]; found {
		_ = json.Unmarshal(raw, &resultType)
	}
	if resultType != "task" {
		return nil
	}
	var taskID string
	if raw, found := result["taskId"]; found {
		_ = json.Unmarshal(raw, &taskID)
	}
	if taskID == "" {
		return nil
	}
	ttl := r.maxTTL
	if raw, found := result["ttlMs"]; found {
		var ms float64
		if json.Unmarshal(raw, &ms) == nil && ms > 0 {
			parsed := time.Duration(ms) * time.Millisecond
			if ttl <= 0 || parsed < ttl {
				ttl = parsed
			}
		}
	}
	now := time.Now()
	routeID := ""
	if ex.Route != nil {
		routeID = ex.Route.ID
	}
	o := Ownership{
		RouteID:      routeID,
		TaskID:       taskID,
		PrincipalKey: principalKey(ex),
		CreatedAt:    now,
	}
	if ttl > 0 {
		o.ExpiresAt = now.Add(ttl)
	}
	_ = r.store.Put(ctx, o)
	return nil
}
