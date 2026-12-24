//go:build darwin

package sysutil

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const (
	darwinLabel      = "com.antigravity.token-dashboard-go"
	darwinPlistName  = "com.antigravity.token-dashboard-go.plist"
	prefFilename     = "autostart_go.json"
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

func (a *AutostartManager) prefPath() string {
	return filepath.Join(a.stateDir, prefFilename)
}

func (a *AutostartManager) plistPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", darwinPlistName)
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func (a *AutostartManager) plistBytes() []byte {
	workDir := filepath.Dir(a.exePath)
	content := fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8"?>`+"\n"+
			`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">`+"\n"+
			`<plist version="1.0">`+"\n"+
			`<dict>`+"\n"+
			`  <key>Label</key>`+"\n"+
			`  <string>%s</string>`+"\n"+
			`  <key>ProgramArguments</key>`+"\n"+
			`  <array>`+"\n"+
			`    <string>%s</string>`+"\n"+
			`    <string>--no-open</string>`+"\n"+
			`  </array>`+"\n"+
			`  <key>WorkingDirectory</key>`+"\n"+
			`  <string>%s</string>`+"\n"+
			`  <key>RunAtLoad</key>`+"\n"+
			`  <true/>`+"\n"+
			`  <key>KeepAlive</key>`+"\n"+
			`  <false/>`+"\n"+
			`</dict>`+"\n"+
			`</plist>`+"\n",
		xmlEscape(darwinLabel),
		xmlEscape(a.exePath),
		xmlEscape(workDir),
	)
	return []byte(content)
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

func (a *AutostartManager) installLocked() error {
	p := a.plistPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, a.plistBytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (a *AutostartManager) uninstallLocked() error {
	err := os.Remove(a.plistPath())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (a *AutostartManager) isInstalled() bool {
	st, err := os.Stat(a.plistPath())
	return err == nil && !st.IsDir()
}

// SyncOnStartup enables macOS LaunchAgent autostart by default on first run and keeps the executable path updated.
func (a *AutostartManager) SyncOnStartup() bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	pref := a.readPref()
	if pref != nil && !*pref {
		return false
	}
	existing, err := os.ReadFile(a.plistPath())
	if pref == nil || err != nil || !bytes.Equal(existing, a.plistBytes()) {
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
	out := map[string]any{
		"available": true,
		"supported": true,
		"enabled":   a.isInstalled(),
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
		if err := a.uninstallLocked(); err != nil {
			a.lastErr = err.Error()
			return a.viewLocked(a.isInstalled()), err
		}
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
