package applet

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestKDEManager_InstallStatusUninstall(t *testing.T) {
	dataDir := t.TempDir()
	mgr := NewKDEManager(Options{DataDir: dataDir})

	target, err := mgr.TargetPath()
	if err != nil {
		t.Fatalf("TargetPath() failed: %v", err)
	}
	wantTarget := filepath.Join(dataDir, "plasma", "plasmoids", KDEPlasmoidID)
	if target != wantTarget {
		t.Fatalf("TargetPath() = %q, want %q", target, wantTarget)
	}

	// Initial status should report not installed.
	st, err := mgr.Status()
	if err != nil {
		t.Fatalf("initial Status() failed: %v", err)
	}
	if st.Installed {
		t.Fatalf("expected Installed=false before install, got true")
	}

	// Install.
	st, err = mgr.Install(false)
	if err != nil {
		t.Fatalf("Install(false) failed: %v", err)
	}
	if !st.Installed || st.Version != "1.0.0" || st.Path != wantTarget || st.DryRun {
		t.Fatalf("unexpected Install status: %+v", st)
	}

	for _, rel := range []string{"metadata.json", filepath.Join("contents", "ui", "main.qml")} {
		p := filepath.Join(wantTarget, rel)
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("expected installed file %q to exist: %v", p, err)
		}
		if info.IsDir() {
			t.Fatalf("expected %q to be a regular file, got directory", p)
		}
	}

	// Idempotent re-install succeeds.
	st, err = mgr.Install(false)
	if err != nil {
		t.Fatalf("re-Install(false) failed: %v", err)
	}
	if !st.Installed || st.Version != "1.0.0" {
		t.Fatalf("unexpected re-Install status: %+v", st)
	}

	// Status reports installed and version 1.0.0.
	st, err = mgr.Status()
	if err != nil {
		t.Fatalf("Status() after install failed: %v", err)
	}
	if !st.Installed || st.Version != "1.0.0" || st.Path != wantTarget {
		t.Fatalf("unexpected Status() after install: %+v", st)
	}

	// Uninstall removes directory cleanly.
	st, err = mgr.Uninstall(false)
	if err != nil {
		t.Fatalf("Uninstall(false) failed: %v", err)
	}
	if st.Installed || st.Path != wantTarget || st.DryRun {
		t.Fatalf("unexpected Uninstall status: %+v", st)
	}
	if _, err := os.Stat(wantTarget); !os.IsNotExist(err) {
		t.Fatalf("expected target directory %q to be removed, stat err=%v", wantTarget, err)
	}

	// Second Uninstall is idempotent.
	st, err = mgr.Uninstall(false)
	if err != nil {
		t.Fatalf("second Uninstall(false) failed: %v", err)
	}
	if st.Installed {
		t.Fatalf("expected Installed=false after second uninstall")
	}

	// Status after uninstall reports not installed.
	st, err = mgr.Status()
	if err != nil {
		t.Fatalf("Status() after uninstall failed: %v", err)
	}
	if st.Installed {
		t.Fatalf("expected Installed=false after uninstall")
	}
}

func TestKDEManager_DryRun(t *testing.T) {
	dataDir := t.TempDir()
	mgr := NewKDEManager(Options{DataDir: dataDir})

	st, err := mgr.Install(true)
	if err != nil {
		t.Fatalf("Install(true) failed: %v", err)
	}
	if !st.Installed || !st.DryRun || st.Version != "1.0.0" {
		t.Fatalf("unexpected dry-run install status: %+v", st)
	}

	// Verify zero disk mutations occurred.
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatalf("ReadDir(%q) failed: %v", dataDir, err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected zero entries in %q after dry-run install, got %d", dataDir, len(entries))
	}

	// Now perform real install, then dry-run uninstall and ensure files remain intact.
	if _, err := mgr.Install(false); err != nil {
		t.Fatalf("Install(false) failed: %v", err)
	}

	st, err = mgr.Uninstall(true)
	if err != nil {
		t.Fatalf("Uninstall(true) failed: %v", err)
	}
	if st.Installed || !st.DryRun {
		t.Fatalf("unexpected dry-run uninstall status: %+v", st)
	}

	if _, err := os.Stat(filepath.Join(st.Path, "metadata.json")); err != nil {
		t.Fatalf("expected metadata.json to still exist after dry-run uninstall: %v", err)
	}
}

func TestKDEManager_GuardedFailures(t *testing.T) {
	// 1. DataDir points to an existing regular file.
	tmpDir := t.TempDir()
	fileAsDataDir := filepath.Join(tmpDir, "not-a-dir")
	if err := os.WriteFile(fileAsDataDir, []byte("blocker"), 0644); err != nil {
		t.Fatalf("failed to create blocker file: %v", err)
	}

	mgrFile := NewKDEManager(Options{DataDir: fileAsDataDir})
	if _, err := mgrFile.Install(false); err == nil {
		t.Fatal("expected Install(false) to fail when DataDir is a regular file, got nil")
	}

	// 2. SourceFS missing metadata.json.
	badFS := fstest.MapFS{
		"contents/ui/main.qml": &fstest.MapFile{
			Data: []byte("import QtQuick 2.15\nItem {}\n"),
		},
	}
	mgrBadSrc := NewKDEManager(Options{
		DataDir:  t.TempDir(),
		SourceFS: badFS,
	})
	if _, err := mgrBadSrc.Install(false); err == nil {
		t.Fatal("expected Install(false) to fail when SourceFS is missing metadata.json, got nil")
	}
	if _, err := mgrBadSrc.Install(true); err == nil {
		t.Fatal("expected Install(true) to fail when SourceFS is missing metadata.json, got nil")
	}
}
