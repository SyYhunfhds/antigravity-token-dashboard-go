//go:build !windows && !(darwin && cgo)

package tray

import (
	"context"

	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/server"
	"antigravity-token-dashboard-go/internal/syncer"
	"antigravity-token-dashboard-go/internal/updater"
	"github.com/gogf/gf/v2/os/glog"
)

// Tray is a headless no-op implementation on non-Windows platforms.
type Tray struct{}

func New(
	cfg *config.AppConfig,
	log *glog.Logger,
	sched *syncer.Scheduler,
	upd *updater.Updater,
	srv *server.Server,
) *Tray {
	return &Tray{}
}

// Run blocks until ctx is cancelled.
func (t *Tray) Run(ctx context.Context, onQuit func()) {
	<-ctx.Done()
}

// Quit is a no-op on non-Windows platforms.
func (t *Tray) Quit() {}
