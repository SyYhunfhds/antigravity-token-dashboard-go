//go:build darwin && cgo

package tray

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"antigravity-token-dashboard-go/assets"
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/server"
	"antigravity-token-dashboard-go/internal/syncer"
	"antigravity-token-dashboard-go/internal/updater"
	"fyne.io/systray"
	"github.com/gogf/gf/v2/os/glog"
)

// Tray manages the native macOS Cocoa menu bar icon and context menu via fyne.io/systray (requires CGO_ENABLED=1 on macOS).
type Tray struct {
	cfg      *config.AppConfig
	log      *glog.Logger
	sched    *syncer.Scheduler
	upd      *updater.Updater
	srv      *server.Server
	webMu    sync.Mutex
	quitOnce sync.Once
}

func New(
	cfg *config.AppConfig,
	log *glog.Logger,
	sched *syncer.Scheduler,
	upd *updater.Updater,
	srv *server.Server,
) *Tray {
	return &Tray{
		cfg:   cfg,
		log:   log,
		sched: sched,
		upd:   upd,
		srv:   srv,
	}
}

func (t *Tray) ensureWeb(ctx context.Context) (string, bool) {
	t.webMu.Lock()
	defer t.webMu.Unlock()

	if t.srv == nil {
		return "", false
	}
	if !t.srv.Running() {
		if _, err := t.srv.Start(); err != nil {
			t.log.Errorf(ctx, "启动 Web 服务失败：%v", err)
			return "", false
		}
	}
	if t.sched != nil {
		if err := t.sched.EnsureReady(); err != nil {
			t.log.Warningf(ctx, "准备 Web 数据快照失败：%v", err)
		}
	}
	var (
		base = t.srv.URL()
	)
	if base == "" {
		return "", false
	}
	return base, true
}

func (t *Tray) openPage(ctx context.Context, settings bool) {
	base, ok := t.ensureWeb(ctx)
	if !ok {
		return
	}
	var (
		target = base + string(pathIndex)
	)
	if settings {
		target = base + string(pathSettings)
	}
	_ = exec.Command("open", target).Start()
}

// Run starts the macOS Cocoa menu bar loop on the calling (main) goroutine
// and returns when Quit is triggered or ctx is cancelled.
func (t *Tray) Run(ctx context.Context, onQuit func()) {
	go func() {
		<-ctx.Done()
		t.Quit()
	}()

	onReady := func() {
		if icon, err := assets.ReadConfigFile(string(iconMac)); err == nil && len(icon) > 0 {
			systray.SetTemplateIcon(icon, icon)
		} else {
			systray.SetTitle(string(titleMac))
		}

		var (
			mAddr     = systray.AddMenuItem(string(labelHeadless), string(hintAddr))
			mWeb      = systray.AddMenuItem(string(labelStartWeb), string(hintWeb))
			mOpen     = systray.AddMenuItem(string(labelOpen), string(hintOpen))
			mSettings = systray.AddMenuItem(string(labelSettings), string(hintSettings))
			mSync     = systray.AddMenuItem(string(labelSync), string(hintSync))
			mUpdate   = systray.AddMenuItem(string(labelUpdate), string(hintUpdate))
		)
		systray.AddSeparator()
		var (
			mQuit = systray.AddMenuItem(string(labelQuit), string(hintQuit))
		)

		syncMenu := func(running bool, port int) {
			if running && port > 0 {
				var (
					addr = fmt.Sprintf("http://127.0.0.1:%d", port)
				)
				{
					systray.SetTooltip(string(tipWeb))
					mAddr.SetTitle(string(labelAddrPref) + addr)
					mAddr.Enable()
					mWeb.SetTitle(string(labelStopWeb))
				}
				return
			}
			{
				systray.SetTooltip(string(tipHeadless))
				mAddr.SetTitle(string(labelHeadless))
				mAddr.Disable()
				mWeb.SetTitle(string(labelStartWeb))
			}
		}

		syncUpdate := func() {
			if t.upd == nil {
				return
			}
			var (
				st = t.upd.Status()
			)
			if st.HasUpdate && st.LatestVersion != "" {
				mUpdate.SetTitle(string(labelNewVer) + st.LatestVersion + string(labelClickView))
				return
			}
			mUpdate.SetTitle(string(labelUpdate))
		}

		if t.srv != nil {
			syncMenu(t.srv.Running(), t.srv.Port())
			t.srv.OnState(syncMenu)
		} else {
			syncMenu(false, 0)
		}
		syncUpdate()

		go func() {
			var (
				ticker = time.NewTicker(time.Duration(updatePoll))
			)
			defer ticker.Stop()

			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					syncUpdate()
				case <-mAddr.ClickedCh:
					if t.srv == nil || !t.srv.Running() {
						continue
					}
					var (
						indexURL = t.srv.URL() + string(pathIndex)
					)
					if err := copyTextMacClipboard(indexURL); err != nil {
						t.log.Warningf(ctx, "复制看板地址失败：%v", err)
					} else {
						t.log.Infof(ctx, "已复制看板地址到剪贴板：%s", indexURL)
					}
				case <-mWeb.ClickedCh:
					go func() {
						if t.srv == nil {
							return
						}
						if t.srv.Running() {
							t.webMu.Lock()
							err := t.srv.Stop()
							t.webMu.Unlock()
							if err != nil {
								t.log.Errorf(ctx, "关闭 Web 服务失败：%v", err)
							} else {
								t.log.Info(ctx, "已通过状态栏关闭 Web 服务，切回纯遥测模式")
							}
							return
						}
						t.openPage(ctx, false)
						t.log.Info(ctx, "已通过状态栏启动 Web 服务并打开看板")
					}()
				case <-mOpen.ClickedCh:
					go t.openPage(ctx, false)
				case <-mSettings.ClickedCh:
					go t.openPage(ctx, true)
				case <-mSync.ClickedCh:
					t.sched.Request(true)
					t.log.Info(ctx, "已通过状态栏菜单触发手动同步")
				case <-mUpdate.ClickedCh:
					if t.upd != nil {
						go func() {
							_ = t.upd.Check(ctx)
							syncUpdate()
						}()
					}
					go t.openPage(ctx, true)
					t.log.Info(ctx, "已通过状态栏菜单触发检查更新")
				case <-mQuit.ClickedCh:
					if onQuit != nil {
						onQuit()
					}
					t.Quit()
					return
				}
			}
		}()
	}

	onExit := func() {}
	systray.Run(onReady, onExit)
}

// Quit dismisses the macOS menu bar icon cleanly.
func (t *Tray) Quit() {
	t.quitOnce.Do(func() {
		systray.Quit()
	})
}

func copyTextMacClipboard(text string) error {
	var (
		cmd = exec.Command("pbcopy")
	)
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
