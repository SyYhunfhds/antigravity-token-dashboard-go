//go:build windows

package tray

import (
	"context"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"antigravity-token-dashboard-go/assets"
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/syncer"
	"antigravity-token-dashboard-go/internal/updater"
	"fyne.io/systray"
	"github.com/gogf/gf/v2/os/glog"
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	setClipboardData = user32.NewProc("SetClipboardData")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	globalFree       = kernel32.NewProc("GlobalFree")
	rtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

// Tray manages the Windows system tray icon and context menu via fyne.io/systray.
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

// Run starts the Windows systray message loop on the calling (main) goroutine
// and returns when Quit is triggered or ctx is cancelled.
func (t *Tray) Run(ctx context.Context, onQuit func()) {
	go func() {
		<-ctx.Done()
		t.Quit()
	}()

	onReady := func() {
		if icon, err := assets.ReadDashboardFile("favicon.ico"); err == nil && len(icon) > 0 {
			systray.SetIcon(icon)
		}
		systray.SetTitle("Antigravity 看板")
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
					if err := copyTextToClipboard(indexURL); err != nil {
						t.log.Warningf(ctx, "复制看板地址失败：%v", err)
					} else {
						t.log.Infof(ctx, "已复制看板地址到剪贴板：%s", indexURL)
					}
				case <-mOpen.ClickedCh:
					openWindowsURL(indexURL)
				case <-mSettings.ClickedCh:
					openWindowsURL(settingsURL)
				case <-mSync.ClickedCh:
					t.sched.Request(true)
					t.log.Info(ctx, "已通过托盘菜单触发手动同步")
				case <-mUpdate.ClickedCh:
					if t.upd != nil {
						go func() {
							_ = t.upd.Check(ctx)
						}()
					}
					openWindowsURL(settingsURL)
					t.log.Info(ctx, "已通过托盘菜单触发检查更新")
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

// Quit dismisses the system tray icon cleanly.
func (t *Tray) Quit() {
	t.quitOnce.Do(func() {
		systray.Quit()
	})
}

func openWindowsURL(target string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
}

func copyTextToClipboard(text string) error {
	encoded := utf16.Encode([]rune(text + "\x00"))
	byteLen := uintptr(len(encoded) * 2)

	r, _, err := openClipboard.Call(0)
	if r == 0 {
		return err
	}
	defer closeClipboard.Call()

	_, _, _ = emptyClipboard.Call()

	hMem, _, err := globalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return err
	}
	ptr, _, err := globalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = globalFree.Call(hMem)
		return err
	}
	_, _, _ = rtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&encoded[0])), byteLen)
	_, _, _ = globalUnlock.Call(hMem)

	res, _, err := setClipboardData.Call(cfUnicodeText, hMem)
	if res == 0 {
		_, _, _ = globalFree.Call(hMem)
		return err
	}
	return nil
}
