package logger

import (
	"os"
	"strings"
	"time"

	"antigravity-token-dashboard-go/internal/config"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

const (
	LogFilePattern = "antigravity-dashboard-{Ymd}.log"
)

// ApplySettings updates the given logger and GoFrame's global default logger with LoggerSettings.
func ApplySettings(l *glog.Logger, s config.LoggerSettings) error {
	logPath := strings.TrimSpace(s.Path)
	if logPath == "" {
		var err error
		logPath, err = os.Getwd()
		if err != nil {
			logPath = "."
		}
	}
	if err := os.MkdirAll(logPath, 0o755); err != nil {
		return err
	}

	rotateSizeMB := s.RotateSizeMB
	if rotateSizeMB < 1 {
		rotateSizeMB = 10
	}
	expireDays := s.RotateExpireDays
	if expireDays < 1 {
		expireDays = 7
	}
	compress := s.RotateBackupCompress
	if compress < 0 || compress > 9 {
		compress = 9
	}
	retention := time.Duration(expireDays) * 24 * time.Hour

	cfg := glog.DefaultConfig()
	cfg.Path = logPath
	cfg.File = LogFilePattern
	cfg.Level = glog.LEVEL_ALL
	cfg.StdoutPrint = true
	cfg.RotateSize = int64(rotateSizeMB) * 1024 * 1024
	cfg.RotateExpire = retention
	cfg.RotateBackupExpire = retention
	cfg.RotateBackupCompress = compress

	if err := l.SetConfig(cfg); err != nil {
		return err
	}
	_ = g.Log().SetConfig(cfg)
	return nil
}

// NewLoggerWithInjector creates the application glog.Logger from AppConfig settings via samber/do.
func NewLoggerWithInjector(i do.Injector) (*glog.Logger, error) {
	settings := config.DefaultSettings().Logger
	if appCfg, err := do.Invoke[*config.AppConfig](i); err == nil && appCfg != nil {
		settings = appCfg.Settings.Logger
	}
	l := glog.New()
	if err := ApplySettings(l, settings); err != nil {
		return nil, err
	}
	return l, nil
}

// Package registers the glog.Logger into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewLoggerWithInjector),
)
