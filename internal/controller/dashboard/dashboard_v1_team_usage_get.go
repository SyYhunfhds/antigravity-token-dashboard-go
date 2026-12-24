package dashboard

import (
	"context"
	"net/http"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

func (c *ControllerV1) TeamUsageGet(ctx context.Context, req *v1.TeamUsageGetReq) (res *v1.TeamUsageGetRes, err error) {
	if !c.checkDashboardAction(ctx, "team-usage", false) {
		return nil, nil
	}
	c.writeJSON(ctx, http.StatusOK, c.teamCli.View(req.Revision))
	return nil, nil
}
