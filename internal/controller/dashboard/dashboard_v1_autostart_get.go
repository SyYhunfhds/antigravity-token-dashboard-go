package dashboard

import (
	"context"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
)

func (c *ControllerV1) AutostartGet(ctx context.Context, req *v1.AutostartGetReq) (res *v1.AutostartGetRes, err error) {
	if !c.checkDashboardAction(ctx, "autostart", false) {
		return nil, nil
	}
	v := c.autostart.View()
	avail, _ := v["available"].(bool)
	supp, _ := v["supported"].(bool)
	en, _ := v["enabled"].(bool)
	errStr, _ := v["error"].(string)
	return &v1.AutostartGetRes{
		Available: avail,
		Supported: supp,
		Enabled:   en,
		Error:     errStr,
	}, nil
}
