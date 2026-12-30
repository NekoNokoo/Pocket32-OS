package bridge

import (
	"os"
	"os/exec"
	"path/filepath"
)

func (*windowsHost) openPanel(panel string, profile string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(exe), "Pocket32-Studio.exe"), "--"+panel, profile)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
