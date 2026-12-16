# check-deps.ps1 — Dependency and forbidden API guard (PowerShell 7+)
# check-deps.ps1 — 依赖与禁用 API 守卫（PowerShell 7+）
$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$PSDefaultParameterValues['*:Encoding'] = 'utf8NoBOM'

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Set-Location $Root
$fail = $false

function Check-NoMatches([string]$Description, [object[]]$Found) {
    if ($Found) {
        Write-Host "FAIL: $Description | 失败：$Description" -ForegroundColor Red
        $Found | ForEach-Object { Write-Host $_ }
        $script:fail = $true
    } else {
        Write-Host "OK: $Description | 通过：$Description" -ForegroundColor Green
    }
}

$excludeDirs = @('web', 'dist', '.git', '.run-cfg', '.tmp-run', '.tmp-auth', '.tmp-linux', '.tmp-win', '.cache', 'docs', 'data', 'data2', 'logs', 'logs2')
$allGo = Get-ChildItem -Path $Root -Recurse -File -Filter '*.go' |
    Where-Object {
        $relative = [System.IO.Path]::GetRelativePath($Root, $_.FullName)
        $segments = $relative -split '[\\/]'
        -not ($segments | Where-Object { $_ -in $excludeDirs })
    }
$prodGo = $allGo | Where-Object { $_.Name -notlike '*_test.go' }

Check-NoMatches 'standard encoding/json|base64|xml imports' ($allGo | Select-String -Pattern '"encoding/(json|json/v2|json/jsontext|base64|xml)"')
Check-NoMatches 'standard regexp imports' ($allGo | Select-String -Pattern '^\s*"(regexp|github\.com/dlclark/regexp2)"\s*$')
Check-NoMatches 'standard log imports' ($allGo | Select-String -Pattern '^\s*"(log|log/slog)"\s*$')
Check-NoMatches 'fmt.Errorf usage' ($prodGo | Select-String -Pattern 'fmt\.Errorf')
Check-NoMatches 'direct panic in non-test code' ($prodGo | Select-String -Pattern '\bpanic\(')
Check-NoMatches 'forbidden html/template import' ($allGo | Select-String -Pattern '^\s*"html/template"\s*$')
Check-NoMatches 'forbidden gorilla/websocket' ($allGo | Select-String -Pattern 'github\.com/gorilla/websocket')
Check-NoMatches 'no local replace directives' (Select-String -Path (Join-Path $Root 'go.mod') -Pattern '^\s*replace\s')

$ydx = Select-String -Path (Join-Path $Root 'go.mod') -Pattern 'github\.com/shibingli/ydx/(log|errs|json|regexpx|router|config|gc|pool|buffpool|sysinfo|client|waf|websocket|guomi|afs|base64)'
if ($ydx) {
    Write-Host 'OK: ydx modules are referenced by version | 通过：ydx 模块按版本引用' -ForegroundColor Green
} else {
    Write-Host 'FAIL: expected ydx module references in go.mod | 失败：go.mod 缺少 ydx 模块引用' -ForegroundColor Red
    $fail = $true
}

if ($fail) {
    Write-Host 'dependency guard failed | 依赖守卫失败' -ForegroundColor Red
    exit 1
}
Write-Host 'dependency guard passed | 依赖守卫通过' -ForegroundColor Green