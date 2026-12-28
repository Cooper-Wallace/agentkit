// Package applet manages installation and lifecycle of OS-native caffeine presentation applets.
package applet

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Cooper-Wallace/agentkit/applets"
)

// KDEPlasmoidID is the reverse-DNS KPlugin identifier for the AgentKit Caffeine KDE Plasma 6 widget.
const KDEPlasmoidID = "org.agentkit.caffeine"

// Options configures the KDE Plasma 6 Plasmoid manager.
type Options struct {
	DataDir  string
	SourceFS fs.FS
}

// StatusInfo describes the installation status or operation result for the KDE Plasma 6 Plasmoid.
type StatusInfo struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path"`
	Version   string `json:"version,omitempty"`
	DryRun    bool   `json:"dry_run,omitempty"`
}

type kpluginMetadata struct {
	KPlugin struct {
		ID      string `json:"Id"`
		Version string `json:"Version"`
	} `json:"KPlugin"`
}

// KDEManager installs, uninstalls, and inspects the embedded KDE Plasma 6 Plasmoid package.
type KDEManager struct {
	options Options
}

// NewKDEManager creates a KDEManager with the given options.
func NewKDEManager(opts Options) *KDEManager {
	return &KDEManager{options: opts}
}

// TargetPath resolves the user-local Plasma 6 plasmoids installation directory.
func (m *KDEManager) TargetPath() (string, error) {
	dataDir := m.options.DataDir
	if dataDir == "" {
		dataDir = os.Getenv("XDG_DATA_HOME")
		if dataDir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("failed to determine user home directory: %w", err)
			}
			dataDir = filepath.Join(home, ".local", "share")
		}
	}

	return filepath.Join(dataDir, "plasma", "plasmoids", KDEPlasmoidID), nil
}

func (m *KDEManager) resolveSourceFS() (fs.FS, error) {
	if m.options.SourceFS != nil {
		return m.options.SourceFS, nil
	}
	return applets.KDEPlasma6FS()
}

func parseMetadataVersion(data []byte) (string, error) {
	var meta kpluginMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return "", fmt.Errorf("failed to parse metadata.json: %w", err)
	}
	return meta.KPlugin.Version, nil
}

func readSourceMetadataVersion(src fs.FS) (string, error) {
	data, err := fs.ReadFile(src, "metadata.json")
	if err != nil {
		return "", fmt.Errorf("failed to read source metadata.json: %w", err)
	}
	return parseMetadataVersion(data)
}

// Status inspects whether the KDE Plasma 6 Plasmoid is installed and reads its metadata version.
func (m *KDEManager) Status() (StatusInfo, error) {
	target, err := m.TargetPath()
	if err != nil {
		return StatusInfo{}, err
	}

	metaPath := filepath.Join(target, "metadata.json")
	data, err := os.ReadFile(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return StatusInfo{
				Installed: false,
				Path:      target,
			}, nil
		}
		return StatusInfo{Path: target}, fmt.Errorf("failed to read installed metadata.json: %w", err)
	}

	version, err := parseMetadataVersion(data)
	if err != nil {
		return StatusInfo{Path: target}, err
	}

	return StatusInfo{
		Installed: true,
		Path:      target,
		Version:   version,
	}, nil
}

// Install copies the KDE Plasma 6 Plasmoid package files into TargetPath idempotently.
func (m *KDEManager) Install(dryRun bool) (StatusInfo, error) {
	target, err := m.TargetPath()
	if err != nil {
		return StatusInfo{}, err
	}
	if filepath.Base(target) != KDEPlasmoidID {
		return StatusInfo{Path: target}, fmt.Errorf("refusing to install to unexpected target path %q", target)
	}

	srcFS, err := m.resolveSourceFS()
	if err != nil {
		return StatusInfo{Path: target}, fmt.Errorf("failed to load embedded KDE Plasma 6 plasmoid: %w", err)
	}

	version, err := readSourceMetadataVersion(srcFS)
	if err != nil {
		return StatusInfo{Path: target}, err
	}

	if dryRun {
		if err := fs.WalkDir(srcFS, ".", func(relPath string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if relPath == "." || d.IsDir() {
				return nil
			}
			_, err := fs.ReadFile(srcFS, relPath)
			return err
		}); err != nil {
			return StatusInfo{Path: target}, fmt.Errorf("failed to validate plasmoid source files: %w", err)
		}

		return StatusInfo{
			Installed: true,
			Path:      target,
			Version:   version,
			DryRun:    true,
		}, nil
	}

	if err := os.MkdirAll(target, 0755); err != nil {
		return StatusInfo{Path: target}, fmt.Errorf("failed to create target plasmoid directory: %w", err)
	}

	err = fs.WalkDir(srcFS, ".", func(relPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if relPath == "." {
			return nil
		}

		destPath := filepath.Join(target, filepath.FromSlash(relPath))
		if d.IsDir() {
			if err := os.MkdirAll(destPath, 0755); err != nil {
				return fmt.Errorf("failed to create directory %q: %w", destPath, err)
			}
			return nil
		}

		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			return fmt.Errorf("failed to create parent directory for %q: %w", destPath, err)
		}

		data, err := fs.ReadFile(srcFS, relPath)
		if err != nil {
			return fmt.Errorf("failed to read source file %q: %w", relPath, err)
		}

		if err := os.WriteFile(destPath, data, 0644); err != nil {
			return fmt.Errorf("failed to write target file %q: %w", destPath, err)
		}
		return nil
	})
	if err != nil {
		return StatusInfo{Path: target}, err
	}

	return StatusInfo{
		Installed: true,
		Path:      target,
		Version:   version,
	}, nil
}

// Uninstall removes the installed KDE Plasma 6 Plasmoid directory idempotently.
func (m *KDEManager) Uninstall(dryRun bool) (StatusInfo, error) {
	target, err := m.TargetPath()
	if err != nil {
		return StatusInfo{}, err
	}
	if filepath.Base(target) != KDEPlasmoidID {
		return StatusInfo{Path: target}, fmt.Errorf("refusing to remove unexpected target path %q", target)
	}

	if dryRun {
		return StatusInfo{
			Installed: false,
			Path:      target,
			DryRun:    true,
		}, nil
	}

	if _, err := os.Stat(target); err != nil {
		if os.IsNotExist(err) {
			return StatusInfo{
				Installed: false,
				Path:      target,
			}, nil
		}
		return StatusInfo{Path: target}, fmt.Errorf("failed to inspect target plasmoid directory: %w", err)
	}

	if err := os.RemoveAll(target); err != nil {
		return StatusInfo{Path: target}, fmt.Errorf("failed to remove plasmoid directory: %w", err)
	}

	return StatusInfo{
		Installed: false,
		Path:      target,
	}, nil
}
