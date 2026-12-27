//go:build !windows

package updater

import (
	"os"
	"os/exec"
	"syscall"
)

// ReplaceBinary writes <exe>.new (0755) in the same directory and atomically renames it over <exe>.
// Adjacent config.yaml, certs/, and user state directories are never touched.
func ReplaceBinary(exePath string, newBinPath string) error {
	var (
		staged = exePath + string(NewSuffix)
	)
	if err := copyToSameDir(newBinPath, staged); err != nil {
		return err
	}
	if err := os.Rename(staged, exePath); err != nil {
		_ = os.Remove(staged)
		return err
	}
	return nil
}

// SpawnReplacement starts the updated Unix executable in a new detached session.
func SpawnReplacement(exePath string, args []string) error {
	var (
		cmd = exec.Command(exePath, args...)
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	return cmd.Start()
}
