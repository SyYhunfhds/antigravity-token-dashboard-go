//go:build windows

package updater

import (
	"os"
	"os/exec"
	"syscall"
)

type WinFlag uint32

const (
	CreateNewGroup  WinFlag = 0x00000200
	DetachedProcess WinFlag = 0x00000008
)

// ReplaceBinary atomically swaps the running Windows executable via <exe> -> <exe>.old, <exe>.new -> <exe>.
// Adjacent config.yaml, certs/, and user state directories are never touched.
func ReplaceBinary(exePath string, newBinPath string) error {
	var (
		staged = exePath + string(NewSuffix)
		backup = exePath + string(OldSuffix)
	)
	if err := copyToSameDir(newBinPath, staged); err != nil {
		return err
	}
	_ = os.Remove(backup)

	if err := os.Rename(exePath, backup); err != nil {
		_ = os.Remove(staged)
		return err
	}
	if err := os.Rename(staged, exePath); err != nil {
		_ = os.Rename(backup, exePath)
		_ = os.Remove(staged)
		return err
	}
	return nil
}

// SpawnReplacement starts the updated Windows executable detached from the current console/process group.
func SpawnReplacement(exePath string, args []string) error {
	var (
		cmd = exec.Command(exePath, args...)
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: uint32(CreateNewGroup) | uint32(DetachedProcess),
		HideWindow:    true,
	}
	return cmd.Start()
}
