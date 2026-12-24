package sysutil

import (
	"antigravity-token-dashboard-go/internal/config"
	"github.com/samber/do/v2"
)

// NewAutostartManagerWithInjector provides AutostartManager via samber/do.
func NewAutostartManagerWithInjector(i do.Injector) (*AutostartManager, error) {
	cfg, err := do.Invoke[*config.AppConfig](i)
	if err != nil {
		return nil, err
	}
	return NewAutostartManager(cfg.StateDir), nil
}

// Package registers AutostartManager into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewAutostartManagerWithInjector),
)
