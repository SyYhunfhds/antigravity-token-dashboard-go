package tray

import (
	"time"

	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/server"
	"antigravity-token-dashboard-go/internal/syncer"
	"antigravity-token-dashboard-go/internal/updater"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

type menuText string

const (
	titleApp       menuText = "Antigravity 看板"
	titleMac       menuText = "AG"
	tipWeb         menuText = "Antigravity 额度与用量看板"
	tipHeadless    menuText = "Antigravity 纯遥测模式（后台静默上报）"
	labelAddrPref  menuText = "监听地址: "
	labelHeadless  menuText = "纯遥测模式（未开启 Web）"
	hintAddr       menuText = "点击复制看板地址到剪贴板"
	labelStopWeb   menuText = "关闭 Web 服务（切回纯遥测）"
	labelStartWeb  menuText = "启动 Web 服务"
	hintWeb        menuText = "热切换 Web 看板与纯遥测模式"
	labelOpen      menuText = "打开 Web 页面"
	hintOpen       menuText = "在默认浏览器中打开看板"
	labelSettings  menuText = "设置"
	hintSettings   menuText = "打开看板 YAML 配置页面"
	labelSync      menuText = "立即同步"
	hintSync       menuText = "立即采集本地 Antigravity 会话数据"
	labelUpdate    menuText = "检查更新"
	hintUpdate     menuText = "检查 GitHub Releases 新版本"
	labelNewVer    menuText = "发现新版本 "
	labelClickView menuText = "（点击查看）"
	labelQuit      menuText = "退出"
	hintQuit       menuText = "停止后台服务并退出"
	pathIndex      menuText = "/index.html"
	pathSettings   menuText = "/index.html#/settings"
	iconWin        menuText = "favicon.ico"
	iconMac        menuText = "tray_icon_mac.png"
)

type pollSpan time.Duration

const (
	updatePoll pollSpan = pollSpan(30 * time.Second)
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
	upd, err := do.Invoke[*updater.Updater](i)
	if err != nil {
		return nil, err
	}
	srv, err := do.Invoke[*server.Server](i)
	if err != nil {
		return nil, err
	}
	return New(cfg, log, sched, upd, srv), nil
}

// Package registers Tray into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewTrayWithInjector),
)
