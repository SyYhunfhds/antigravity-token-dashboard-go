package dashboard

import (
	"context"
	"net/http"
	"os"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) ThemePost(ctx context.Context, req *v1.ThemePostReq) (res *v1.ThemePostRes, err error) {
	if !c.checkDashboardAction(ctx, "theme", true) {
		return nil, nil
	}
	r := g.RequestFromCtx(ctx)
	if req.Theme != "light" && req.Theme != "dark" {
		r.Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}
	_ = os.MkdirAll(c.cfg.StateDir, 0o755)
	if err := os.WriteFile(c.themePath, []byte(req.Theme+"\n"), 0o644); err != nil {
		r.Response.WriteStatus(http.StatusServiceUnavailable)
		return nil, nil
	}
	r.Response.WriteHeader(http.StatusNoContent)
	return nil, nil
}
