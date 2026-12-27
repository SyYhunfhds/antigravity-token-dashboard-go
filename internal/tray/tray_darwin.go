//go:build darwin && cgo

package tray

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"

	"antigravity-token-dashboard-go/assets"
	"antigravity-token-dashboard-go/internal/config"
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
	quitOnce sync.Once
}

func New(cfg *config.AppConfig, log *glog.Logger, sched *syncer.Scheduler, upd *updater.Updater) *Tray {
	return &Tray{
		cfg:   cfg,
		log:   log,
		sched: sched,
		upd:   upd,
	}
}

// Run starts the macOS Cocoa menu bar loop on the calling (main) goroutine
// and returns when Quit is triggered or ctx is cancelled.
func (t *Tray) Run(ctx context.Context, onQuit func()) {
	go func() {
		<-ctx.Done()
		t.Quit()
	}()

	onReady := func() {
		if icon, err := assets.ReadConfigFile("tray_icon_mac.png"); err == nil && len(icon) > 0 {
			systray.SetTemplateIcon(icon, icon)
		} else {
			systray.SetTitle("AG")
		}
		systray.SetTooltip("Antigravity 额度与用量看板")

		addr := fmt.Sprintf("http://127.0.0.1:%d", t.cfg.Port)
		indexURL := addr + "/index.html"
		settingsURL := indexURL + "#/settings"

		mAddr := systray.AddMenuItem(fmt.Sprintf("监听地址: %s", addr), "点击复制看板地址到剪贴板")
		mOpen := systray.AddMenuItem("打开 Web 页面", "在默认浏览器中打开看板")
		mSettings := systray.AddMenuItem("设置", "打开看板 YAML 配置页面")
		mSync := systray.AddMenuItem("立即同步", "立即采集本地 Antigravity 会话数据")
		mUpdate := systray.AddMenuItem("检查更新", "检查 GitHub Releases 新版本")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("退出", "停止后台服务并退出")

		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-mAddr.ClickedCh:
					if err := copyTextMacClipboard(indexURL); err != nil {
						t.log.Warningf(ctx, "复制看板地址失败：%v", err)
					} else {
						t.log.Infof(ctx, "已复制看板地址到剪贴板：%s", indexURL)
					}
				case <-mOpen.ClickedCh:
					_ = exec.Command("open", indexURL).Start()
				case <-mSettings.ClickedCh:
					_ = exec.Command("open", settingsURL).Start()
				case <-mSync.ClickedCh:
					t.sched.Request(true)
					t.log.Info(ctx, "已通过状态栏菜单触发手动同步")
				case <-mUpdate.ClickedCh:
					if t.upd != nil {
						go func() {
							_ = t.upd.Check(ctx)
						}()
					}
					_ = exec.Command("open", settingsURL).Start()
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
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
