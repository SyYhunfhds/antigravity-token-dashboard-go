package dashboard

import (
	"context"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

func (c *ControllerV1) SyncGet(ctx context.Context, req *v1.SyncGetReq) (res *v1.SyncGetRes, err error) {
	if !c.checkDashboardAction(ctx, string(ActionSync), false) {
		return nil, nil
	}
	var (
		st = c.sched.Status()
	)
	return &v1.SyncGetRes{
		Syncing:   st.Syncing,
		Uploading: st.Uploading,
		Queued:    st.Queued,
		Revision:  st.Revision,
	}, nil
}
