//go:build windows

package sysutil

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/windows/registry"
)

const (
	winRunKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	winApprovedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	winValueName   = "AntigravityTokenDashboardGo"
	prefFilename   = "autostart_go.json"
)

type AutostartManager struct {
	mu       sync.Mutex
	stateDir string
	exePath  string
	lastErr  string
}

func NewAutostartManager(stateDir string) *AutostartManager {
	exe, _ := os.Executable()
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	return &AutostartManager{
		stateDir: stateDir,
		exePath:  exe,
	}
}

func (a *AutostartManager) command() string {
	return `"` + a.exePath + `" --no-open`
}

func (a *AutostartManager) prefPath() string {
	return filepath.Join(a.stateDir, prefFilename)
}

func (a *AutostartManager) readPref() *bool {
	raw, err := os.ReadFile(a.prefPath())
	if err != nil {
		return nil
	}
	var data struct {
		Enabled *bool `json:"enabled"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return nil
	}
	return data.Enabled
}

func (a *AutostartManager) writePref(enabled bool) {
	_ = os.MkdirAll(a.stateDir, 0o755)
	raw, _ := json.Marshal(map[string]bool{"enabled": enabled})
	_ = os.WriteFile(a.prefPath(), append(raw, '\n'), 0o644)
}

func (a *AutostartManager) readEntry() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, winRunKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	val, _, err := k.GetStringValue(winValueName)
	if err != nil {
		return ""
	}
	return val
}

func (a *AutostartManager) isApprovedDisabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, winApprovedKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetBinaryValue(winValueName)
	if err != nil || len(val) == 0 {
		return false
	}
	return val[0] != 2 && val[0] != 6
}

func (a *AutostartManager) installLocked() error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, winRunKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	err = k.SetStringValue(winValueName, a.command())
	_ = k.Close()
	if err != nil {
		return err
	}
	if ak, err := registry.OpenKey(registry.CURRENT_USER, winApprovedKey, registry.SET_VALUE); err == nil {
		_ = ak.DeleteValue(winValueName)
		_ = ak.Close()
	}
	return nil
}

func (a *AutostartManager) uninstallLocked() error {
	if k, err := registry.OpenKey(registry.CURRENT_USER, winRunKey, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(winValueName)
		_ = k.Close()
	}
	if ak, err := registry.OpenKey(registry.CURRENT_USER, winApprovedKey, registry.SET_VALUE); err == nil {
		_ = ak.DeleteValue(winValueName)
		_ = ak.Close()
	}
	return nil
}

// SyncOnStartup enables autostart by default on first run and keeps the registry path updated.
func (a *AutostartManager) SyncOnStartup() bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	pref := a.readPref()
	if pref != nil && !*pref {
		return false
	}
	if pref != nil && *pref && a.isApprovedDisabled() {
		return false
	}
	if pref == nil || a.readEntry() != a.command() {
		if err := a.installLocked(); err != nil {
			a.lastErr = err.Error()
			return false
		}
	}
	if pref == nil {
		a.writePref(true)
	}
	a.lastErr = ""
	return true
}

func (a *AutostartManager) View() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	installed := a.readEntry() != "" && !a.isApprovedDisabled()
	out := map[string]any{
		"available": true,
		"supported": true,
		"enabled":   installed,
	}
	if a.lastErr != "" {
		out["error"] = a.lastErr
	}
	return out
}

func (a *AutostartManager) SetEnabled(enabled bool) (map[string]any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if enabled {
		if err := a.installLocked(); err != nil {
			a.lastErr = err.Error()
			return a.viewLocked(false), err
		}
	} else {
		_ = a.uninstallLocked()
	}

	a.writePref(enabled)
	a.lastErr = ""
	return a.viewLocked(enabled), nil
}

func (a *AutostartManager) viewLocked(enabled bool) map[string]any {
	out := map[string]any{
		"available": true,
		"supported": true,
		"enabled":   enabled,
	}
	if a.lastErr != "" {
		out["error"] = a.lastErr
	}
	return out
}
