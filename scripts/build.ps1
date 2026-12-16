# build.ps1 — Cross-platform build and package script (PowerShell 7+)
# build.ps1 — 跨平台构建打包脚本（PowerShell 7+）
# Usage: pwsh -File scripts/build.ps1 [-Target all|windows|linux|darwin] [-SkipWeb]
# 用法：pwsh -File scripts/build.ps1 [-Target all|windows|linux|darwin] [-SkipWeb]
param(
    [ValidateSet("all", "windows", "linux", "darwin")]
    [string]$Target = "all",
    [switch]$SkipWeb
)

$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$PSDefaultParameterValues['*:Encoding'] = 'utf8NoBOM'

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Set-Location $Root
$env:GOWORK = 'off'

$AppName   = "go-port-forward"
$Version   = if ($env:VERSION) { $env:VERSION } else {
    $v = git describe --tags --always --dirty 2>$null
    if ($v) { $v } else { "dev" }
}
$Commit    = if ($env:COMMIT) { $env:COMMIT } else {
    $c = git rev-parse --short HEAD 2>$null
    if ($c) { $c } else { "unknown" }
}
$BuildTime = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
$OutputDir = Join-Path $Root 'dist'
$Module    = "github.com/shibingli/go-port-forward"
$LDFlags   = "-s -w -X $Module/internal/version.Version=$Version -X $Module/internal/version.BuildTime=$BuildTime -X $Module/internal/version.Commit=$Commit"

$Platforms = @(
    @{ OS = "windows"; Arch = "amd64" },
    @{ OS = "windows"; Arch = "arm64" },
    @{ OS = "linux";   Arch = "amd64" },
    @{ OS = "linux";   Arch = "arm64" },
    @{ OS = "linux";   Arch = "arm"   },
    @{ OS = "darwin";  Arch = "amd64" },
    @{ OS = "darwin";  Arch = "arm64" }
)

function Write-Log([string]$Message) { Write-Host "==> $Message" -ForegroundColor Cyan }
function Write-ErrorLine([string]$Message) { Write-Host "==> $Message" -ForegroundColor Red }
function Require-Command([string]$Name) {
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
        throw "missing required command: $Name | 缺少必需命令：$Name"
    }
}

function Build-Web {
    if ($SkipWeb) {
        Write-Log "Skipping frontend build (-SkipWeb) | 跳过前端构建 (-SkipWeb)"
        return
    }
    Require-Command 'pnpm'
    Write-Log "Building frontend | 正在构建前端"
    Push-Location (Join-Path $Root 'web')
    try {
        pnpm install --frozen-lockfile
        if ($LASTEXITCODE -ne 0) { throw 'pnpm install failed | pnpm install 失败' }
        pnpm run build
        if ($LASTEXITCODE -ne 0) { throw 'pnpm run build failed | pnpm run build 失败' }
    } finally {
        Pop-Location
    }
}

function Build-One([string]$OS, [string]$Arch) {
    $ext = if ($OS -eq "windows") { ".exe" } else { "" }
    $dirName = "${AppName}-${Version}-${OS}-${Arch}"
    $outDir = Join-Path $OutputDir $dirName
    New-Item -ItemType Directory -Path $outDir -Force | Out-Null

    Write-Log "Building ${OS}/${Arch} | 正在构建 ${OS}/${Arch}"
    $env:CGO_ENABLED = "0"
    $env:GOOS = $OS
    $env:GOARCH = $Arch
    go build -trimpath -ldflags $LDFlags -o (Join-Path $outDir "${AppName}${ext}") ./cmd/go-port-forward
    if ($LASTEXITCODE -ne 0) { throw "build failed for ${OS}/${Arch} | ${OS}/${Arch} 构建失败" }

    foreach ($file in @(
        @{ Source = "LICENSE"; Name = "LICENSE" },
        @{ Source = "NOTICE"; Name = "NOTICE" },
        @{ Source = "THIRD-PARTY-NOTICES.md"; Name = "THIRD-PARTY-NOTICES.md" }
    )) {
        $source = Join-Path $Root $file.Source
        if (Test-Path $source) {
            Copy-Item $source (Join-Path $outDir $file.Name)
        }
    }
    $configDir = Join-Path $Root 'configs'
    if (Test-Path $configDir) {
        Copy-Item $configDir (Join-Path $outDir 'configs') -Recurse -Force
    }
    # Keep the historical root-level config example for existing run instructions.
    # 保留根目录历史配置示例，兼容既有运行说明。
    if (Test-Path (Join-Path $configDir 'config.example.yaml')) {
        Copy-Item (Join-Path $configDir 'config.example.yaml') (Join-Path $outDir 'config.yaml.example')
    }

    $licenseDir = Join-Path $outDir 'licenses'
    New-Item -ItemType Directory -Force $licenseDir | Out-Null
    $vendorLicenses = @(
        @{ Source = "web/public/vendor/ironrdp/LICENSE"; Name = "ironrdp-LICENSE" },
        @{ Source = "web/public/vendor/vnc/LICENSE-MIT"; Name = "vnc-rs-LICENSE-MIT" },
        @{ Source = "web/public/vendor/vnc/LICENSE-APACHE"; Name = "vnc-rs-LICENSE-APACHE" }
    )
    foreach ($license in $vendorLicenses) {
        $source = Join-Path $Root $license.Source
        if (Test-Path $source) { Copy-Item $source (Join-Path $licenseDir $license.Name) }
    }

    $archiveName = if ($OS -eq "windows") { "${dirName}.zip" } else { "${dirName}.tar.gz" }
    $archivePath = Join-Path $OutputDir $archiveName
    if ($OS -eq "windows") {
        Compress-Archive -Path $outDir -DestinationPath $archivePath -Force
    } else {
        Require-Command 'tar'
        tar -czf $archivePath -C $OutputDir $dirName
        if ($LASTEXITCODE -ne 0) { throw "tar failed for ${dirName} | ${dirName} 打包失败" }
    }
    Write-Log "Packaged: $archivePath | 已打包：$archivePath"
}

function Build-Targets([string]$Filter) {
    foreach ($platform in $Platforms) {
        if ($Filter -eq "all" -or $Filter -eq $platform.OS) {
            Build-One -OS $platform.OS -Arch $platform.Arch
        }
    }
}

function Write-Checksums {
    Write-Log "Generating checksums | 正在生成校验和"
    $files = Get-ChildItem -Path $OutputDir -File | Where-Object { $_.Extension -in '.zip', '.gz' }
    $checksums = foreach ($file in $files) {
        $hash = (Get-FileHash -Path $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
        "$hash  $($file.Name)"
    }
    $checksums | Set-Content (Join-Path $OutputDir 'checksums-sha256.txt') -Encoding utf8NoBOM
    Write-Log "Checksums: $(Join-Path $OutputDir 'checksums-sha256.txt') | 校验和文件"
}

try {
    Require-Command 'go'
    Write-Log "${AppName} build script | 构建脚本"
    Write-Log "Version: $Version ($Commit) | 版本：$Version ($Commit)"
    Write-Log "Target: $Target | 目标：$Target"

    Build-Web
    if (Test-Path $OutputDir) {
        Write-Log "Cleaning dist/ | 正在清理 dist/"
        Remove-Item -Recurse -Force $OutputDir
    }
    New-Item -ItemType Directory -Path $OutputDir -Force | Out-Null
    Build-Targets -Filter $Target
    Write-Checksums
    Write-Log "Done. Artifacts in dist/ | 完成，产物位于 dist/"
    Get-ChildItem -Path $OutputDir -File | Where-Object { $_.Extension -in '.zip', '.gz' } |
        Format-Table Name, @{ N = "SizeMB"; E = { "{0:N1}" -f ($_.Length / 1MB) } } -AutoSize
} catch {
    Write-ErrorLine $_.Exception.Message
    exit 1
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
}