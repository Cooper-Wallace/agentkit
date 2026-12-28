package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultVersion is the fallback version used when CurrentVersion is not supplied.
const DefaultVersion = "1.0.0"

var (
	updateMu                sync.RWMutex
	githubLatestReleaseURL  = "https://api.github.com/repos/Cooper-Wallace/agentkit/releases/latest"
	githubTagReleaseBaseURL = "https://api.github.com/repos/Cooper-Wallace/agentkit/releases/tags"
	targetOS                = runtime.GOOS
	targetArch              = runtime.GOARCH
	executablePathFunc      = os.Executable
	semverRe                = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)$`)
)

// ParseSemVer parses a semver tag (e.g. "v1.2.3" or "1.2.3") into major, minor, patch integers.
func ParseSemVer(tag string) (major, minor, patch int, ok bool) {
	tag = strings.TrimSpace(tag)
	m := semverRe.FindStringSubmatch(tag)
	if len(m) != 4 {
		return 0, 0, 0, false
	}
	var err error
	major, err = strconv.Atoi(m[1])
	if err != nil {
		return 0, 0, 0, false
	}
	minor, err = strconv.Atoi(m[2])
	if err != nil {
		return 0, 0, 0, false
	}
	patch, err = strconv.Atoi(m[3])
	if err != nil {
		return 0, 0, 0, false
	}
	return major, minor, patch, true
}

func getGitHubLatestReleaseURL() string {
	updateMu.RLock()
	defer updateMu.RUnlock()
	return githubLatestReleaseURL
}

func getGitHubTagReleaseBaseURL() string {
	updateMu.RLock()
	defer updateMu.RUnlock()
	return githubTagReleaseBaseURL
}

// SetGitHubLatestReleaseURLForTesting overrides the latest release endpoint for tests.
func SetGitHubLatestReleaseURLForTesting(u string) func() {
	updateMu.Lock()
	old := githubLatestReleaseURL
	githubLatestReleaseURL = u
	updateMu.Unlock()
	return func() {
		updateMu.Lock()
		githubLatestReleaseURL = old
		updateMu.Unlock()
	}
}

// SetGitHubTagReleaseBaseURLForTesting overrides the tag release base URL for tests.
func SetGitHubTagReleaseBaseURLForTesting(u string) func() {
	updateMu.Lock()
	old := githubTagReleaseBaseURL
	githubTagReleaseBaseURL = u
	updateMu.Unlock()
	return func() {
		updateMu.Lock()
		githubTagReleaseBaseURL = old
		updateMu.Unlock()
	}
}

func getTargetPlatform() (string, string) {
	updateMu.RLock()
	defer updateMu.RUnlock()
	return targetOS, targetArch
}

// SetTargetPlatformForTesting overrides target OS and architecture for testing.
func SetTargetPlatformForTesting(osName, archName string) func() {
	updateMu.Lock()
	oldOS := targetOS
	oldArch := targetArch
	targetOS = osName
	targetArch = archName
	updateMu.Unlock()
	return func() {
		updateMu.Lock()
		targetOS = oldOS
		targetArch = oldArch
		updateMu.Unlock()
	}
}

// UpdateOptions specifies parameters for checking and applying self-updates.
type UpdateOptions struct {
	CurrentVersion string
	TargetVersion  string
	CheckOnly      bool
	Force          bool
	DryRun         bool
	HTTPClient     *http.Client
	TargetPath     string
}

// UpdateInfo holds details about current/latest release versions and download targets.
type UpdateInfo struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	Updated         bool   `json:"updated"`
	DryRun          bool   `json:"dry_run,omitempty"`
	DownloadURL     string `json:"download_url,omitempty"`
	ChecksumURL     string `json:"checksum_url,omitempty"`
	AssetName       string `json:"asset_name,omitempty"`
	TargetPath      string `json:"target_path,omitempty"`
}

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// CheckForUpdate queries GitHub Releases for the latest agentkit release and compares
// it against currentVersion.
func CheckForUpdate(currentVersion string, client *http.Client) (*UpdateInfo, error) {
	return CheckForVersion(currentVersion, "", client)
}

// CheckForVersion queries GitHub Releases for either the latest release (when targetVersion
// is empty) or a specific release tag and compares it against currentVersion.
func CheckForVersion(currentVersion, targetVersion string, client *http.Client) (*UpdateInfo, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	releaseURL := getGitHubLatestReleaseURL()
	trimmedTarget := strings.TrimSpace(targetVersion)
	if trimmedTarget != "" {
		if strings.ContainsAny(trimmedTarget, "/\\") || strings.Contains(trimmedTarget, "..") {
			return nil, fmt.Errorf("invalid target version %q", targetVersion)
		}
		tag := trimmedTarget
		if !strings.HasPrefix(tag, "v") {
			if _, _, _, ok := ParseSemVer(tag); ok {
				tag = "v" + tag
			}
		}
		releaseURL = strings.TrimRight(getGitHubTagReleaseBaseURL(), "/") + "/" + tag
	}

	req, err := http.NewRequest(http.MethodGet, releaseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create update request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	req.Header.Set("User-Agent", "agentkit-self-update")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("query release %s: %w", releaseURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("query release %s: HTTP %d", releaseURL, resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode release response: %w", err)
	}

	rawLatest := strings.TrimSpace(rel.TagName)
	if rawLatest == "" {
		return nil, fmt.Errorf("release metadata missing tag_name")
	}
	cleanLatest := strings.TrimPrefix(rawLatest, "v")
	cleanCurrent := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")

	updateAvailable := false
	if trimmedTarget != "" {
		if cleanLatest != "" && cleanCurrent != cleanLatest {
			updateAvailable = true
		}
	} else {
		curMaj, curMin, curPatch, curOk := ParseSemVer(cleanCurrent)
		latMaj, latMin, latPatch, latOk := ParseSemVer(cleanLatest)
		if curOk && latOk {
			if latMaj > curMaj || (latMaj == curMaj && latMin > curMin) || (latMaj == curMaj && latMin == curMin && latPatch > curPatch) {
				updateAvailable = true
			}
		} else if cleanLatest != "" && cleanCurrent != cleanLatest {
			updateAvailable = true
		}
	}

	osName, archName := getTargetPlatform()
	ext := ".tar.gz"
	if osName == "windows" {
		ext = ".zip"
	}
	expectedAssetName := fmt.Sprintf("agentkit_%s_%s_%s%s", cleanLatest, osName, archName, ext)

	info := &UpdateInfo{
		CurrentVersion:  cleanCurrent,
		LatestVersion:   cleanLatest,
		UpdateAvailable: updateAvailable,
		AssetName:       expectedAssetName,
	}

	for _, a := range rel.Assets {
		if a.Name == expectedAssetName {
			info.DownloadURL = a.BrowserDownloadURL
		}
		if a.Name == "checksums.txt" {
			info.ChecksumURL = a.BrowserDownloadURL
		}
	}

	return info, nil
}

// ExecuteSelfUpdate performs an atomic, SHA-256 verified self-update of the agentkit binary.
func ExecuteSelfUpdate(opts UpdateOptions) (*UpdateInfo, error) {
	currentVersion := strings.TrimSpace(opts.CurrentVersion)
	if currentVersion == "" {
		currentVersion = DefaultVersion
	}

	info, err := CheckForVersion(currentVersion, opts.TargetVersion, opts.HTTPClient)
	if err != nil {
		return nil, err
	}

	execPath := opts.TargetPath
	if execPath == "" {
		if resolvedExec, execErr := executablePathFunc(); execErr == nil {
			if sym, symErr := filepath.EvalSymlinks(resolvedExec); symErr == nil {
				execPath = sym
			} else {
				execPath = resolvedExec
			}
		}
	}
	info.TargetPath = execPath

	if opts.CheckOnly {
		return info, nil
	}

	if !info.UpdateAvailable && !opts.Force {
		return info, nil
	}

	if opts.DryRun {
		info.DryRun = true
		return info, nil
	}

	if info.DownloadURL == "" {
		return nil, fmt.Errorf("release asset %s download URL not found", info.AssetName)
	}
	if info.ChecksumURL == "" {
		return nil, fmt.Errorf("checksums.txt download URL not found")
	}

	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}

	// 1. Download checksums.txt
	reqCheck, err := http.NewRequest(http.MethodGet, info.ChecksumURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create checksum request: %w", err)
	}
	reqCheck.Header.Set("User-Agent", "agentkit-self-update")
	respCheck, err := client.Do(reqCheck)
	if err != nil {
		return nil, fmt.Errorf("download checksums: %w", err)
	}
	defer respCheck.Body.Close()
	if respCheck.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download checksums: HTTP %d", respCheck.StatusCode)
	}
	checksumBytes, err := io.ReadAll(respCheck.Body)
	if err != nil {
		return nil, fmt.Errorf("read checksums: %w", err)
	}

	expectedHash, err := parseChecksum(string(checksumBytes), info.AssetName)
	if err != nil {
		return nil, fmt.Errorf("parse checksum: %w", err)
	}

	// 2. Download release asset while streaming SHA-256
	reqAsset, err := http.NewRequest(http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create asset request: %w", err)
	}
	reqAsset.Header.Set("User-Agent", "agentkit-self-update")
	respAsset, err := client.Do(reqAsset)
	if err != nil {
		return nil, fmt.Errorf("download asset: %w", err)
	}
	defer respAsset.Body.Close()
	if respAsset.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download asset: HTTP %d", respAsset.StatusCode)
	}

	tmpDir, err := os.MkdirTemp("", "agentkit-self-update-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, info.AssetName)
	archiveFile, err := os.Create(archivePath)
	if err != nil {
		return nil, fmt.Errorf("create temp archive file: %w", err)
	}

	hasher := sha256.New()
	multiWriter := io.MultiWriter(archiveFile, hasher)
	if _, err := io.Copy(multiWriter, respAsset.Body); err != nil {
		_ = archiveFile.Close()
		return nil, fmt.Errorf("save asset: %w", err)
	}
	if err := archiveFile.Close(); err != nil {
		return nil, fmt.Errorf("close archive file: %w", err)
	}

	// 3. Verify SHA-256 (fail closed)
	computedHash := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(computedHash, expectedHash) {
		return nil, fmt.Errorf("checksum mismatch for %s: expected %s, got %s", info.AssetName, expectedHash, computedHash)
	}

	// 4. Extract binary
	osName, _ := getTargetPlatform()
	targetBinaryName := "agentkit"
	if osName == "windows" {
		targetBinaryName = "agentkit.exe"
	}
	extractedBinaryPath := filepath.Join(tmpDir, targetBinaryName)
	if err := extractBinary(archivePath, info.AssetName, targetBinaryName, extractedBinaryPath); err != nil {
		return nil, fmt.Errorf("extract binary: %w", err)
	}

	// 5. Replace target executable atomically
	if execPath == "" {
		return nil, fmt.Errorf("failed to determine target executable path")
	}
	if err := replaceExecutable(extractedBinaryPath, execPath); err != nil {
		return nil, fmt.Errorf("replace executable: %w", err)
	}

	info.Updated = true
	return info, nil
}

func parseChecksum(checksumsContent, assetName string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(checksumsContent))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			hash := strings.ToLower(strings.TrimSpace(fields[0]))
			name := strings.TrimPrefix(fields[1], "*")
			if filepath.Base(name) == assetName {
				decoded, err := hex.DecodeString(hash)
				if err != nil || len(decoded) != sha256.Size {
					return "", fmt.Errorf("invalid sha256 checksum format for %s", assetName)
				}
				return hash, nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("reading checksums failed: %w", err)
	}
	return "", fmt.Errorf("checksum for %s not found in checksums.txt", assetName)
}

func extractBinary(archivePath, assetName, targetBinaryName, destPath string) error {
	if strings.HasSuffix(assetName, ".zip") {
		return extractBinaryFromZip(archivePath, targetBinaryName, destPath)
	}
	if strings.HasSuffix(assetName, ".tar.gz") || strings.HasSuffix(assetName, ".tgz") {
		return extractBinaryFromTarGz(archivePath, targetBinaryName, destPath)
	}
	return fmt.Errorf("unsupported archive format for asset %s", assetName)
}

func extractBinaryFromTarGz(archivePath, targetBinaryName, destPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive failed: %w", err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("gzip reader failed: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("reading tar header failed: %w", err)
		}
		if header.Typeflag == tar.TypeReg || header.Typeflag == tar.TypeRegA || header.Typeflag == 0 {
			base := filepath.Base(header.Name)
			if base == targetBinaryName {
				out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
				if err != nil {
					return fmt.Errorf("create dest file failed: %w", err)
				}
				if _, err := io.Copy(out, tr); err != nil {
					_ = out.Close()
					return fmt.Errorf("extracting binary data failed: %w", err)
				}
				if err := out.Close(); err != nil {
					return fmt.Errorf("closing dest file failed: %w", err)
				}
				return nil
			}
		}
	}
	return fmt.Errorf("binary %s not found in tar.gz archive", targetBinaryName)
}

func extractBinaryFromZip(archivePath, targetBinaryName, destPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip failed: %w", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		if base == targetBinaryName {
			rc, err := f.Open()
			if err != nil {
				return fmt.Errorf("open file in zip failed: %w", err)
			}

			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
			if err != nil {
				_ = rc.Close()
				return fmt.Errorf("create dest file failed: %w", err)
			}
			_, copyErr := io.Copy(out, rc)
			closeRcErr := rc.Close()
			closeOutErr := out.Close()
			if copyErr != nil {
				return fmt.Errorf("extracting zip entry data failed: %w", copyErr)
			}
			if closeRcErr != nil {
				return fmt.Errorf("closing zip entry failed: %w", closeRcErr)
			}
			if closeOutErr != nil {
				return fmt.Errorf("closing dest file failed: %w", closeOutErr)
			}
			return nil
		}
	}
	return fmt.Errorf("binary %s not found in zip archive", targetBinaryName)
}

func replaceExecutable(extractedBinaryPath, targetExecPath string) error {
	targetDir := filepath.Dir(targetExecPath)
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return fmt.Errorf("mkdir target dir: %w", err)
	}

	tmpTarget, err := os.CreateTemp(targetDir, ".agentkit-update-*")
	if err != nil {
		return copyFileAndChmod(extractedBinaryPath, targetExecPath, 0755)
	}
	tmpName := tmpTarget.Name()
	defer func() {
		if _, err := os.Stat(tmpName); err == nil {
			_ = os.Remove(tmpName)
		}
	}()

	src, err := os.Open(extractedBinaryPath)
	if err != nil {
		_ = tmpTarget.Close()
		return fmt.Errorf("open extracted binary failed: %w", err)
	}
	defer src.Close()

	if _, err := io.Copy(tmpTarget, src); err != nil {
		_ = tmpTarget.Close()
		return fmt.Errorf("copying extracted binary failed: %w", err)
	}

	if err := tmpTarget.Chmod(0755); err != nil {
		_ = tmpTarget.Close()
		return fmt.Errorf("chmod temp binary failed: %w", err)
	}

	if err := tmpTarget.Close(); err != nil {
		return fmt.Errorf("close temp binary failed: %w", err)
	}

	if err := os.Rename(tmpName, targetExecPath); err != nil {
		if runtime.GOOS == "windows" {
			oldPath := targetExecPath + ".old"
			_ = os.Remove(oldPath)
			if renameOldErr := os.Rename(targetExecPath, oldPath); renameOldErr == nil {
				if renameErr := os.Rename(tmpName, targetExecPath); renameErr == nil {
					_ = os.Chmod(targetExecPath, 0755)
					return nil
				}
			}
		}
		return copyFileAndChmod(extractedBinaryPath, targetExecPath, 0755)
	}

	if err := os.Chmod(targetExecPath, 0755); err != nil {
		return fmt.Errorf("chmod target executable failed: %w", err)
	}

	return nil
}

func copyFileAndChmod(srcPath, dstPath string, mode os.FileMode) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return err
	}
	return dst.Chmod(mode)
}
