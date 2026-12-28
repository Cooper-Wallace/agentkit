#!/usr/bin/env bash
# install.sh: Install agentkit into ~/.local/bin (GitHub Release by default, or --from-source).
set -euo pipefail

REPO="Cooper-Wallace/agentkit"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET_DIR="${HOME}/.local/bin"
TARGET_BIN="${TARGET_DIR}/agentkit"

FROM_SOURCE=false
DRY_RUN=false
VERSION=""
TMP_DIR=""

cleanup() {
    if [[ -n "${TMP_DIR:-}" && -d "${TMP_DIR}" ]]; then
        rm -rf "${TMP_DIR}"
    fi
}
trap cleanup EXIT

print_usage() {
    cat <<'EOF'
Usage: install.sh [options]

Install the self-contained agentkit binary into ~/.local/bin/agentkit.
By default, downloads the latest official GitHub Release and verifies its SHA-256 checksum.

Options:
  --version <vX.Y.Z>   Install a specific GitHub Release tag (e.g. v1.2.3).
  --from-source        Compile from local repository source instead of downloading a release.
  --local              Alias for --from-source.
  --dry-run            Print planned actions without network requests or file modifications.
  -h, --help           Show this help message.
EOF
}

log_info() {
    echo -e "\033[1;34m[INFO]\033[0m $*"
}

log_success() {
    echo -e "\033[1;32m[SUCCESS]\033[0m $*"
}

log_warn() {
    echo -e "\033[1;33m[NOTE]\033[0m $*"
}

log_error() {
    echo -e "\033[1;31m[ERROR]\033[0m $*" >&2
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --from-source|--local)
            FROM_SOURCE=true
            shift
            ;;
        --dry-run)
            DRY_RUN=true
            shift
            ;;
        --version)
            if [[ $# -lt 2 || -z "${2:-}" ]]; then
                log_error "Missing value for --version"
                exit 1
            fi
            VERSION="$2"
            shift 2
            ;;
        --version=*)
            VERSION="${1#--version=}"
            if [[ -z "$VERSION" ]]; then
                log_error "Missing value for --version"
                exit 1
            fi
            shift
            ;;
        -h|--help)
            print_usage
            exit 0
            ;;
        *)
            log_error "Unknown option: $1"
            print_usage >&2
            exit 1
            ;;
    esac
done

detect_platform() {
    local raw_os raw_arch
    raw_os="$(uname -s)"
    raw_arch="$(uname -m)"

    case "$raw_os" in
        Linux)  OS="linux" ;;
        Darwin) OS="darwin" ;;
        *)
            log_error "Unsupported OS: ${raw_os} (supported: Linux, Darwin)"
            exit 1
            ;;
    esac

    case "$raw_arch" in
        x86_64|amd64)  ARCH="amd64" ;;
        aarch64|arm64) ARCH="arm64" ;;
        *)
            log_error "Unsupported architecture: ${raw_arch} (supported: amd64, arm64)"
            exit 1
            ;;
    esac
}

remove_legacy_symlinks() {
    for legacy in "${TARGET_DIR}/ak" "${TARGET_DIR}/agy-standardise" "${TARGET_DIR}/antigravity-standardise"; do
        if [[ -L "$legacy" || -f "$legacy" ]]; then
            if [[ "$DRY_RUN" == true ]]; then
                echo "[DRY-RUN] Would remove legacy symlink: ${legacy}"
            else
                rm -f "$legacy"
                log_info "Removed legacy symlink: ${legacy}"
            fi
        fi
    done
}

resolve_latest_tag() {
    local api_json tag effective_url
    tag=""
    if api_json="$(curl -fsSL -H "Accept: application/vnd.github.v3+json" -H "User-Agent: agentkit-installer" "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null)"; then
        tag="$(printf '%s\n' "$api_json" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
    fi
    if [[ -z "$tag" ]]; then
        if effective_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest" 2>/dev/null)"; then
            case "$effective_url" in
                */releases/tag/*)
                    tag="${effective_url##*/releases/tag/}"
                    tag="${tag%%[?#]*}"
                    ;;
            esac
        fi
    fi
    printf '%s' "$tag"
}

compute_sha256() {
    local file="$1"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$file" | awk '{print tolower($1)}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$file" | awk '{print tolower($1)}'
    else
        log_error "SHA-256 tool not found (require sha256sum or shasum)."
        exit 1
    fi
}

install_from_source() {
    if [[ "$DRY_RUN" == true ]]; then
        echo "[DRY-RUN] Would ensure target directory: ${TARGET_DIR}"
        echo "[DRY-RUN] Would build from source: cd \"${SCRIPT_DIR}\" && go build -ldflags=\"-s -w\" -o \"${TARGET_BIN}\" ./cli/cmd/agentkit"
        echo "[DRY-RUN] Would chmod +x \"${TARGET_BIN}\""
        remove_legacy_symlinks
        return 0
    fi

    if ! command -v go >/dev/null 2>&1; then
        if [[ -x "/tmp/go/bin/go" ]]; then
            export PATH="/tmp/go/bin:${PATH}"
        else
            log_error "Go 1.23+ is required to compile agentkit from source."
            exit 1
        fi
    fi

    mkdir -p "$TARGET_DIR"
    log_info "Compiling agentkit from source..."
    cd "$SCRIPT_DIR"
    go build -ldflags="-s -w" -o "${TARGET_BIN}" ./cli/cmd/agentkit
    chmod +x "${TARGET_BIN}"
    remove_legacy_symlinks
    log_success "Installed agentkit -> ${TARGET_BIN}"
}

install_from_release() {
    detect_platform

    local tag clean_ver asset_name base_url
    if [[ -n "$VERSION" ]]; then
        if [[ "$VERSION" == */* || "$VERSION" == *..* ]]; then
            log_error "Invalid version tag: ${VERSION}"
            exit 1
        fi
        if [[ "$VERSION" == v* ]]; then
            tag="$VERSION"
        else
            tag="v${VERSION}"
        fi
        clean_ver="${tag#v}"
        asset_name="agentkit_${clean_ver}_${OS}_${ARCH}.tar.gz"
        base_url="https://github.com/${REPO}/releases/download/${tag}"
    else
        tag="<latest>"
        clean_ver="<version>"
        asset_name="agentkit_<version>_${OS}_${ARCH}.tar.gz"
        base_url="https://github.com/${REPO}/releases/download/<latest>"
    fi

    if [[ "$DRY_RUN" == true ]]; then
        echo "[DRY-RUN] Target platform: ${OS}/${ARCH}"
        echo "[DRY-RUN] Would resolve release tag (${tag}) from https://github.com/${REPO}/releases"
        echo "[DRY-RUN] Would download ${base_url}/checksums.txt and ${base_url}/${asset_name}"
        echo "[DRY-RUN] Would verify SHA-256 checksum against checksums.txt"
        echo "[DRY-RUN] Would extract agentkit and install to ${TARGET_BIN} (mode 0755)"
        remove_legacy_symlinks
        return 0
    fi

    for req_cmd in curl tar; do
        if ! command -v "$req_cmd" >/dev/null 2>&1; then
            log_error "Required tool '${req_cmd}' not found in PATH."
            exit 1
        fi
    done
    if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
        log_error "SHA-256 tool not found (require sha256sum or shasum)."
        exit 1
    fi

    if [[ -z "$VERSION" ]]; then
        log_info "Resolving latest official release for ${REPO}..."
        tag="$(resolve_latest_tag)"
        if [[ -z "$tag" || "$tag" == */* ]]; then
            log_error "Failed to resolve latest release tag from GitHub."
            exit 1
        fi
        clean_ver="${tag#v}"
        asset_name="agentkit_${clean_ver}_${OS}_${ARCH}.tar.gz"
        base_url="https://github.com/${REPO}/releases/download/${tag}"
    fi

    TMP_DIR="$(mktemp -d)"
    local checksums_file archive_file expected_hash actual_hash extracted_bin
    checksums_file="${TMP_DIR}/checksums.txt"
    archive_file="${TMP_DIR}/${asset_name}"

    log_info "Downloading ${asset_name} (${tag})..."
    if ! curl -fsSL "${base_url}/checksums.txt" -o "$checksums_file"; then
        log_error "Failed to download checksums.txt from ${base_url}/checksums.txt"
        exit 1
    fi
    if ! curl -fsSL "${base_url}/${asset_name}" -o "$archive_file"; then
        log_error "Failed to download release archive from ${base_url}/${asset_name}"
        exit 1
    fi

    expected_hash="$(awk -v target="$asset_name" '{
        name = $2
        sub(/^\*/, "", name)
        n = split(name, parts, "/")
        if (parts[n] == target) { print tolower($1); exit }
    }' "$checksums_file")"

    if [[ ! "$expected_hash" =~ ^[0-9a-f]{64}$ ]]; then
        log_error "Checksum entry for ${asset_name} missing or invalid in checksums.txt"
        exit 1
    fi

    actual_hash="$(compute_sha256 "$archive_file")"
    if [[ "$actual_hash" != "$expected_hash" ]]; then
        log_error "SHA-256 checksum mismatch for ${asset_name}: expected ${expected_hash}, got ${actual_hash}"
        exit 1
    fi
    log_info "Verified SHA-256 checksum for ${asset_name}."

    tar -xzf "$archive_file" -C "$TMP_DIR"
    extracted_bin=""
    if [[ -f "${TMP_DIR}/agentkit" ]]; then
        extracted_bin="${TMP_DIR}/agentkit"
    else
        extracted_bin="$(find "$TMP_DIR" -maxdepth 2 -type f -name "agentkit" | head -n 1 || true)"
    fi

    if [[ -z "$extracted_bin" || ! -f "$extracted_bin" ]]; then
        log_error "Binary 'agentkit' not found inside ${asset_name}"
        exit 1
    fi

    mkdir -p "$TARGET_DIR"
    cp "$extracted_bin" "${TARGET_BIN}.tmp.$$"
    chmod +x "${TARGET_BIN}.tmp.$$"
    mv -f "${TARGET_BIN}.tmp.$$" "$TARGET_BIN"
    remove_legacy_symlinks
    log_success "Installed agentkit ${tag} -> ${TARGET_BIN}"
}

if [[ "$FROM_SOURCE" == true ]]; then
    install_from_source
else
    install_from_release
fi

if [[ "$DRY_RUN" == false ]]; then
    if [[ ":$PATH:" != *":${TARGET_DIR}:"* ]]; then
        log_warn "${TARGET_DIR} is not currently in your PATH."
        echo "Add the following line to your ~/.bashrc or ~/.zshrc:"
        # shellcheck disable=SC2016
        echo '  export PATH="$HOME/.local/bin:$PATH"'
    else
        echo "agentkit is ready to use! Try running: agentkit --help"
    fi
    echo "To configure plugins and autostart wake-lock, run: agentkit apply"
fi
