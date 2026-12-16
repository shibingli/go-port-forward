# Scripts

本目录集中存放跨平台打包、校验与 WASM 工具脚本。所有脚本都从自身位置解析仓库根目录，可从任意工作目录调用。

| 脚本 | 用途 | 依赖 |
|---|---|---|
| `build.ps1` / `build.sh` | 构建前端、交叉编译 7 个平台、复制 `configs/` 全部示例（含 `geo.example.json`）、打包并生成 SHA-256 校验和 | Go 1.27.5+、pnpm 12+、PowerShell 7+ 或 Bash、`tar`；Windows 包需要 `Compress-Archive` |
| `check-deps.ps1` / `check-deps.sh` | 禁用标准库 `encoding/json`/`regexp`/`log`/`html/template`、`fmt.Errorf`、裸 `panic`、`gorilla/websocket` 与本地 `replace` 守卫 | Go、PowerShell 7+ 或 Bash |
| `build-remote-wasm.ps1` / `build-remote-wasm.sh` | 更新依赖、重编译 IronRDP / vnc-rs WASM、复制到 `web/public/vendor` 并可打包资产 | Rust、`wasm32-unknown-unknown`、`wasm-pack`、Node/npm；vnc 更新需要 Cargo |
| `../web/scripts/*.mjs` | 前端图标子集化、i18n/离线/图标校验 | Node 24+；保留在 `web/` 内以复用 `package.json` 与前端依赖 |

## 常用命令

```powershell
# Windows / PowerShell 7+
.\scripts\build.ps1
.\scripts\build.ps1 -Target windows -SkipWeb
.\scripts\check-deps.ps1
.\scripts\build-remote-wasm.ps1
.\scripts\build-remote-wasm.ps1 -Update -Package
```

```bash
# Linux / macOS / Git Bash
bash scripts/build.sh
bash scripts/build.sh windows --skip-web
bash scripts/check-deps.sh
bash scripts/build-remote-wasm.sh
bash scripts/build-remote-wasm.sh --update --package
```

## 兼容性与编码约定

- PowerShell 脚本使用 PowerShell 7+，含中文的 `.ps1` 必须保存为 UTF-8 with BOM；执行时显式设置 `[Console]::OutputEncoding` 与 `$OutputEncoding` 为 UTF-8。
- Bash 脚本使用 `set -euo pipefail`，必须通过 `bash -n`；支持 Linux/macOS 的 `sha256sum` 或 `shasum`。
- Go/Markdown/JSON/YAML/TS/Vue 使用 UTF-8 无 BOM。
- Windows 上优先使用 `pwsh.exe`；不要用 `cmd.exe` 运行脚本。
- 构建前设置 `GOWORK=off`，避免父目录 `go.work` 干扰。
- 发布前在干净环境执行 `scripts/check-deps.*`、后端 `go test -race ./...`、前端 `pnpm run build` 与 `pnpm run verify:offline`。

根目录不再保留 `build.ps1` / `build.sh` 副本；旧引用必须改为 `scripts/` 路径。