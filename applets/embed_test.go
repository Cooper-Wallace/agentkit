package applets

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"io/fs"
	"strings"
	"testing"
)

type plasmoidMetadata struct {
	KPackageStructure string `json:"KPackageStructure"`
	KPlugin           struct {
		ID          string `json:"Id"`
		Name        string `json:"Name"`
		Description string `json:"Description"`
		Category    string `json:"Category"`
		Icon        string `json:"Icon"`
		Version     string `json:"Version"`
		License     string `json:"License"`
	} `json:"KPlugin"`
	PlasmaAPIMinVersion   string `json:"X-Plasma-API-Minimum-Version"`
	PlasmaNotification    string `json:"X-Plasma-NotificationArea"`
	PlasmaNotificationCat string `json:"X-Plasma-NotificationAreaCategory"`
}

type kcfgDocument struct {
	XMLName xml.Name `xml:"kcfg"`
	Groups  []struct {
		Name    string `xml:"name,attr"`
		Entries []struct {
			Name    string `xml:"name,attr"`
			Type    string `xml:"type,attr"`
			Default string `xml:"default"`
		} `xml:"entry"`
	} `xml:"group"`
}

func TestKDEPlasma6FS_MetadataValid(t *testing.T) {
	pkgFS, err := KDEPlasma6FS()
	if err != nil {
		t.Fatalf("KDEPlasma6FS() failed: %v", err)
	}

	raw, err := fs.ReadFile(pkgFS, "metadata.json")
	if err != nil {
		t.Fatalf("failed to read metadata.json: %v", err)
	}

	var meta plasmoidMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("metadata.json is invalid JSON: %v", err)
	}

	if meta.KPackageStructure != "Plasma/Applet" {
		t.Errorf("KPackageStructure = %q, want %q", meta.KPackageStructure, "Plasma/Applet")
	}
	if meta.KPlugin.ID != "org.agentkit.caffeine" {
		t.Errorf("KPlugin.Id = %q, want %q", meta.KPlugin.ID, "org.agentkit.caffeine")
	}
	if meta.KPlugin.Name != "AgentKit Caffeine" {
		t.Errorf("KPlugin.Name = %q, want %q", meta.KPlugin.Name, "AgentKit Caffeine")
	}
	if meta.KPlugin.Category != "System Information" {
		t.Errorf("KPlugin.Category = %q, want %q", meta.KPlugin.Category, "System Information")
	}
	if meta.KPlugin.Icon != "preferences-system-power-management" {
		t.Errorf("KPlugin.Icon = %q, want %q", meta.KPlugin.Icon, "preferences-system-power-management")
	}
	if meta.KPlugin.Version != "1.0.0" {
		t.Errorf("KPlugin.Version = %q, want %q", meta.KPlugin.Version, "1.0.0")
	}
	if meta.KPlugin.License != "MIT" {
		t.Errorf("KPlugin.License = %q, want %q", meta.KPlugin.License, "MIT")
	}
	if meta.PlasmaAPIMinVersion != "6.0" {
		t.Errorf("X-Plasma-API-Minimum-Version = %q, want %q", meta.PlasmaAPIMinVersion, "6.0")
	}
	if meta.PlasmaNotification != "true" {
		t.Errorf("X-Plasma-NotificationArea = %q, want %q", meta.PlasmaNotification, "true")
	}
	if meta.PlasmaNotificationCat != "SystemServices" {
		t.Errorf("X-Plasma-NotificationAreaCategory = %q, want %q", meta.PlasmaNotificationCat, "SystemServices")
	}
}

func TestKDEPlasma6FS_RequiredFilesExist(t *testing.T) {
	pkgFS, err := KDEPlasma6FS()
	if err != nil {
		t.Fatalf("KDEPlasma6FS() failed: %v", err)
	}

	requiredFiles := []string{
		"metadata.json",
		"contents/config/main.xml",
		"contents/config/config.qml",
		"contents/ui/configGeneral.qml",
		"contents/ui/CaffeineIcon.qml",
		"contents/ui/CompactRepresentation.qml",
		"contents/ui/FullRepresentation.qml",
		"contents/ui/main.qml",
	}

	for _, relPath := range requiredFiles {
		data, err := fs.ReadFile(pkgFS, relPath)
		if err != nil {
			t.Errorf("missing embedded file %q: %v", relPath, err)
			continue
		}
		if len(strings.TrimSpace(string(data))) == 0 {
			t.Errorf("embedded file %q is empty", relPath)
		}
	}
}

func TestKDEPlasma6FS_MainXMLConfigEntries(t *testing.T) {
	pkgFS, err := KDEPlasma6FS()
	if err != nil {
		t.Fatalf("KDEPlasma6FS() failed: %v", err)
	}

	raw, err := fs.ReadFile(pkgFS, "contents/config/main.xml")
	if err != nil {
		t.Fatalf("failed to read contents/config/main.xml: %v", err)
	}

	var doc kcfgDocument
	if err := xml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("contents/config/main.xml is invalid XML: %v", err)
	}

	entries := make(map[string]string)
	for _, g := range doc.Groups {
		for _, e := range g.Entries {
			entries[e.Name] = e.Default
		}
	}

	if got := entries["daemonHost"]; got != "127.0.0.1" {
		t.Errorf("daemonHost default = %q, want %q", got, "127.0.0.1")
	}
	if got := entries["daemonPort"]; got != "18820" {
		t.Errorf("daemonPort default = %q, want %q", got, "18820")
	}
}

func TestKDEPlasma6FS_MissingFileGuardedFailure(t *testing.T) {
	pkgFS, err := KDEPlasma6FS()
	if err != nil {
		t.Fatalf("KDEPlasma6FS() failed: %v", err)
	}

	_, err = fs.ReadFile(pkgFS, "contents/ui/nonexistent.qml")
	if err == nil {
		t.Fatal("expected error reading nonexistent file, got nil")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist, got %v", err)
	}
}
