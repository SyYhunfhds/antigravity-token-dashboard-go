package dashboard

import (
	"context"
	"encoding/json"
	"net/http"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) AutostartPost(ctx context.Context, req *v1.AutostartPostReq) (res *v1.AutostartPostRes, err error) {
	if !c.checkDashboardAction(ctx, "autostart", true) {
		return nil, nil
	}
	r := g.RequestFromCtx(ctx)
	var body map[string]any
	if err := json.Unmarshal(r.GetBody(), &body); err != nil || len(body) != 1 {
		r.Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}
	enabled, ok := body["enabled"].(bool)
	if !ok {
		r.Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}
	state, setErr := c.autostart.SetEnabled(enabled)
	if setErr != nil {
		c.writeJSON(ctx, http.StatusServiceUnavailable, state)
		return nil, nil
	}
	c.writeJSON(ctx, http.StatusOK, state)
	return nil, nil
}
