package dashboard

import (
	"context"
	"net/http"
	"strings"

	v1 "antigravity-token-dashboard-go/api/dashboard/v1"
	"antigravity-token-dashboard-go/internal/team"
	"github.com/gogf/gf/v2/frame/g"
)

type ActionName string

const (
	ActionTeam ActionName = "team-usage"
	ActionSync ActionName = "sync"
)

type FlagVal string

const (
	FlagOn FlagVal = "1"
)

func toTeamRes(v team.GroupView) *v1.TeamUsageGetRes {
	var (
		groups = make([]v1.GroupItem, 0, len(v.Groups))
	)
	for _, item := range v.Groups {
		groups = append(groups, v1.GroupItem{
			ID:   item.ID,
			Name: item.Name,
		})
	}

	var (
		res = &v1.TeamUsageGetRes{
			Member:    v.Member,
			Nickname:  v.Nickname,
			Color:     v.Color,
			Group:     v.Group,
			OwnGroup:  v.OwnGroup,
			IsPeeking: v.IsPeeking,
			Groups:    groups,
			Status:    v.Status,
			LastSync:  v.LastSync,
			Revision:  v.Revision,
		}
	)
	if v.HasData {
		var (
			members = v.Members
			rows    = v.Rows
			hourly  = v.Hourly
			splits  = v.CycleSplits
			colors  = v.MemberColors
		)
		res.Members = &members
		res.Rows = &rows
		res.Hourly = &hourly
		res.CycleSplits = &splits
		res.MemberColors = &colors
		if len(v.AccountQuota) > 0 {
			var (
				quota = v.AccountQuota
			)
			res.AccountQuota = &quota
		}
	}
	return res
}

func (c *ControllerV1) TeamUsageGet(ctx context.Context, req *v1.TeamUsageGetReq) (res *v1.TeamUsageGetRes, err error) {
	if !c.checkDashboardAction(ctx, string(ActionTeam), false) {
		return nil, nil
	}

	var (
		groupID = strings.TrimSpace(req.Group)
	)
	if groupID != "" && !team.ValidGroupID(groupID) {
		g.RequestFromCtx(ctx).Response.WriteStatus(http.StatusBadRequest)
		return nil, nil
	}

	var (
		pull = team.PullStale
	)
	if FlagVal(strings.TrimSpace(req.Local)) == FlagOn {
		pull = team.PullLocal
	} else if FlagVal(strings.TrimSpace(req.Force)) == FlagOn {
		pull = team.PullForce
	}
	var (
		view = c.teamCli.ViewGroup(ctx, groupID, req.Revision, pull)
	)
	return toTeamRes(view), nil
}
