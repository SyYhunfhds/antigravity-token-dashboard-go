package main

import (
	"context"
	"flag"
	"fmt"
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

type cliFlag string

const (
	flagPort     cliFlag = "port"
	flagInterval cliFlag = "interval"
	flagOnce     cliFlag = "once"
	flagNoOpen   cliFlag = "no-open"
	flagHeadless cliFlag = "headless"
	flagAGDir    cliFlag = "antigravity-dir"
	flagOutDir   cliFlag = "output-dir"
	flagStateDir cliFlag = "state-dir"
	flagNoTeam   cliFlag = "disable-team"
	flagCfgFile  cliFlag = "gf.gcfg.file"
	flagCfgPath  cliFlag = "gf.gcfg.path"
)

type bootSpan time.Duration

const (
	openDelay bootSpan = bootSpan(300 * time.Millisecond)
)

func main() {
	debug.SetMemoryLimit(int64(softMemLimit))

	var (
		portFlag       int
		intervalSec    float64
		once           bool
		noOpen         bool
		headlessFlag   bool
		antigravityDir string
		outputDir      string
		stateDir       string
		disableTeam    bool
		gfCfgFile      string
		gfCfgPath      string
	)

	{
		flag.IntVar(&portFlag, string(flagPort), config.DefaultPort, "HTTP listen port on 127.0.0.1 (default from config.yaml or 18765)")
		flag.Float64Var(&intervalSec, string(flagInterval), 60, "Sync interval in seconds")
		flag.BoolVar(&once, string(flagOnce), false, "Run a single telemetry sync/export and exit")
		flag.BoolVar(&noOpen, string(flagNoOpen), false, "Do not open the browser automatically")
		flag.BoolVar(&headlessFlag, string(flagHeadless), false, "Run in headless telemetry-only mode without starting HTTP server")
		flag.StringVar(&antigravityDir, string(flagAGDir), "", "Primary Antigravity data directory (default: ~/.gemini/antigravity)")
		flag.StringVar(&outputDir, string(flagOutDir), "", "Optional directory to also write data.js/turns.js/meta.js/data.json/meta.json/turns.json")
		flag.StringVar(&stateDir, string(flagStateDir), "", "State directory (default: ~/.antigravity-token-dashboard)")
		flag.BoolVar(&disableTeam, string(flagNoTeam), false, "Disable family/team usage HTTPS sync")
		// Accept GoFrame official gcfg CLI flags so flag.Parse() never rejects them (gcfg reads os.Args automatically).
		flag.StringVar(&gfCfgFile, string(flagCfgFile), "", "GoFrame gcfg config file name")
		flag.StringVar(&gfCfgPath, string(flagCfgPath), "", "GoFrame gcfg config directory path")
		flag.Parse()
	}

	visited := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Load defaults via creasty/defaults, overlaid with GoFrame gcfg YAML if present (zero-config friendly).
	settings, cfgPath, cfgExists := config.LoadFromGCfg(ctx)

	// 2. Apply explicit CLI flag overrides only when provided on command line.
	var (
		effectivePort        = settings.Server.Port
		effectiveInterval    = time.Duration(settings.Server.IntervalSeconds) * time.Second
		effectiveAGDir       = config.EffectiveAntigravityDir(settings.Server.AntigravityDir)
		effectiveDisableTeam = !settings.Telemetry.TeamEnabled
		effectiveHeadless    = settings.Server.Headless
	)
	if visited[string(flagPort)] && portFlag >= 1 && portFlag <= 65535 {
		effectivePort = portFlag
	}
	if visited[string(flagInterval)] && intervalSec > 0 {
		effectiveInterval = time.Duration(intervalSec * float64(time.Second))
	}
	if visited[string(flagAGDir)] && antigravityDir != "" {
		effectiveAGDir = antigravityDir
	}
	if visited[string(flagNoTeam)] {
		effectiveDisableTeam = disableTeam
	}
	if visited[string(flagHeadless)] {
		effectiveHeadless = headlessFlag
	}
	if stateDir == "" {
		home, _ := os.UserHomeDir()
		stateDir = filepath.Join(home, ".antigravity-token-dashboard")
	}

	var (
		cfg = &config.AppConfig{
			Port:           effectivePort,
			PreferredPort:  effectivePort,
			Headless:       effectiveHeadless,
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
	)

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

	// Run initial sync before starting HTTP/browser so data is immediately ready
	if res, err := sched.RunOnce(); err != nil {
		log.Errorf(ctx, "首次同步失败：%v", err)
	} else if res != nil {
		log.Infof(ctx, "首次同步完成：conversations=%d export=%.2fs headless=%v", res.ConvoCount, res.ExportSeconds, effectiveHeadless)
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

	var (
		stopOnce sync.Once
		shutdown = func() {
			stopOnce.Do(func() {
				cancel()
				if srv.Running() {
					_ = srv.Stop()
				}
				tr.Quit()
			})
		}
	)
	cfg.OnStop = shutdown
	upd.SetRestartHook(func(exePath string, args []string) {
		if srv.Running() {
			_ = srv.Stop()
		}
		if spawnErr := updater.SpawnReplacement(exePath, args); spawnErr != nil {
			log.Errorf(ctx, "启动新版本进程失败：%v", spawnErr)
		}
		shutdown()
	})

	go sched.StartLoop(ctx)
	go upd.StartLoop(ctx)

	if effectiveHeadless {
		log.Infof(ctx, "已进入纯遥测无头模式（未监听 HTTP 端口，每 %.0f 秒同步，配置文件存在=%v，可通过系统托盘随时开启 Web）",
			effectiveInterval.Seconds(), cfg.ConfigExists)
	} else {
		port, startErr := srv.Start()
		if startErr != nil {
			log.Errorf(ctx, "HTTP 服务启动失败：%v", startErr)
			shutdown()
		} else {
			var (
				url = fmt.Sprintf("http://127.0.0.1:%d/index.html", port)
			)
			log.Infof(ctx, "GoFrame 看板地址：%s（每 %.0f 秒同步，配置文件存在=%v）",
				url, effectiveInterval.Seconds(), cfg.ConfigExists)
			if !noOpen {
				go func() {
					time.Sleep(time.Duration(openDelay))
					openBrowser(url)
				}()
			}
		}
	}

	// Signal handling for Ctrl+C / SIGTERM
	var (
		sigCh = make(chan os.Signal, 1)
	)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		shutdown()
	}()

	tr.Run(ctx, shutdown)
	if srv.Running() {
		_ = srv.Stop()
	}
	log.Info(ctx, "看板同步已停止。")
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
