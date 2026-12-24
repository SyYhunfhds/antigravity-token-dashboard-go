//go:build linux

package sysutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	linuxDesktopName = "antigravity-token-dashboard-go.desktop"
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

func (a *AutostartManager) desktopPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "autostart", linuxDesktopName)
}

func xdgEscapeArg(arg string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"`", "\\`",
		`$`, `\$`,
		`%`, `%%`,
	)
	escaped := r.Replace(arg)
	if escaped == "" || strings.ContainsAny(arg, " \t\n\r\"'`\\$><~|&;()*?#") {
		return `"` + escaped + `"`
	}
	return escaped
}

func (a *AutostartManager) desktopBytes() []byte {
	execLine := xdgEscapeArg(a.exePath) + " --no-open"
	workDir := filepath.Dir(a.exePath)
	content := fmt.Sprintf(
		"[Desktop Entry]\n"+
			"Type=Application\n"+
			"Version=1.0\n"+
			"Name=Antigravity Token Dashboard\n"+
			"Comment=Start Antigravity token dashboard background sync at login\n"+
			"Exec=%s\n"+
			"Path=%s\n"+
			"Terminal=false\n"+
			"X-GNOME-Autostart-enabled=true\n",
		execLine,
		workDir,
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
	p := a.desktopPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, a.desktopBytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (a *AutostartManager) uninstallLocked() error {
	err := os.Remove(a.desktopPath())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (a *AutostartManager) isInstalled() bool {
	st, err := os.Stat(a.desktopPath())
	return err == nil && !st.IsDir()
}

// SyncOnStartup enables XDG autostart by default on first run and keeps the .desktop Exec path updated.
func (a *AutostartManager) SyncOnStartup() bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	pref := a.readPref()
	if pref != nil && !*pref {
		return false
	}
	existing, err := os.ReadFile(a.desktopPath())
	if pref == nil || err != nil || !bytes.Equal(existing, a.desktopBytes()) {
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
