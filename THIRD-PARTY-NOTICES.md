# Third-Party Notices

本项目使用以下第三方组件。各组件版权与许可证归其各自权利人所有；发布时请遵循对应许可证并随包附上本文件与相关许可证文本。

> 依赖分类以 `go list -deps ./cmd/go-port-forward` 的生产链接图与 `web/package.json` 为准。测试工具、仅用于上游互操作测试的模块不会进入发布二进制，单独列在“测试/构建期”一节。

## 1. 后端运行时（链接进二进制）

| 组件 | 用途 | 许可证 |
|---|---|---|
| github.com/shibingli/ydx/afs | 内嵌静态资源访问 | Apache-2.0 |
| github.com/shibingli/ydx/base64 | Base64 编解码 | Apache-2.0 |
| github.com/shibingli/ydx/buffpool | 转发缓冲池 | Apache-2.0 |
| github.com/shibingli/ydx/client | HTTP/HTTPS 反向代理、主机池、SSE | Apache-2.0 |
| github.com/shibingli/ydx/config | 分层配置加载 | Apache-2.0 |
| github.com/shibingli/ydx/errs | 错误封装 | Apache-2.0 |
| github.com/shibingli/ydx/gc | GC 调度 | Apache-2.0 |
| github.com/shibingli/ydx/guomi | SM4-GCM 国密加解密 | Apache-2.0 |
| github.com/shibingli/ydx/json | JSON 编解码 | Apache-2.0 |
| github.com/shibingli/ydx/log | 结构化日志 | Apache-2.0 |
| github.com/shibingli/ydx/middleware/accesslog | HTTP 访问日志 | Apache-2.0 |
| github.com/shibingli/ydx/middleware/recovery | Panic 恢复 | Apache-2.0 |
| github.com/shibingli/ydx/middleware/requestid | 请求 ID | Apache-2.0 |
| github.com/shibingli/ydx/middleware/reqlog | 请求日志字段 | Apache-2.0 |
| github.com/shibingli/ydx/protocol | 协议辅助 | Apache-2.0 |
| github.com/shibingli/ydx/xml | XML 编解码 | Apache-2.0 |
| github.com/shibingli/ydx/pool | 有界 worker 池 | Apache-2.0 |
| github.com/shibingli/ydx/regexpx | 正则引擎 | Apache-2.0 |
| github.com/shibingli/ydx/router | HTTP 路由与 SPA | Apache-2.0 |
| github.com/shibingli/ydx/sysinfo | 运行时/系统信息 | Apache-2.0 |
| github.com/shibingli/ydx/waf | SecLang WAF 引擎 | Apache-2.0 |
| github.com/shibingli/ydx/websocket | WebSocket 服务端/客户端 | Apache-2.0 |
| github.com/emmansun/gmsm | SM2/SM3/SM4 国密算法（ydx/guomi 传递依赖） | MIT |
| github.com/corazawaf/libinjection-go | SQLi/XSS 检测（ydx/waf 传递依赖） | BSD-3-Clause |
| github.com/tetratelabs/wazero | WAF 规则运行时 | Apache-2.0 |
| github.com/klauspost/compress | WebSocket 压缩（flate） | BSD-3-Clause |
| github.com/kardianos/service | Windows Service / systemd / launchd 封装 | Zlib |
| go.etcd.io/bbolt | 嵌入式 KV 存储 | MIT |
| gopkg.in/natefinch/lumberjack.v2 | 日志文件轮转 | MIT |
| github.com/spf13/pflag | 命令行参数 | BSD-3-Clause |
| github.com/spf13/viper | 配置文件解析 | MIT |
| github.com/go-viper/mapstructure/v2 | 配置映射 | MIT |
| github.com/spf13/afero | 文件系统抽象 | Apache-2.0 |
| github.com/spf13/cast | 类型转换 | MIT |
| github.com/subosito/gotenv | .env 读取 | MIT |
| github.com/sagikazarmark/locafero | 配置路径查找 | MIT |
| github.com/pelletier/go-toml/v2 | TOML 解析 | MIT |
| go.yaml.in/yaml/v3 | YAML 解析 | MIT / Apache-2.0 |
| github.com/fsnotify/fsnotify | 配置热加载文件监听 | BSD-3-Clause |
| golang.org/x/crypto | SSH、ACME/autocert、密码学原语 | BSD-3-Clause |
| golang.org/x/net | HTTP/2、网络辅助 | BSD-3-Clause |
| golang.org/x/sys | 平台系统调用 | BSD-3-Clause |
| golang.org/x/text | 字符编码与文本处理 | BSD-3-Clause |

## 2. 前端运行时（打包进 SPA）

| 组件 | 用途 | 许可证 |
|---|---|---|
| Vue 3 / Vue Router | 前端框架与路由 | MIT |
| Pinia | 状态管理 | MIT |
| VueUse | 组合式工具集 | MIT |
| vue-i18n | 中英双语 | MIT |
| @iconify/vue | 本地离线图标运行时 | MIT |
| @iconify-json/lucide | 图标子集化（构建期读取，产物内联；devDependency） | ISC |
| @xterm/xterm / @xterm/addon-fit | SSH 网页终端 | MIT |
| Tailwind CSS v4 | CSS 设计系统（构建期生成，产物内联） | MIT |

## 3. WebAssembly 远程桌面资产与源码

| 组件 | 用途 | 许可证 |
|---|---|---|
| IronRDP / ironrdp-wasm | 浏览器内 RDP 客户端与 RDCleanPath 示例 | MIT |
| vnc-rs | 浏览器内 VNC RFB 客户端 | MIT / Apache-2.0 |
| ICON vnc-wasm glue（`web/remote-wasm/vnc-wasm`） | vnc-rs 的 wasm-bindgen 绑定 | 随项目许可证；源码位于仓库内 |

许可证文本位于：

- `web/public/vendor/ironrdp/LICENSE`
- `web/public/vendor/vnc/LICENSE-APACHE`
- `web/public/vendor/vnc/LICENSE-MIT`

WASM 资产的源码与重打包脚本位于 `web/remote-wasm/`，升级步骤见 `web/remote-wasm/README.md`。vnc-rs 的 Rust 依赖锁定在 `vnc-wasm/Cargo.lock`；IronRDP 由固定 revision 构建。Rust crates 静态链接进 WASM，其许可证需通过 `cargo-about`/`cargo-deny` 在发布前生成并随包附带；本文件不逐一展开 70+ 个 crate。

## 4. 测试 / 构建期（不进入发布二进制）

| 组件 | 用途 | 许可证 |
|---|---|---|
| Vite / vue-tsc / Vitest / ESLint / @vue/test-utils / jsdom | 前端构建与测试 | MIT |
| TypeScript | 类型检查与编译期工具 | Apache-2.0 |
| pnpm | 包管理 | MIT |
| github.com/coder/websocket | 仅 ydx/websocket 的上游互操作测试 | ISC |
| github.com/quic-go/quic-go / qpack | 仅 ydx/websocket 的 HTTP/3 测试 | MIT |
| github.com/stretchr/testify / go-cmp / quicktest | Go 测试断言工具 | MIT / BSD-3-Clause |
| github.com/davecgh/go-spew | Go 测试断言工具（仅模块图，未进入生产二进制） | ISC |
| golang.org/x/tools / x/mod | 模块图工具依赖（未进入生产二进制） | BSD-3-Clause |

> **`ydx/websocket` 不是 `github.com/coder/websocket` 的封装**：生产代码使用 ydx 自有 WebSocket 实现；`coder/websocket` 仅出现在 ydx/websocket 的互操作测试中，不出现在 `go list -deps ./cmd/go-port-forward` 的生产链接图里。

## 5. 依赖核验与发布

```bash
# 生产链接的 Go 模块（含版本，不含测试工具） | Production-linked Go modules with versions
GOWORK=off go list -deps -f '{{if not .Standard}}{{with .Module}}{{.Path}} {{.Version}}{{end}}{{end}}' ./cmd/go-port-forward | sort -u
# 完整模块图（含测试依赖） | Full module graph including tests
GOWORK=off go list -m all
cd web && pnpm list --prod --depth 0
```

发布前应据此生成 SBOM，并附带本文件、`NOTICE` 与各许可证原文。当前发布包已包含项目 `LICENSE`、`NOTICE`、本文件，以及 `licenses/ironrdp-LICENSE`、`licenses/vnc-rs-LICENSE-*`。本项目 `LICENSE`（Apache-2.0）与 `NOTICE` 仅覆盖本项目自身代码与署名，不改变第三方许可证。商用引用请按 `NOTICE` 与 README 许可说明保留来源声明。