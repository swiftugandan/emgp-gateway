package tasks

import (
	"context"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
)

type guard struct {
	store Store
}

// NewGuard returns a Phase 600 stage for tasks/get, tasks/update and
// tasks/cancel. Unknown and foreign tasks both return task_not_owned.
func NewGuard(store Store) pipeline.Stage {
	return guard{store: store}
}

func (g guard) Name() string          { return "tasks.guard" }
func (g guard) Phase() pipeline.Phase { return pipeline.PhaseExtensions }

func (g guard) Handle(ctx context.Context, ex *pipeline.Exchange) error {
	if ex == nil || ex.Req == nil {
		return nil
	}
	switch ex.Req.Method {
	case "tasks/get", "tasks/update", "tasks/cancel":
	default:
		return nil
	}
	if g.store == nil {
		return gwerr.TaskNotOwned()
	}
	taskID, _ := ex.Req.StringParam("taskId")
	routeID := ""
	if ex.Route != nil {
		routeID = ex.Route.ID
	}
	o, err := g.store.Get(ctx, routeID, taskID)
	if err != nil || o.PrincipalKey != principalKey(ex) {
		return gwerr.TaskNotOwned()
	}
	return nil
}

func principalKey(ex *pipeline.Exchange) string {
	if ex == nil || ex.Principal == nil {
		return ""
	}
	return ex.Principal.Key()
}
