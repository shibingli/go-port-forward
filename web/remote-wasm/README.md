# Remote Desktop WASM Sources

本目录保存浏览器远程桌面客户端的源码与可重打包方案，供定期升级 IronRDP 与 vnc-rs 后重新生成 `web/public/vendor` 下的离线资产。

| 目录 | 用途 | 上游 / 许可 |
|---|---|---|
| `ironrdp-wasm/` | IronRDP WebAssembly 绑定与 RDCleanPath 示例代理 | IronRDP / ironrdp-wasm，MIT |
| `vnc-wasm/` | vnc-rs WebAssembly 绑定 | vnc-rs，MIT / Apache-2.0 |

## 构建前置

- Rust 工具链与 `wasm32-unknown-unknown` target
- `wasm-pack`
- Node.js 24 LTS 与 npm
- IronRDP 构建会读取 `ironrdp-wasm/bin/prepare-ironrdp.js` 中固定的上游 revision，下载到 `.ironrdp/` 并应用 `patches/`；vnc-rs 以 `vnc-wasm/vendor/vnc-rs` 形式随仓库固定。

## 重新打包

Windows（PowerShell 7+）：

```powershell
# 仅重新编译并复制资产
pwsh -NoProfile -File scripts/build-remote-wasm.ps1

# 更新依赖（vnc: cargo update；IronRDP: 最新 GitHub Release）后重编译
pwsh -NoProfile -File scripts/build-remote-wasm.ps1 -Update

# 指定 IronRDP tag/SHA 更新
pwsh -NoProfile -File scripts/build-remote-wasm.ps1 -Update -IronRdpRev v0.10.0

# 重编译并打包 dist/remote-wasm/remote-wasm-assets.zip
pwsh -NoProfile -File scripts/build-remote-wasm.ps1 -Package
```

Linux/macOS：

```bash
bash scripts/build-remote-wasm.sh
bash scripts/build-remote-wasm.sh --update
bash scripts/build-remote-wasm.sh --update --ironrdp-rev=v0.10.0
bash scripts/build-remote-wasm.sh --package
```

脚本只覆盖以下发布资产，不修改前端源码：

- `web/public/vendor/ironrdp/rdp_client.js`
- `web/public/vendor/ironrdp/rdp_client_bg.wasm`
- `web/public/vendor/vnc/icon_vnc_wasm.js`
- `web/public/vendor/vnc/icon_vnc_wasm_bg.wasm`

许可证文件随资产复制；发布包中的 `THIRD-PARTY-NOTICES.md` 必须同步更新版本与许可证。

## 定期升级流程

1. IronRDP：执行 `-Update`/`--update` 自动查询最新 Release 并设置 `ICON_IRONRDP_REV`；如补丁不兼容，同步更新 `ironrdp-wasm/patches/`。也可手动修改 `bin/prepare-ironrdp.js` 的 revision。
2. vnc-rs：执行 `-Update`/`--update` 运行 `cargo update`；跨小版本升级 `vendor/vnc-rs` 时需同步 `vnc-wasm/src/lib.rs` 的 API 适配。
3. 运行 `pnpm run build`、`pnpm run verify:offline` 与前端单测；确认 WASM 文件已进入 `dist/vendor`。
4. 执行后端 `go test -race ./...`，重点回归 VNC 子协议、RDCleanPath、RDP 证书 TOFU 与 CSP `wasm-unsafe-eval`。
5. 提交源码、构建脚本、生成的 WASM 资产与许可证变更。

> 运行期不访问 CDN；WASM 仅从同源 `/vendor/...` 加载。CSP 只在 `/hosts/*/vnc`、`/hosts/*/rdp`（以及 SSH 页面）允许 `wasm-unsafe-eval`，不允许 `unsafe-eval` 或内联脚本。