#!/usr/bin/env bash
# build-remote-wasm.sh — Update, rebuild, and package IronRDP / vnc-rs WASM
# build-remote-wasm.sh — 更新、编译并打包 IronRDP / vnc-rs WASM
# Usage:
#   bash scripts/build-remote-wasm.sh
#   bash scripts/build-remote-wasm.sh --update
#   bash scripts/build-remote-wasm.sh --update --ironrdp-rev=<tag-or-sha>
#   bash scripts/build-remote-wasm.sh --package
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WASM_ROOT="$ROOT/web/remote-wasm"
VENDOR_ROOT="$ROOT/web/public/vendor"
DIST_ROOT="$ROOT/dist/remote-wasm"
IRONRDP_REV=""
UPDATE=0
PACKAGE=0
SKIP_VNC=0
SKIP_IRONRDP=0

for arg in "$@"; do
    case "$arg" in
        --update) UPDATE=1 ;;
        --package) PACKAGE=1 ;;
        --skip-vnc) SKIP_VNC=1 ;;
        --skip-ironrdp) SKIP_IRONRDP=1 ;;
        --ironrdp-rev=*) IRONRDP_REV="${arg#*=}" ;;
        *) echo "unknown argument: $arg | 未知参数：$arg" >&2; exit 2 ;;
    esac
done

need() { command -v "$1" >/dev/null 2>&1 || { echo "missing command: $1 | 缺少命令：$1" >&2; exit 1; }; }

build_vnc() {
    need wasm-pack
    echo "==> Building vnc-rs WASM | 正在构建 vnc-rs WASM"
    pushd "$WASM_ROOT/vnc-wasm" >/dev/null
    if [[ "$UPDATE" -eq 1 ]]; then
        need cargo
        echo "==> Updating vnc-rs Cargo dependencies | 正在更新 vnc-rs Cargo 依赖"
        cargo update
    fi
    wasm-pack build --target web --out-dir pkg --release
    mkdir -p "$VENDOR_ROOT/vnc"
    cp pkg/icon_vnc_wasm.js pkg/icon_vnc_wasm_bg.wasm "$VENDOR_ROOT/vnc/"
    cp vendor/vnc-rs/LICENSE-APACHE vendor/vnc-rs/LICENSE-MIT "$VENDOR_ROOT/vnc/"
    popd >/dev/null
}

build_ironrdp() {
    need npm
    if [[ "$UPDATE" -eq 1 && -z "$IRONRDP_REV" ]]; then
        need curl
        IRONRDP_REV="$(curl -fsSL 'https://api.github.com/repos/Devolutions/IronRDP/releases/latest' \
            | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
        [[ -n "$IRONRDP_REV" ]] || { echo "cannot resolve latest IronRDP release | 无法解析 IronRDP 最新版本" >&2; exit 1; }
    fi
    if [[ -n "$IRONRDP_REV" ]]; then
        export ICON_IRONRDP_REV="$IRONRDP_REV"
        echo "==> IronRDP revision: $IRONRDP_REV | IronRDP 版本：$IRONRDP_REV"
    fi
    echo "==> Building IronRDP WASM | 正在构建 IronRDP WASM"
    pushd "$WASM_ROOT/ironrdp-wasm" >/dev/null
    npm ci
    npm run build
    mkdir -p "$VENDOR_ROOT/ironrdp"
    cp pkg/rdp_client.js pkg/rdp_client_bg.wasm "$VENDOR_ROOT/ironrdp/"
    cp LICENSE "$VENDOR_ROOT/ironrdp/"
    popd >/dev/null
    unset ICON_IRONRDP_REV
}

package_assets() {
    echo "==> Packaging remote WASM assets | 正在打包远程 WASM 资产"
    mkdir -p "$DIST_ROOT"
    local stage="$DIST_ROOT/assets"
    rm -rf "$stage"
    mkdir -p "$stage"
    cp -R "$VENDOR_ROOT/ironrdp" "$stage/" 2>/dev/null || true
    cp -R "$VENDOR_ROOT/vnc" "$stage/" 2>/dev/null || true
    cp "$WASM_ROOT/README.md" "$stage/README.md"
    local sha_cmd="sha256sum"
    if ! command -v sha256sum >/dev/null 2>&1; then
        command -v shasum >/dev/null 2>&1 || { err "sha256sum or shasum is required | 需要 sha256sum 或 shasum"; exit 1; }
        sha_cmd="shasum -a 256"
    fi
    (
        cd "$stage"
        find . -type f ! -name SHA256SUMS | sort | while IFS= read -r file; do $sha_cmd "$file"; done > SHA256SUMS
    )
    tar -czf "$DIST_ROOT/remote-wasm-assets.tar.gz" -C "$DIST_ROOT" assets
    if command -v zip >/dev/null 2>&1; then
        ( cd "$DIST_ROOT" && rm -f remote-wasm-assets.zip && zip -qr remote-wasm-assets.zip assets )
    fi
    echo "==> Package: $DIST_ROOT/remote-wasm-assets.tar.gz | 安装包"
}

if [[ "$SKIP_VNC" -eq 0 ]]; then build_vnc; fi
if [[ "$SKIP_IRONRDP" -eq 0 ]]; then build_ironrdp; fi
if [[ "$PACKAGE" -eq 1 ]]; then package_assets; fi

echo "==> Remote WASM assets updated: $VENDOR_ROOT | 远程 WASM 资产已更新"
echo "    Sources: $WASM_ROOT | 源码目录"