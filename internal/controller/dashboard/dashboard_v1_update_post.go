package dashboard

import (
	"context"
	"net/http"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) UpdatePost(ctx context.Context, req *v1.UpdatePostReq) (res *v1.UpdatePostRes, err error) {
	if !c.checkDashboardAction(ctx, "update", true) {
		return nil, nil
	}
	g.RequestFromCtx(ctx).Response.WriteStatus(http.StatusConflict)
	return nil, nil
}
