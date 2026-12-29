//go:build !windows

package task

import (
	"os"
	"os/exec"
	"syscall"
)

// SpawnDetachedSync launches a fully detached `agentkit task sync` background process
// with stdin/stdout/stderr redirected to /dev/null and a new session (Setsid) so it
// never blocks synchronous Antigravity hook pipes.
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
		Setsid: true,
	}

	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}
