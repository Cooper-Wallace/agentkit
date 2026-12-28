package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createTestTarGzArchive(binaryName string, content []byte) ([]byte, error) {
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)

	hdr := &tar.Header{
		Name: binaryName,
		Mode: 0755,
		Size: int64(len(content)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return nil, err
	}
	if _, err := tw.Write(content); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gzw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func createTestZipArchive(binaryName string, content []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	f, err := zw.Create(binaryName)
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(content); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func TestParseSemVer(t *testing.T) {
	tests := []struct {
		tag       string
		wantMaj   int
		wantMin   int
		wantPatch int
		wantOk    bool
	}{
		{tag: "v1.2.3", wantMaj: 1, wantMin: 2, wantPatch: 3, wantOk: true},
		{tag: "1.2.3", wantMaj: 1, wantMin: 2, wantPatch: 3, wantOk: true},
		{tag: "v0.0.1", wantMaj: 0, wantMin: 0, wantPatch: 1, wantOk: true},
		{tag: "  v10.20.30  ", wantMaj: 10, wantMin: 20, wantPatch: 30, wantOk: true},
		{tag: "invalid", wantMaj: 0, wantMin: 0, wantPatch: 0, wantOk: false},
		{tag: "1.2", wantMaj: 0, wantMin: 0, wantPatch: 0, wantOk: false},
		{tag: "1.2.3.4", wantMaj: 0, wantMin: 0, wantPatch: 0, wantOk: false},
		{tag: "", wantMaj: 0, wantMin: 0, wantPatch: 0, wantOk: false},
	}

	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			maj, min, patch, ok := ParseSemVer(tt.tag)
			if ok != tt.wantOk || maj != tt.wantMaj || min != tt.wantMin || patch != tt.wantPatch {
				t.Errorf("ParseSemVer(%q) = (%d, %d, %d, %v); want (%d, %d, %d, %v)",
					tt.tag, maj, min, patch, ok, tt.wantMaj, tt.wantMin, tt.wantPatch, tt.wantOk)
			}
		})
	}
}

func TestCheckForUpdate_LatestAndPlatform(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		osName, archName := getTargetPlatform()
		assetName := fmt.Sprintf("agentkit_1.3.0_%s_%s.tar.gz", osName, archName)
		resp := githubRelease{
			TagName: "v1.3.0",
			Assets: []githubAsset{
				{Name: assetName, BrowserDownloadURL: "http://example.com/" + assetName},
				{Name: "checksums.txt", BrowserDownloadURL: "http://example.com/checksums.txt"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	cleanup := SetGitHubLatestReleaseURLForTesting(server.URL)
	defer cleanup()

	info, err := CheckForUpdate("1.2.0", server.Client())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !info.UpdateAvailable {
		t.Errorf("expected UpdateAvailable true")
	}
	if info.CurrentVersion != "1.2.0" || info.LatestVersion != "1.3.0" {
		t.Errorf("unexpected versions: %+v", info)
	}
	if !strings.HasPrefix(info.DownloadURL, "http://example.com/agentkit_1.3.0_") {
		t.Errorf("unexpected DownloadURL: %s", info.DownloadURL)
	}
	if info.ChecksumURL != "http://example.com/checksums.txt" {
		t.Errorf("unexpected ChecksumURL: %s", info.ChecksumURL)
	}

	// Same version or newer current version -> UpdateAvailable false
	infoSame, err := CheckForUpdate("1.3.0", server.Client())
	if err != nil || infoSame.UpdateAvailable {
		t.Errorf("expected no update for same version, got info=%+v err=%v", infoSame, err)
	}
	infoNewer, err := CheckForUpdate("1.4.0", server.Client())
	if err != nil || infoNewer.UpdateAvailable {
		t.Errorf("expected no update when current is newer, got info=%+v err=%v", infoNewer, err)
	}
}

func TestCheckForVersion_TagAndWindowsZip(t *testing.T) {
	resetPlatform := SetTargetPlatformForTesting("windows", "amd64")
	defer resetPlatform()

	var requestedPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPath = r.URL.Path
		resp := githubRelease{
			TagName: "v1.2.5",
			Assets: []githubAsset{
				{Name: "agentkit_1.2.5_windows_amd64.zip", BrowserDownloadURL: "http://example.com/agentkit_1.2.5_windows_amd64.zip"},
				{Name: "checksums.txt", BrowserDownloadURL: "http://example.com/checksums.txt"},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	cleanup := SetGitHubTagReleaseBaseURLForTesting(server.URL + "/releases/tags")
	defer cleanup()

	info, err := CheckForVersion("1.3.0", "1.2.5", server.Client())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if requestedPath != "/releases/tags/v1.2.5" {
		t.Errorf("expected tag request /releases/tags/v1.2.5, got %s", requestedPath)
	}
	if !info.UpdateAvailable {
		t.Errorf("expected UpdateAvailable true when pinning a different version")
	}
	if info.AssetName != "agentkit_1.2.5_windows_amd64.zip" {
		t.Errorf("unexpected asset name: %s", info.AssetName)
	}
}

func TestCheckForVersion_GuardedFailures(t *testing.T) {
	// Invalid version path traversal
	if _, err := CheckForVersion("1.0.0", "../v1.2.3", nil); err == nil {
		t.Errorf("expected error for version containing '..'")
	}
	if _, err := CheckForVersion("1.0.0", "v1.2/3", nil); err == nil {
		t.Errorf("expected error for version containing '/'")
	}

	// Non-200 response
	s404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer s404.Close()
	c1 := SetGitHubLatestReleaseURLForTesting(s404.URL)
	if _, err := CheckForUpdate("1.0.0", s404.Client()); err == nil {
		t.Errorf("expected error on HTTP 404")
	}
	c1()

	// Invalid JSON
	sBadJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{not-json"))
	}))
	defer sBadJSON.Close()
	c2 := SetGitHubLatestReleaseURLForTesting(sBadJSON.URL)
	if _, err := CheckForUpdate("1.0.0", sBadJSON.Client()); err == nil {
		t.Errorf("expected error on invalid JSON")
	}
	c2()

	// Missing tag_name
	sEmptyTag := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name": ""}`))
	}))
	defer sEmptyTag.Close()
	c3 := SetGitHubLatestReleaseURLForTesting(sEmptyTag.URL)
	if _, err := CheckForUpdate("1.0.0", sEmptyTag.Client()); err == nil {
		t.Errorf("expected error on empty tag_name")
	}
	c3()
}

func TestExecuteSelfUpdate_CheckOnlyAndDryRun(t *testing.T) {
	tmpDir := t.TempDir()
	targetBinary := filepath.Join(tmpDir, "agentkit")
	if err := os.WriteFile(targetBinary, []byte("original-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		osName, archName := getTargetPlatform()
		assetName := fmt.Sprintf("agentkit_1.4.0_%s_%s.tar.gz", osName, archName)
		resp := githubRelease{
			TagName: "v1.4.0",
			Assets: []githubAsset{
				{Name: assetName, BrowserDownloadURL: "http://example.com/" + assetName},
				{Name: "checksums.txt", BrowserDownloadURL: "http://example.com/checksums.txt"},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	cleanup := SetGitHubLatestReleaseURLForTesting(server.URL)
	defer cleanup()

	infoCheck, err := ExecuteSelfUpdate(UpdateOptions{
		CheckOnly:      true,
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     server.Client(),
	})
	if err != nil || !infoCheck.UpdateAvailable || infoCheck.Updated {
		t.Fatalf("CheckOnly unexpected result: info=%+v err=%v", infoCheck, err)
	}

	infoDry, err := ExecuteSelfUpdate(UpdateOptions{
		DryRun:         true,
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     server.Client(),
	})
	if err != nil || !infoDry.UpdateAvailable || !infoDry.DryRun || infoDry.Updated {
		t.Fatalf("DryRun unexpected result: info=%+v err=%v", infoDry, err)
	}

	data, _ := os.ReadFile(targetBinary)
	if string(data) != "original-binary" {
		t.Errorf("target binary modified during check/dry-run")
	}
}

func TestExecuteSelfUpdate_NoUpdateNoForce(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(githubRelease{TagName: "v1.3.0"})
	}))
	defer server.Close()

	cleanup := SetGitHubLatestReleaseURLForTesting(server.URL)
	defer cleanup()

	info, err := ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     filepath.Join(t.TempDir(), "agentkit"),
		HTTPClient:     server.Client(),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.UpdateAvailable || info.Updated {
		t.Errorf("expected no update, got %+v", info)
	}
}

func TestExecuteSelfUpdate_SuccessfulTarGzAndForce(t *testing.T) {
	resetPlatform := SetTargetPlatformForTesting("linux", "amd64")
	defer resetPlatform()

	tmpDir := t.TempDir()
	targetBinary := filepath.Join(tmpDir, "agentkit")
	if err := os.WriteFile(targetBinary, []byte("old-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	newContent := []byte("#!/bin/sh\necho 'agentkit v1.4.0'\n")
	archiveBytes, err := createTestTarGzArchive("agentkit", newContent)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archiveBytes)
	assetName := "agentkit_1.4.0_linux_amd64.tar.gz"
	checksumsContent := fmt.Sprintf("%x  %s\n", sum, assetName)

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.4.0",
				Assets: []githubAsset{
					{Name: assetName, BrowserDownloadURL: server.URL + "/download/" + assetName},
					{Name: "checksums.txt", BrowserDownloadURL: server.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write(archiveBytes)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(checksumsContent))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cleanup := SetGitHubLatestReleaseURLForTesting(server.URL + "/releases/latest")
	defer cleanup()

	info, err := ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     server.Client(),
	})
	if err != nil {
		t.Fatalf("ExecuteSelfUpdate failed: %v", err)
	}
	if !info.UpdateAvailable || !info.Updated {
		t.Errorf("expected UpdateAvailable and Updated true, got %+v", info)
	}

	got, _ := os.ReadFile(targetBinary)
	if string(got) != string(newContent) {
		t.Errorf("expected %q, got %q", string(newContent), string(got))
	}
	fi, err := os.Stat(targetBinary)
	if err != nil || fi.Mode().Perm() != 0755 {
		t.Errorf("expected 0755 permissions, got %v (err=%v)", fi.Mode().Perm(), err)
	}

	// Force reinstall when already at 1.4.0
	forcedInfo, err := ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.4.0",
		Force:          true,
		TargetPath:     targetBinary,
		HTTPClient:     server.Client(),
	})
	if err != nil || !forcedInfo.Updated || forcedInfo.UpdateAvailable {
		t.Errorf("unexpected forced reinstall result: info=%+v err=%v", forcedInfo, err)
	}
}

func TestExecuteSelfUpdate_SuccessfulZip(t *testing.T) {
	resetPlatform := SetTargetPlatformForTesting("windows", "amd64")
	defer resetPlatform()

	tmpDir := t.TempDir()
	targetBinary := filepath.Join(tmpDir, "agentkit.exe")
	if err := os.WriteFile(targetBinary, []byte("old-exe"), 0755); err != nil {
		t.Fatal(err)
	}

	newContent := []byte("MZ-agentkit-windows")
	archiveBytes, err := createTestZipArchive("agentkit.exe", newContent)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archiveBytes)
	assetName := "agentkit_1.4.0_windows_amd64.zip"
	checksumsContent := fmt.Sprintf("%x  %s\n", sum, assetName)

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.4.0",
				Assets: []githubAsset{
					{Name: assetName, BrowserDownloadURL: server.URL + "/download/" + assetName},
					{Name: "checksums.txt", BrowserDownloadURL: server.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write(archiveBytes)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(checksumsContent))
		}
	}))
	defer server.Close()

	cleanup := SetGitHubLatestReleaseURLForTesting(server.URL + "/releases/latest")
	defer cleanup()

	info, err := ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     server.Client(),
	})
	if err != nil || !info.Updated {
		t.Fatalf("zip ExecuteSelfUpdate failed: info=%+v err=%v", info, err)
	}
	got, _ := os.ReadFile(targetBinary)
	if string(got) != string(newContent) {
		t.Errorf("expected %q, got %q", string(newContent), string(got))
	}
}

func TestExecuteSelfUpdate_GuardedSecurityFailures(t *testing.T) {
	resetPlatform := SetTargetPlatformForTesting("linux", "amd64")
	defer resetPlatform()

	tmpDir := t.TempDir()
	targetBinary := filepath.Join(tmpDir, "agentkit")
	origContent := []byte("original-unmodified")
	if err := os.WriteFile(targetBinary, origContent, 0755); err != nil {
		t.Fatal(err)
	}

	archiveBytes, err := createTestTarGzArchive("agentkit", []byte("tampered"))
	if err != nil {
		t.Fatal(err)
	}
	assetName := "agentkit_1.4.0_linux_amd64.tar.gz"
	badChecksums := fmt.Sprintf("%s  %s\n", strings.Repeat("0", 64), assetName)

	// 1. Checksum mismatch
	var sMismatch *httptest.Server
	sMismatch = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.4.0",
				Assets: []githubAsset{
					{Name: assetName, BrowserDownloadURL: sMismatch.URL + "/download/" + assetName},
					{Name: "checksums.txt", BrowserDownloadURL: sMismatch.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write(archiveBytes)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(badChecksums))
		}
	}))
	c1 := SetGitHubLatestReleaseURLForTesting(sMismatch.URL + "/releases/latest")
	_, err = ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     sMismatch.Client(),
	})
	c1()
	sMismatch.Close()
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("expected checksum mismatch error, got %v", err)
	}
	if data, _ := os.ReadFile(targetBinary); string(data) != string(origContent) {
		t.Errorf("target binary altered on checksum mismatch")
	}

	// 2. Missing checksums.txt in release assets
	sNoChecksums := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(githubRelease{
			TagName: "v1.4.0",
			Assets:  []githubAsset{{Name: assetName, BrowserDownloadURL: "http://example.com/" + assetName}},
		})
	}))
	c2 := SetGitHubLatestReleaseURLForTesting(sNoChecksums.URL)
	_, err = ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     sNoChecksums.Client(),
	})
	c2()
	sNoChecksums.Close()
	if err == nil || !strings.Contains(err.Error(), "checksums.txt") {
		t.Errorf("expected missing checksums.txt error, got %v", err)
	}

	// 3. Missing platform asset in release
	sNoAsset := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(githubRelease{
			TagName: "v1.4.0",
			Assets:  []githubAsset{{Name: "checksums.txt", BrowserDownloadURL: "http://example.com/checksums.txt"}},
		})
	}))
	c3 := SetGitHubLatestReleaseURLForTesting(sNoAsset.URL)
	_, err = ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     sNoAsset.Client(),
	})
	c3()
	sNoAsset.Close()
	if err == nil || !strings.Contains(err.Error(), "download URL not found") {
		t.Errorf("expected missing asset error, got %v", err)
	}

	// 4. Corrupted tar.gz archive even with matching checksum
	corruptBytes := []byte("not-a-gzip-archive")
	corruptSum := sha256.Sum256(corruptBytes)
	var sCorrupt *httptest.Server
	sCorrupt = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.4.0",
				Assets: []githubAsset{
					{Name: assetName, BrowserDownloadURL: sCorrupt.URL + "/download/" + assetName},
					{Name: "checksums.txt", BrowserDownloadURL: sCorrupt.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write(corruptBytes)
		case "/download/checksums.txt":
			_, _ = fmt.Fprintf(w, "%x  %s\n", corruptSum, assetName)
		}
	}))
	c4 := SetGitHubLatestReleaseURLForTesting(sCorrupt.URL + "/releases/latest")
	_, err = ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     sCorrupt.Client(),
	})
	c4()
	sCorrupt.Close()
	if err == nil {
		t.Errorf("expected error for corrupted archive")
	}
	if data, _ := os.ReadFile(targetBinary); string(data) != string(origContent) {
		t.Errorf("target binary altered on corrupted archive")
	}
}

func TestParseChecksumAndExtractEdgeCases(t *testing.T) {
	validHash := strings.Repeat("a", 64)
	content := fmt.Sprintf("# header\n\n%s  *agentkit_1.0.0_linux_amd64.tar.gz\n", validHash)
	got, err := parseChecksum(content, "agentkit_1.0.0_linux_amd64.tar.gz")
	if err != nil || got != validHash {
		t.Errorf("parseChecksum = (%q, %v), want (%q, nil)", got, err, validHash)
	}

	if _, err := parseChecksum("short  agentkit.tar.gz\n", "agentkit.tar.gz"); err == nil {
		t.Errorf("expected error for invalid sha256 length")
	}
	if _, err := parseChecksum(content, "missing.tar.gz"); err == nil {
		t.Errorf("expected error for missing asset in checksums")
	}

	if err := extractBinary("foo.rar", "foo.rar", "agentkit", filepath.Join(t.TempDir(), "out")); err == nil {
		t.Errorf("expected error for unsupported archive format")
	}

	// Tar.gz missing target binary
	tarBytes, _ := createTestTarGzArchive("other-bin", []byte("hi"))
	tarPath := filepath.Join(t.TempDir(), "bad.tar.gz")
	_ = os.WriteFile(tarPath, tarBytes, 0644)
	if err := extractBinaryFromTarGz(tarPath, "agentkit", filepath.Join(t.TempDir(), "out")); err == nil {
		t.Errorf("expected error when binary missing in tar.gz")
	}

	// Zip missing target binary
	zipBytes, _ := createTestZipArchive("other-bin.exe", []byte("hi"))
	zipPath := filepath.Join(t.TempDir(), "bad.zip")
	_ = os.WriteFile(zipPath, zipBytes, 0644)
	if err := extractBinaryFromZip(zipPath, "agentkit.exe", filepath.Join(t.TempDir(), "out")); err == nil {
		t.Errorf("expected error when binary missing in zip")
	}

	// replaceExecutable non-existent source
	if err := replaceExecutable(filepath.Join(t.TempDir(), "nope"), filepath.Join(t.TempDir(), "dest")); err == nil {
		t.Errorf("expected error for non-existent extracted binary")
	}

	// copyFileAndChmod success & failure
	srcFile := filepath.Join(t.TempDir(), "src")
	dstFile := filepath.Join(t.TempDir(), "dst")
	_ = os.WriteFile(srcFile, []byte("bin"), 0644)
	if err := copyFileAndChmod(srcFile, dstFile, 0755); err != nil {
		t.Errorf("copyFileAndChmod unexpected error: %v", err)
	}
	if err := copyFileAndChmod(filepath.Join(t.TempDir(), "missing"), dstFile, 0755); err == nil {
		t.Errorf("expected error for missing src in copyFileAndChmod")
	}
}

func TestExecuteSelfUpdate_DownloadFailuresAndExecPath(t *testing.T) {
	resetPlatform := SetTargetPlatformForTesting("linux", "amd64")
	defer resetPlatform()

	assetName := "agentkit_1.4.0_linux_amd64.tar.gz"
	tmpDir := t.TempDir()
	targetBinary := filepath.Join(tmpDir, "agentkit")
	_ = os.WriteFile(targetBinary, []byte("orig"), 0755)

	// 1. Checksums download returns HTTP 500
	var sCheck500 *httptest.Server
	sCheck500 = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.4.0",
				Assets: []githubAsset{
					{Name: assetName, BrowserDownloadURL: sCheck500.URL + "/asset"},
					{Name: "checksums.txt", BrowserDownloadURL: sCheck500.URL + "/checksums"},
				},
			})
		case "/checksums":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	c1 := SetGitHubLatestReleaseURLForTesting(sCheck500.URL + "/releases/latest")
	_, err := ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     sCheck500.Client(),
	})
	c1()
	sCheck500.Close()
	if err == nil || !strings.Contains(err.Error(), "download checksums") {
		t.Errorf("expected download checksums error, got %v", err)
	}

	// 2. Asset download returns HTTP 500
	validSum := strings.Repeat("b", 64)
	var sAsset500 *httptest.Server
	sAsset500 = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.4.0",
				Assets: []githubAsset{
					{Name: assetName, BrowserDownloadURL: sAsset500.URL + "/asset"},
					{Name: "checksums.txt", BrowserDownloadURL: sAsset500.URL + "/checksums"},
				},
			})
		case "/checksums":
			_, _ = fmt.Fprintf(w, "%s  %s\n", validSum, assetName)
		case "/asset":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	c2 := SetGitHubLatestReleaseURLForTesting(sAsset500.URL + "/releases/latest")
	_, err = ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		TargetPath:     targetBinary,
		HTTPClient:     sAsset500.Client(),
	})
	c2()
	sAsset500.Close()
	if err == nil || !strings.Contains(err.Error(), "download asset") {
		t.Errorf("expected download asset error, got %v", err)
	}

	// 3. Default TargetPath resolved via executablePathFunc
	origExec := executablePathFunc
	executablePathFunc = func() (string, error) { return targetBinary, nil }
	defer func() { executablePathFunc = origExec }()

	archiveBytes, _ := createTestTarGzArchive("agentkit", []byte("via-exec-func"))
	sum := sha256.Sum256(archiveBytes)
	var sOK *httptest.Server
	sOK = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.4.0",
				Assets: []githubAsset{
					{Name: assetName, BrowserDownloadURL: sOK.URL + "/asset"},
					{Name: "checksums.txt", BrowserDownloadURL: sOK.URL + "/checksums"},
				},
			})
		case "/checksums":
			_, _ = fmt.Fprintf(w, "%x  %s\n", sum, assetName)
		case "/asset":
			_, _ = w.Write(archiveBytes)
		}
	}))
	defer sOK.Close()
	c3 := SetGitHubLatestReleaseURLForTesting(sOK.URL + "/releases/latest")
	defer c3()

	info, err := ExecuteSelfUpdate(UpdateOptions{
		CurrentVersion: "1.3.0",
		HTTPClient:     sOK.Client(),
	})
	if err != nil || !info.Updated || info.TargetPath != targetBinary {
		t.Errorf("expected update via executablePathFunc, got info=%+v err=%v", info, err)
	}
}
