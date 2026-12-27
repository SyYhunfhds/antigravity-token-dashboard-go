package dashboard

import (
	"context"
	"net/http"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

func (c *ControllerV1) SyncPost(ctx context.Context, req *v1.SyncPostReq) (res *v1.SyncPostRes, err error) {
	if !c.checkDashboardAction(ctx, string(ActionSync), true) {
		return nil, nil
	}
	var (
		auto = FlagVal(req.Auto) == FlagOn
		st   = c.sched.Request(!auto)
		out  = &v1.SyncPostRes{
			Syncing:   st.Syncing,
			Uploading: st.Uploading,
			Queued:    st.Queued,
			Revision:  st.Revision,
		}
	)
	c.writeJSON(ctx, http.StatusAccepted, out)
	return nil, nil
}
