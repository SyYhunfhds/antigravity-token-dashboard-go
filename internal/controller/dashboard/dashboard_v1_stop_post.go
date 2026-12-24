package dashboard

import (
	"context"
	"net/http"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) StopPost(ctx context.Context, req *v1.StopPostReq) (res *v1.StopPostRes, err error) {
	if !c.checkDashboardAction(ctx, "stop", true) {
		return nil, nil
	}
	g.RequestFromCtx(ctx).Response.WriteHeader(http.StatusAccepted)
	go c.stopOnce.Do(func() {
		if c.cfg.OnStop != nil {
			c.cfg.OnStop()
		}
	})
	return nil, nil
}
