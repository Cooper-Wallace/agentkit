package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/Cooper-Wallace/agentkit/cli/internal/update"
)

func printUpdateHelp(w io.Writer) {
	fmt.Fprintln(w, `Usage: agentkit update [options]

Inspect and self-update agentkit from official GitHub Releases (SHA-256 verified).

Options:
  --check              Check if a newer release is available without modifying files.
  --force              Download and reinstall even if already on the target version.
  --dry-run            Preview update metadata and download targets without modifying files.
  --version <vX.Y.Z>   Install or inspect a specific release tag instead of latest.
  --json               Output machine-readable JSON.
  -h, --help           Show this help message.`)
}

func runUpdate(args []string, stdout, stderr io.Writer) int {
	opts := update.UpdateOptions{
		CurrentVersion: version,
	}
	asJSON := false
	versionFlagSeen := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-h", "--help":
			printUpdateHelp(stdout)
			return 0
		case "--check":
			opts.CheckOnly = true
		case "--force":
			opts.Force = true
		case "--dry-run":
			opts.DryRun = true
		case "--json":
			asJSON = true
		case "--version":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Missing value for --version")
				return 1
			}
			i++
			opts.TargetVersion = args[i]
			versionFlagSeen = true
		default:
			if strings.HasPrefix(arg, "--version=") {
				opts.TargetVersion = strings.TrimPrefix(arg, "--version=")
				versionFlagSeen = true
			} else {
				fmt.Fprintf(stderr, "Unknown flag for update: %s\n", arg)
				return 1
			}
		}
	}

	if versionFlagSeen && strings.TrimSpace(opts.TargetVersion) == "" {
		fmt.Fprintln(stderr, "Missing value for --version")
		return 1
	}

	info, err := update.ExecuteSelfUpdate(opts)
	if err != nil {
		fmt.Fprintf(stderr, "Update failed: %v\n", err)
		return 1
	}

	if asJSON {
		data, err := json.MarshalIndent(info, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "JSON marshal error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	if opts.CheckOnly {
		if info.UpdateAvailable {
			fmt.Fprintf(stdout, "Update available: agentkit %s -> %s (%s)\n", info.CurrentVersion, info.LatestVersion, info.AssetName)
			fmt.Fprintln(stdout, "Run 'agentkit update' to install.")
		} else {
			fmt.Fprintf(stdout, "agentkit is up to date (version %s).\n", info.CurrentVersion)
		}
		return 0
	}

	if opts.DryRun {
		fmt.Fprintf(stdout, "[DRY-RUN] Update check for agentkit:\n")
		fmt.Fprintf(stdout, "  Current version:  %s\n", info.CurrentVersion)
		fmt.Fprintf(stdout, "  Target version:   %s\n", info.LatestVersion)
		fmt.Fprintf(stdout, "  Update available: %v\n", info.UpdateAvailable)
		fmt.Fprintf(stdout, "  Asset:            %s\n", info.AssetName)
		fmt.Fprintf(stdout, "  Download URL:     %s\n", info.DownloadURL)
		fmt.Fprintf(stdout, "  Checksum URL:     %s\n", info.ChecksumURL)
		fmt.Fprintf(stdout, "  Target path:      %s\n", info.TargetPath)
		return 0
	}

	if !info.UpdateAvailable && !opts.Force {
		fmt.Fprintf(stdout, "agentkit is already up to date (version %s).\n", info.CurrentVersion)
		return 0
	}

	fmt.Fprintf(stdout, "[SUCCESS] Updated agentkit to version %s (%s)\n", info.LatestVersion, info.TargetPath)
	return 0
}
