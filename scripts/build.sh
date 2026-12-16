#!/usr/bin/env bash
# build.sh — Cross-platform build and package script
# build.sh — 跨平台构建打包脚本
# Usage: bash scripts/build.sh [all|windows|linux|darwin] [--skip-web]
# 用法：bash scripts/build.sh [all|windows|linux|darwin] [--skip-web]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export GOWORK=off

APP_NAME="go-port-forward"
MODULE="github.com/shibingli/go-port-forward"
VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo "dev")}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")}"
BUILD_TIME="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
OUTPUT_DIR="dist"
SKIP_WEB=0
TARGET="all"

for arg in "$@"; do
    case "$arg" in
        --skip-web) SKIP_WEB=1 ;;
        all|windows|linux|darwin) TARGET="$arg" ;;
        *) echo "unknown argument: $arg | 未知参数：$arg" >&2; exit 2 ;;
    esac
done

LDFLAGS="-s -w -X ${MODULE}/internal/version.Version=${VERSION} -X ${MODULE}/internal/version.BuildTime=${BUILD_TIME} -X ${MODULE}/internal/version.Commit=${COMMIT}"

PLATFORMS=(
    "windows/amd64"
    "windows/arm64"
    "linux/amd64"
    "linux/arm64"
    "linux/arm"
    "darwin/amd64"
    "darwin/arm64"
)

log() { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
err() { printf '\033[1;31m==>\033[0m %s\n' "$*" >&2; }
need() { command -v "$1" >/dev/null 2>&1 || { err "missing required command: $1 | 缺少必需命令：$1"; exit 1; }; }

build_web() {
    if [[ "$SKIP_WEB" -eq 1 ]]; then
        log "Skipping frontend build (--skip-web) | 跳过前端构建"
        return
    fi
    need pnpm
    log "Building frontend | 正在构建前端"
    ( cd web && pnpm install --frozen-lockfile && pnpm run build )
}

build_one() {
    local os="$1" arch="$2"
    local ext="" dirname archive
    [[ "$os" == "windows" ]] && ext=".exe"
    dirname="${APP_NAME}-${VERSION}-${os}-${arch}"
    local out_dir="${OUTPUT_DIR}/${dirname}"
    mkdir -p "$out_dir"

    log "Building ${os}/${arch} | 正在构建 ${os}/${arch}"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
        go build -trimpath -ldflags "$LDFLAGS" -o "${out_dir}/${APP_NAME}${ext}" ./cmd/go-port-forward

    [[ -d configs ]] && cp -R configs "${out_dir}/configs"
    # Keep the historical root-level config example for existing run instructions.
    # 保留根目录历史配置示例，兼容既有运行说明。
    [[ -f configs/config.example.yaml ]] && cp configs/config.example.yaml "${out_dir}/config.yaml.example"
    [[ -f LICENSE ]] && cp LICENSE "${out_dir}/LICENSE"
    [[ -f NOTICE ]] && cp NOTICE "${out_dir}/NOTICE"
    [[ -f THIRD-PARTY-NOTICES.md ]] && cp THIRD-PARTY-NOTICES.md "${out_dir}/THIRD-PARTY-NOTICES.md"
    mkdir -p "${out_dir}/licenses"
    [[ -f web/public/vendor/ironrdp/LICENSE ]] && cp web/public/vendor/ironrdp/LICENSE "${out_dir}/licenses/ironrdp-LICENSE"
    [[ -f web/public/vendor/vnc/LICENSE-MIT ]] && cp web/public/vendor/vnc/LICENSE-MIT "${out_dir}/licenses/vnc-rs-LICENSE-MIT"
    [[ -f web/public/vendor/vnc/LICENSE-APACHE ]] && cp web/public/vendor/vnc/LICENSE-APACHE "${out_dir}/licenses/vnc-rs-LICENSE-APACHE"

    if [[ "$os" == "windows" ]]; then
        need zip
        archive="${dirname}.zip"
        ( cd "$OUTPUT_DIR" && zip -qr "$archive" "$dirname" )
    else
        need tar
        archive="${dirname}.tar.gz"
        ( cd "$OUTPUT_DIR" && tar -czf "$archive" "$dirname" )
    fi
    log "Packaged: ${OUTPUT_DIR}/${archive} | 已打包：${OUTPUT_DIR}/${archive}"
}

build_targets() {
    local filter="$1" platform os arch
    for platform in "${PLATFORMS[@]}"; do
        os="${platform%/*}"
        arch="${platform#*/}"
        if [[ "$filter" == "all" || "$filter" == "$os" ]]; then
            build_one "$os" "$arch"
        fi
    done
}

generate_checksums() {
    log "Generating checksums | 正在生成校验和"
    local sha_cmd=""
    if command -v sha256sum >/dev/null 2>&1; then
        sha_cmd="sha256sum"
    elif command -v shasum >/dev/null 2>&1; then
        sha_cmd="shasum -a 256"
    else
        err "sha256sum or shasum is required | 需要 sha256sum 或 shasum"
        exit 1
    fi
    (
        cd "$OUTPUT_DIR"
        : > checksums-sha256.txt
        for file in *.tar.gz *.zip; do
            [[ -f "$file" ]] || continue
            $sha_cmd "$file" >> checksums-sha256.txt
        done
    )
    log "Checksums: ${OUTPUT_DIR}/checksums-sha256.txt | 校验和文件"
}

need go
log "${APP_NAME} build script | 构建脚本"
log "Version: ${VERSION} (${COMMIT}) | 版本：${VERSION} (${COMMIT})"
log "Target: ${TARGET} | 目标：${TARGET}"

build_web
log "Cleaning dist/ | 正在清理 dist/"
rm -rf "$OUTPUT_DIR"
mkdir -p "$OUTPUT_DIR"
build_targets "$TARGET"
generate_checksums

log "Done. Artifacts in dist/ | 完成，产物位于 dist/"
find "$OUTPUT_DIR" -maxdepth 1 -type f \( -name '*.tar.gz' -o -name '*.zip' \) -print 2>/dev/null || true