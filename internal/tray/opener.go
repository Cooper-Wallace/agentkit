package tray

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
)

// OpenURL validates that rawURL uses an http:// or https:// scheme and launches the OS browser.
func OpenURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		return fmt.Errorf("invalid URL %q: only http:// and https:// URLs are permitted", rawURL)
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("invalid URL %q: missing or malformed host", rawURL)
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", trimmed)
	case "darwin":
		cmd = exec.Command("open", trimmed)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", trimmed)
	default:
		return fmt.Errorf("unsupported operating system for opening URLs: %s", runtime.GOOS)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to launch browser for %q: %w", trimmed, err)
	}

	go func() {
		_ = cmd.Wait()
	}()

	return nil
}
