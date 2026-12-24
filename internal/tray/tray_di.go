package tray

import (
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/syncer"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

// NewTrayWithInjector constructs the platform system tray controller via samber/do.
func NewTrayWithInjector(i do.Injector) (*Tray, error) {
	cfg, err := do.Invoke[*config.AppConfig](i)
	if err != nil {
		return nil, err
	}
	log, err := do.Invoke[*glog.Logger](i)
	if err != nil {
		return nil, err
	}
	sched, err := do.Invoke[*syncer.Scheduler](i)
	if err != nil {
		return nil, err
	}
	return New(cfg, log, sched), nil
}

// Package registers Tray into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewTrayWithInjector),
)
