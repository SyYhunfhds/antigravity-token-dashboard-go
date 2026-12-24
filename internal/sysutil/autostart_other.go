//go:build !windows && !linux && !darwin

package sysutil

type AutostartManager struct{}

func NewAutostartManager(stateDir string) *AutostartManager {
	return &AutostartManager{}
}

func (a *AutostartManager) SyncOnStartup() bool {
	return false
}

func (a *AutostartManager) View() map[string]any {
	return map[string]any{
		"available": false,
		"supported": false,
		"enabled":   false,
	}
}

func (a *AutostartManager) SetEnabled(enabled bool) (map[string]any, error) {
	return a.View(), nil
}
