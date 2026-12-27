package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"antigravity-token-dashboard-go/internal/catalog"
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/controller/dashboard"
	"antigravity-token-dashboard-go/internal/logger"
	"antigravity-token-dashboard-go/internal/rpc"
	"antigravity-token-dashboard-go/internal/server"
	"antigravity-token-dashboard-go/internal/syncer"
	"antigravity-token-dashboard-go/internal/sysutil"
	"antigravity-token-dashboard-go/internal/team"
	"antigravity-token-dashboard-go/internal/tray"
	"antigravity-token-dashboard-go/internal/updater"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

type memLimit int64

const (
	softMemLimit memLimit = 24 << 20
)

func main() {
	debug.SetMemoryLimit(int64(softMemLimit))

	var (
		portFlag       int
		intervalSec    float64
		once           bool
		noOpen         bool
		antigravityDir string
		outputDir      string
		stateDir       string
		disableTeam    bool
		gfCfgFile      string
		gfCfgPath      string
	)

	flag.IntVar(&portFlag, "port", config.DefaultPort, "HTTP listen port on 127.0.0.1 (default from config.yaml or 18765)")
	flag.Float64Var(&intervalSec, "interval", 60, "Sync interval in seconds")
	flag.BoolVar(&once, "once", false, "Run a single telemetry sync/export and exit")
	flag.BoolVar(&noOpen, "no-open", false, "Do not open the browser automatically")
	flag.StringVar(&antigravityDir, "antigravity-dir", "", "Primary Antigravity data directory (default: ~/.gemini/antigravity)")
	flag.StringVar(&outputDir, "output-dir", "", "Optional directory to also write data.js/turns.js/meta.js/data.json/meta.json/turns.json")
	flag.StringVar(&stateDir, "state-dir", "", "State directory (default: ~/.antigravity-token-dashboard)")
	flag.BoolVar(&disableTeam, "disable-team", false, "Disable family/team usage HTTPS sync")
	// Accept GoFrame official gcfg CLI flags so flag.Parse() never rejects them (gcfg reads os.Args automatically).
	flag.StringVar(&gfCfgFile, "gf.gcfg.file", "", "GoFrame gcfg config file name")
	flag.StringVar(&gfCfgPath, "gf.gcfg.path", "", "GoFrame gcfg config directory path")
	flag.Parse()

	visited := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Load defaults via creasty/defaults, overlaid with GoFrame gcfg YAML if present (zero-config friendly).
	settings, cfgPath, cfgExists := config.LoadFromGCfg(ctx)

	// 2. Apply explicit CLI flag overrides only when provided on command line.
	effectivePort := settings.Server.Port
	if visited["port"] && portFlag >= 1 && portFlag <= 65535 {
		effectivePort = portFlag
	}
	effectiveInterval := time.Duration(settings.Server.IntervalSeconds) * time.Second
	if visited["interval"] && intervalSec > 0 {
		effectiveInterval = time.Duration(intervalSec * float64(time.Second))
	}
	effectiveAGDir := config.EffectiveAntigravityDir(settings.Server.AntigravityDir)
	if visited["antigravity-dir"] && antigravityDir != "" {
		effectiveAGDir = antigravityDir
	}
	effectiveDisableTeam := !settings.Telemetry.TeamEnabled
	if visited["disable-team"] {
		effectiveDisableTeam = disableTeam
	}
	if stateDir == "" {
		home, _ := os.UserHomeDir()
		stateDir = filepath.Join(home, ".antigravity-token-dashboard")
	}

	cfg := &config.AppConfig{
		Port:           effectivePort,
		Interval:       effectiveInterval,
		Once:           once,
		NoOpen:         noOpen,
		AntigravityDir: effectiveAGDir,
		OutputDir:      outputDir,
		StateDir:       stateDir,
		TeamURL:        settings.Telemetry.TeamURL,
		TeamCAPath:     settings.Telemetry.CAFile,
		DisableTeam:    effectiveDisableTeam,
		ConfigPath:     cfgPath,
		ConfigExists:   cfgExists,
		Settings:       settings,
	}
	if !once {
		cfg.Port = pickPort(effectivePort)
		cfg.ListeningPort = cfg.Port
	}

	injector := do.New(
		config.Package,
		logger.Package,
		catalog.Package,
		rpc.Package,
		team.Package,
		sysutil.Package,
		syncer.Package,
		updater.Package,
		dashboard.Package,
		server.Package,
		tray.Package,
	)
	do.OverrideValue(injector, cfg)

	log, err := do.Invoke[*glog.Logger](injector)
	if err != nil {
		os.Exit(1)
	}

	sched, err := do.Invoke[*syncer.Scheduler](injector)
	if err != nil {
		log.Fatalf(ctx, "初始化调度器失败：%v", err)
	}

	if once {
		res, err := sched.RunOnce()
		if err != nil {
			log.Fatalf(ctx, "导出失败：%v", err)
		}
		log.Infof(ctx, "导出完成：conversations=%d export=%.2fs payload=%d bytes",
			res.ConvoCount, res.ExportSeconds, res.PayloadBytes)
		return
	}

	// Run initial sync before opening browser so data.js/data.json are immediately ready
	if res, err := sched.RunOnce(); err != nil {
		log.Errorf(ctx, "首次同步失败：%v", err)
	} else {
		log.Infof(ctx, "首次同步完成：conversations=%d export=%.2fs", res.ConvoCount, res.ExportSeconds)
	}

	autostart, err := do.Invoke[*sysutil.AutostartManager](injector)
	if err != nil {
		log.Fatalf(ctx, "初始化自启动管理器失败：%v", err)
	}
	autostart.SyncOnStartup()

	srv, err := do.Invoke[*server.Server](injector)
	if err != nil {
		log.Fatalf(ctx, "初始化 HTTP 服务失败：%v", err)
	}

	tr, err := do.Invoke[*tray.Tray](injector)
	if err != nil {
		log.Fatalf(ctx, "初始化系统托盘失败：%v", err)
	}

	upd, err := do.Invoke[*updater.Updater](injector)
	if err != nil {
		log.Fatalf(ctx, "初始化自动更新器失败：%v", err)
	}
	upd.CleanupOld()

	var stopOnce sync.Once
	shutdown := func() {
		stopOnce.Do(func() {
			cancel()
			_ = srv.Shutdown()
			tr.Quit()
		})
	}
	cfg.OnStop = shutdown
	upd.SetRestartHook(func(exePath string, args []string) {
		_ = srv.Shutdown()
		if spawnErr := updater.SpawnReplacement(exePath, args); spawnErr != nil {
			log.Errorf(ctx, "启动新版本进程失败：%v", spawnErr)
		}
		shutdown()
	})

	go sched.StartLoop(ctx)
	go upd.StartLoop(ctx)

	url := fmt.Sprintf("http://127.0.0.1:%d/index.html", cfg.Port)
	log.Infof(ctx, "GoFrame 看板地址：%s（每 %.0f 秒同步，配置文件存在=%v）",
		url, effectiveInterval.Seconds(), cfg.ConfigExists)
	if !noOpen {
		go func() {
			time.Sleep(300 * time.Millisecond)
			openBrowser(url)
		}()
	}

	// Signal handling for Ctrl+C / SIGTERM
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		shutdown()
	}()

	// Run HTTP server in a goroutine so the main goroutine can host the Windows systray message loop.
	go func() {
		if err := srv.Start(); err != nil {
			log.Errorf(ctx, "HTTP 服务启动失败：%v", err)
			shutdown()
		}
	}()

	tr.Run(ctx, shutdown)
	_ = srv.Shutdown()
	log.Info(ctx, "看板同步已停止。")
}

func pickPort(requested int) int {
	preferred := config.DefaultPort
	if requested >= 1 && requested <= 65535 {
		preferred = requested
	}
	if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferred)); err == nil {
		_ = ln.Close()
		return preferred
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return preferred
	}
	p := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return p
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}
