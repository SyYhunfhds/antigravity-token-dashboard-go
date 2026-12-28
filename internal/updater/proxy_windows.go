//go:build windows

package updater

import (
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/sys/windows/registry"
)

type RegKey string

const (
	WinNetPath RegKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	RegEnable  RegKey = "ProxyEnable"
	RegServer  RegKey = "ProxyServer"
	RegSkip    RegKey = "ProxyOverride"
)

type RegFlag uint64

const (
	ProxyOff RegFlag = 0
)

func sysProxy(req *http.Request) (*url.URL, bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, string(WinNetPath), registry.QUERY_VALUE)
	if err != nil {
		return nil, false
	}
	defer key.Close()

	enable, _, err := key.GetIntegerValue(string(RegEnable))
	if err != nil || enable == uint64(ProxyOff) {
		return nil, false
	}

	server, _, err := key.GetStringValue(string(RegServer))
	if err != nil || strings.TrimSpace(server) == "" {
		return nil, false
	}

	var (
		override, _, _ = key.GetStringValue(string(RegSkip))
	)
	u, skip := parseWinProxy(req.URL, server, override)
	if skip {
		return nil, true
	}
	if u != nil {
		return u, true
	}
	return nil, false
}
