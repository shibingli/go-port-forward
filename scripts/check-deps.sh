#!/usr/bin/env bash
# check-deps.sh — Dependency and forbidden API guard
# check-deps.sh — 依赖与禁用 API 守卫
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
fail=0

# check_go rejects a pattern in project Go files; prod=1 skips tests.
# check_go 在项目 Go 文件中拒绝匹配；prod=1 时跳过测试文件。
check_go() {
    local description="$1" pattern="$2" prod="${3:-0}" found
    if [[ "$prod" -eq 1 ]]; then
        found="$(grep -rnE "$pattern" --include='*.go' --exclude='*_test.go' \
            --exclude-dir=web --exclude-dir=dist --exclude-dir=.git --exclude-dir=.run-cfg \
            --exclude-dir=.tmp-run --exclude-dir=.tmp-auth --exclude-dir=.tmp-linux \
            --exclude-dir=.tmp-win --exclude-dir=.cache --exclude-dir=docs \
            --exclude-dir=data --exclude-dir=data2 --exclude-dir=logs --exclude-dir=logs2 . 2>/dev/null || true)"
    else
        found="$(grep -rnE "$pattern" --include='*.go' \
            --exclude-dir=web --exclude-dir=dist --exclude-dir=.git --exclude-dir=.run-cfg \
            --exclude-dir=.tmp-run --exclude-dir=.tmp-auth --exclude-dir=.tmp-linux \
            --exclude-dir=.tmp-win --exclude-dir=.cache --exclude-dir=docs \
            --exclude-dir=data --exclude-dir=data2 --exclude-dir=logs --exclude-dir=logs2 . 2>/dev/null || true)"
    fi
    if [[ -n "$found" ]]; then
        echo "FAIL: $description | 失败：$description"
        echo "$found"
        fail=1
    else
        echo "OK: $description | 通过：$description"
    fi
}

check_go "standard encoding/json|base64|xml imports" '"encoding/(json|json/v2|json/jsontext|base64|xml)"'
check_go "standard regexp imports" '^[[:space:]]*"(regexp|github\.com/dlclark/regexp2)"[[:space:]]*$'
check_go "standard log imports" '^[[:space:]]*"(log|log/slog)"[[:space:]]*$'
check_go "fmt.Errorf usage" 'fmt\.Errorf' 1
check_go "direct panic in non-test code" '\bpanic\(' 1
check_go "forbidden html/template import" '^[[:space:]]*"html/template"[[:space:]]*$'
check_go "forbidden gorilla/websocket" 'github\.com/gorilla/websocket'

if grep -nE '^[[:space:]]*replace[[:space:]]' go.mod >/dev/null 2>&1; then
    echo "FAIL: local replace directives | 失败：存在本地 replace"
    grep -nE '^[[:space:]]*replace[[:space:]]' go.mod
    fail=1
else
    echo "OK: no local replace directives | 通过：无本地 replace"
fi

if grep -qE 'github\.com/shibingli/ydx/(log|errs|json|regexpx|router|config|gc|pool|buffpool|sysinfo|client|waf|websocket|guomi|afs|base64)' go.mod; then
    echo "OK: ydx modules are referenced by version | 通过：ydx 模块按版本引用"
else
    echo "FAIL: expected ydx module references in go.mod | 失败：go.mod 缺少 ydx 模块引用"
    fail=1
fi

if [[ "$fail" -ne 0 ]]; then
    echo "dependency guard failed | 依赖守卫失败"
    exit 1
fi
echo "dependency guard passed | 依赖守卫通过"