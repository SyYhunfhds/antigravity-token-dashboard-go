package dashboard

import (
	"context"
	"net/http"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

func (c *ControllerV1) SyncPost(ctx context.Context, req *v1.SyncPostReq) (res *v1.SyncPostRes, err error) {
	if !c.checkDashboardAction(ctx, "sync", true) {
		return nil, nil
	}
	auto := req.Auto == "1"
	st := c.sched.Request(!auto)
	syncing, _ := st["syncing"].(bool)
	queued, _ := st["queued"].(bool)
	revision, _ := st["revision"].(int)
	out := &v1.SyncPostRes{
		Syncing:  syncing,
		Queued:   queued,
		Revision: revision,
	}
	c.writeJSON(ctx, http.StatusAccepted, out)
	return nil, nil
}
