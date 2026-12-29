//go:build windows

package task

import (
	"os"
	"os/exec"
	"syscall"
)

// SpawnDetachedSync launches a detached `agentkit task sync` background process on Windows.
func SpawnDetachedSync(binaryPath, vaultPath, project, repo string) error {
	args := []string{"task", "sync", "--project", project, "--quiet", "--background"}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	if vaultPath != "" {
		args = append(args, "--vault", vaultPath)
	}

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer devNull.Close()

	cmd := exec.Command(binaryPath, args...)
	cmd.Stdin = devNull
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x00000008 | 0x00000200, // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
		HideWindow:    true,
	}

	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}
