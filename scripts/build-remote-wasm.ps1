# build-remote-wasm.ps1 — Update, rebuild, and package IronRDP / vnc-rs WASM (PowerShell 7+)
# build-remote-wasm.ps1 — 更新、编译并打包 IronRDP / vnc-rs WASM（PowerShell 7+）
# Usage:
#   pwsh -File scripts/build-remote-wasm.ps1
#   pwsh -File scripts/build-remote-wasm.ps1 -Update
#   pwsh -File scripts/build-remote-wasm.ps1 -Update -IronRdpRev <tag-or-sha>
#   pwsh -File scripts/build-remote-wasm.ps1 -Package
param(
    [switch]$SkipIronRDP,
    [switch]$SkipVNC,
    [switch]$Update,
    [switch]$Package,
    [string]$IronRdpRev = ""
)
$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$PSDefaultParameterValues['*:Encoding'] = 'utf8NoBOM'
$env:GOWORK = 'off'

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$WasmRoot = Join-Path $Root 'web\remote-wasm'
$VendorRoot = Join-Path $Root 'web\public\vendor'
$DistRoot = Join-Path $Root 'dist\remote-wasm'

function Require-Command([string]$Name) {
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
        throw "missing command: $Name | 缺少命令：$Name"
    }
}

function Build-VNC {
    Require-Command 'wasm-pack'
    Write-Host '==> Building vnc-rs WASM | 正在构建 vnc-rs WASM'
    Push-Location (Join-Path $WasmRoot 'vnc-wasm')
    try {
        if ($Update) {
            Require-Command 'cargo'
            Write-Host '==> Updating vnc-rs Cargo dependencies | 正在更新 vnc-rs Cargo 依赖'
            cargo update
            if ($LASTEXITCODE -ne 0) { throw 'cargo update failed | cargo update 失败' }
        }
        wasm-pack build --target web --out-dir pkg --release
        if ($LASTEXITCODE -ne 0) { throw 'vnc-rs WASM build failed | vnc-rs WASM 构建失败' }
        $out = Join-Path $VendorRoot 'vnc'
        New-Item -ItemType Directory -Force $out | Out-Null
        Copy-Item 'pkg\icon_vnc_wasm.js' (Join-Path $out 'icon_vnc_wasm.js') -Force
        Copy-Item 'pkg\icon_vnc_wasm_bg.wasm' (Join-Path $out 'icon_vnc_wasm_bg.wasm') -Force
        Copy-Item 'vendor\vnc-rs\LICENSE-APACHE' (Join-Path $out 'LICENSE-APACHE') -Force
        Copy-Item 'vendor\vnc-rs\LICENSE-MIT' (Join-Path $out 'LICENSE-MIT') -Force
    } finally {
        Pop-Location
    }
}

function Resolve-IronRdpRevision {
    if ($IronRdpRev) { return $IronRdpRev }
    $release = Invoke-RestMethod -Uri 'https://api.github.com/repos/Devolutions/IronRDP/releases/latest' -Headers @{ 'User-Agent' = 'go-port-forward-build' }
    if (-not $release.tag_name) { throw 'cannot resolve latest IronRDP release | 无法解析 IronRDP 最新版本' }
    return [string]$release.tag_name
}

function Build-IronRDP {
    Require-Command 'npm'
    if ($Update) {
        $rev = Resolve-IronRdpRevision
        $env:ICON_IRONRDP_REV = $rev
        Write-Host "==> IronRDP revision: $rev | IronRDP 版本：$rev"
    } elseif ($IronRdpRev) {
        $env:ICON_IRONRDP_REV = $IronRdpRev
    }
    Write-Host '==> Building IronRDP WASM | 正在构建 IronRDP WASM'
    Push-Location (Join-Path $WasmRoot 'ironrdp-wasm')
    try {
        npm ci
        if ($LASTEXITCODE -ne 0) { throw 'IronRDP npm ci failed | IronRDP npm ci 失败' }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw 'IronRDP WASM build failed | IronRDP WASM 构建失败' }
        $out = Join-Path $VendorRoot 'ironrdp'
        New-Item -ItemType Directory -Force $out | Out-Null
        Copy-Item 'pkg\rdp_client.js' (Join-Path $out 'rdp_client.js') -Force
        Copy-Item 'pkg\rdp_client_bg.wasm' (Join-Path $out 'rdp_client_bg.wasm') -Force
        Copy-Item 'LICENSE' (Join-Path $out 'LICENSE') -Force
    } finally {
        Pop-Location
        Remove-Item Env:ICON_IRONRDP_REV -ErrorAction SilentlyContinue
    }
}

function Package-Assets {
    Write-Host '==> Packaging remote WASM assets | 正在打包远程 WASM 资产'
    New-Item -ItemType Directory -Force $DistRoot | Out-Null
    $stage = Join-Path $DistRoot 'assets'
    if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
    New-Item -ItemType Directory -Force $stage | Out-Null
    Copy-Item (Join-Path $VendorRoot 'ironrdp') $stage -Recurse -Force -ErrorAction SilentlyContinue
    Copy-Item (Join-Path $VendorRoot 'vnc') $stage -Recurse -Force -ErrorAction SilentlyContinue
    Copy-Item (Join-Path $WasmRoot 'README.md') (Join-Path $stage 'README.md') -Force

    $files = Get-ChildItem -Path $stage -Recurse -File | Sort-Object FullName
    $checksums = foreach ($file in $files) {
        $relative = [System.IO.Path]::GetRelativePath($stage, $file.FullName)
        $hash = (Get-FileHash -Path $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
        "$hash  $relative"
    }
    $checksums | Set-Content (Join-Path $stage 'SHA256SUMS') -Encoding utf8NoBOM

    $archive = Join-Path $DistRoot 'remote-wasm-assets.zip'
    if (Test-Path $archive) { Remove-Item -Force $archive }
    Compress-Archive -Path $stage -DestinationPath $archive -Force
    Write-Host "==> Package: $archive | 安装包：$archive"
}

if (-not $SkipVNC) { Build-VNC }
if (-not $SkipIronRDP) { Build-IronRDP }
if ($Package) { Package-Assets }

Write-Host "==> Remote WASM assets updated: $VendorRoot | 远程 WASM 资产已更新"
Write-Host "    Sources: $WasmRoot | 源码目录"