package dashboard

import (
	"context"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

func (c *ControllerV1) SyncGet(ctx context.Context, req *v1.SyncGetReq) (res *v1.SyncGetRes, err error) {
	if !c.checkDashboardAction(ctx, "sync", false) {
		return nil, nil
	}
	st := c.sched.Status()
	syncing, _ := st["syncing"].(bool)
	queued, _ := st["queued"].(bool)
	revision, _ := st["revision"].(int)
	return &v1.SyncGetRes{
		Syncing:  syncing,
		Queued:   queued,
		Revision: revision,
	}, nil
}
