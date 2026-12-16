# AGENTS.md — Go Port Forward（跨平台 TCP/UDP 端口转发网关）

> 版本：v2.0 · 更新日期：2026-12-16
> 适用：所有自动化编码代理与人类协作者。
> 配套：`CLAUDE.md`（Claude 补充约定）、`README.md`（用户文档）。
> 冲突处理：本文件与 `CLAUDE.md` 冲突时，以更严格的安全、合规与数据保护要求为准。

## 0. 项目身份与基线

### 0.1 产品

Go Port Forward 是轻量级跨平台 **TCP / UDP / Both / HTTP / HTTPS** 端口转发网关，内置单二进制 Web 管理面。目标是在不引入外部运行时、数据库和网络依赖的前提下，提供可观测、可持久化、可服务化的端口转发与多后端负载均衡能力。

核心能力：

| 能力 | 说明 |
|---|---|
| 端口转发 | TCP、UDP、双协议同时转发；监听地址与目标地址分离 |
| 规则生命周期 | 创建、更新、启停、删除；启动时自动恢复启用规则 |
| 流量观测 | 每规则字节数、活动连接、累计连接、错误与最近状态变化 |
| 运行诊断 | 运行时/GC/协程池/协议分布/热点与错误规则快照 |
| WSL2 导入 | Windows 上发现 WSL2 发行版监听端口并批量导入 |
| HTTP/HTTPS 转发 | 基于 `ydx/client` 的七层反向代理；支持上游 HTTP/HTTPS、Host 保留、SSE、WebSocket 原样桥接、三态 `websocket_enabled`/`sse_enabled`/`header_forwarding`、逐跳头净化与 MIME 原样转发 |
| 群组负载均衡 | 单规则多后端；轮询/加权/最少连接/随机/IP 哈希/URI 哈希；`listen_port=0` 自动分配；TCP/UDP/HTTP 健康检查自动下线与恢复；HTTP 按 Header/Query/User-Agent/Path/PathQuery 正则路由 |
| WAF 防护 | 每规则 `ydx/waf`；block/detect/off、内联 SecLang、规则文件、排除路径、请求/响应体检测；控制台 `/waf` 支持拖放排序 |
| 访问控制 | 全局 IP、子网、域名（含 `*.` 通配）、GEO 本地 JSON、正则；首个命中规则决定放行/拦截；GEO 启动加载、相对配置目录、最长前缀、失败关闭 |
| ACME 证书 | HTTPS 规则可自动获取/续期证书（TLS-ALPN-01），签发前临时自签名回退；支持运行时临时证书替换 |
| 远程主机控制 | 主机分组与检索；SSH 网页终端（xterm.js + `ydx/websocket`）、VNC 网页客户端（vnc-rs WASM + WebSocket 桥接）、RDP 网页客户端（IronRDP WASM + RDCleanPath）；凭证 SM4-GCM 加密存储、SSH/RDP 证书 TOFU |
| 防火墙联动 | Windows netsh、Linux iptables、macOS pfctl 自动放行/清理 |
| 系统服务 | Windows Service、Linux systemd、macOS launchd |
| 离线管理面 | Vue 3 SPA + Tailwind CSS v4 + Iconify 本地图标，零 CDN |

产品边界：本项目不是通用反向代理、VPN、内网穿透或流量审计平台；已实现的 HTTP/HTTPS 终止、按规则 WAF、ACME 与基础负载分发属于端口转发管理面的一部分，不扩展为通用七层网关；不实现鉴权中心、多租户、集群编排。任何新增能力必须先进入需求/设计文档并评审。

### 0.2 技术栈（唯一真源）

| 项 | 值 |
|---|---|
| 后端语言 | Go **1.27.5**；`go.mod` 是版本唯一真源 |
| 存储 | **bbolt** 嵌入式 KV；单文件、零外部依赖；禁止引入 SQLite/MySQL/PostgreSQL 驱动 |
| 后端组件 | `github.com/shibingli/ydx/*` 版本化模块；禁止本地 `replace`、复制源码或自建第二套 |
| ACME | `golang.org/x/crypto/acme` + `acme/autocert`；TLS-ALPN-01；禁止自研 ACME 客户端 |
| 前端 | **Vue 3 全家桶**（Vue Router、Pinia、VueUse、Vite、TypeScript）；Tailwind CSS **v4**；Iconify 本地图标；**100% 离线资产** |
| 构建 | 后端默认无 CGO；前端 `pnpm` + Vite 构建，`web/dist` 经 `go:embed` 嵌入二进制；运行期无 Node/CDN |
| 部署 | 静态单二进制；支持系统服务；无 shell 依赖 |
| 许可证 | Apache-2.0（见 `LICENSE`） |
| 规范真源 | 本文件 + `CLAUDE.md`；代码格式以 `gofmt`/`go vet`/ESLint/Prettier 为准 |

### 0.3 技术栈口径

以上技术栈为本项目唯一基线；不得引入其他前端框架、CSS 框架、图标运行时、数据库方言或 WebSocket 库。

### 0.4 文档基线

编码前按任务读取：

| 主题 | 文档 |
|---|---|
| 用户使用、配置、API | `README.md` |
| 代理契约 | `AGENTS.md`（本文件） |
| Claude 工作方式 | `CLAUDE.md` |
| 构建与发版 | `scripts/build.ps1`、`scripts/build.sh`、`.github/workflows/release.yml` |

## 1. 不可违反的边界

**AI/智能体交互**：

- 所有面向用户的对话、计划、说明、审查报告与提交说明一律使用中文；代码标识符、协议字段、命令与第三方 API 名称保持原文。
- 不得把 AI/智能体标识写入分支名、提交信息、PR、代码注释或文档。

**可以直接修改**：

- `cmd/`、`internal/`、`web/`（`web/dist/` 除外，见 §4.8）、`api/`、`scripts/`、`docs/`、`README.md`、构建脚本。

**必须先在上游修改**：

- `github.com/shibingli/ydx/*` 的任何缺陷或增强：先在 ydx 仓库修改、测试、打子目录标签、发布新版本，再在本项目升级依赖。禁止在本项目内 `replace` 或复制组件源码。

**禁止**：

- 修改 `LICENSE` 的授权条款正文；禁止手改 `web/dist` 构建产物。
- 硬编码密钥、密码、Token、证书、API Key。
- 引入运行时 CDN、Google Fonts、外部图标 API、外部遥测、远程 source map。
- 直接使用标准库 `encoding/json`、`encoding/base64`、`encoding/xml`、`regexp`；必须使用 `ydx/json`、`ydx/base64`、`ydx/xml`、`ydx/regexpx`。
- 使用 `fmt.Errorf`、标准库 `log`/`log/slog`、`fmt.Print*` 记录日志；使用 `ydx/errs` 与 `ydx/log`。
- 在非测试代码中 `panic`（仅允许在 recovery 内重新抛出）。
- 关闭/删除测试、弱化断言、用 `t.Skip` 让流水线通过。
- 在代码、日志、注释、前端状态或 URL 中输出完整 Token、密钥、口令、证书、用户敏感数据。
- 在请求路径无界创建 goroutine 或队列；所有并发必须有界且可退出。
- 使用 `github.com/gorilla/websocket` 或其他第三方 WebSocket 库；如未来需要实时通道，统一使用 `ydx/websocket`/`ydx/sse`。
- 前端运行时请求公网图标/字体/CDN/遥测；禁止 `eval`/`new Function`/内联脚本。

**需要人类批准**：

- 新增第三方依赖、破坏性 API、修改配置默认值、修改安全策略、修改数据模型、修改许可证。
- 新增对外网络监听默认值（例如把默认 `web.host` 从 `127.0.0.1` 改为 `0.0.0.0`）。
- 变更端口转发语义（例如增加七层解析、TLS 终止、连接复用、代理协议解析）。

## 2. 仓库结构（目标）

```text
cmd/go-port-forward/        # 唯一主入口：CLI、系统服务、优雅退出
internal/
  app/                      # 组合根：装配配置/日志/存储/转发/Web/GC 与生命周期
  config/                   # ydx/config 分层配置、默认值、校验、默认配置落盘
  logging/                  # ydx/log 初始化、滚动文件写入、默认日志器
  models/                   # 领域模型、枚举、校验、错误哨兵、ULID
  storage/                  # bbolt 持久化、schema 版本、快照字段清理
  forward/                  # 规则生命周期、TCP/UDP/HTTP(S) 转发器、TLS/ACME、连接/会话上限
  access/                   # 全局访问规则、GEO 前缀索引、可信代理解析
  remote/                   # 主机/分组、SSH/VNC/RDP、凭证加密、WebSocket 网关
  firewall/                 # 跨平台防火墙（无 shell 拼接、命令超时）
  wsl/                      # WSL2 能力探测、发行版/端口发现（Windows）
  web/                      # ydx/router 路由、中间件、API 处理器、SPA 托管
  svc/                      # 系统服务封装（kardianos/service）
  version/                  # 版本、构建时间、提交号
web/                        # Vue 3 SPA 源码 + go:embed 入口（package webui）
  src/
    api/                    # fetch 客户端、错误映射、超时/取消、request_id
    components/             # ui primitives/states/composites + domain
    features/               # dashboard/rules/diagnostics/wsl/settings
    i18n/                   # zh-CN / en-US 本地词表
    icons/                  # Iconify 本地子集注册表 + Icon.vue
    router/                 # Vue Router（history 模式、懒加载）
    stores/                 # Pinia 领域 store
    styles/                 # Tailwind v4 入口与语义 token
    layouts/                # AppShell
    composables/            # 主题、语言、轮询、剪贴板等
  scripts/                  # 图标子集化、离线资产校验
  dist/                     # Vite 构建产物（go:embed，不提交）
api/                        # OpenAPI 3.1 契约（与处理器同步）
scripts/                    # 构建/校验脚本
docs/                       # 用户截图与补充文档
testdata/                   # 合成测试数据；禁止真实用户数据
```

**模块规则**：

- 领域模块拥有自己的模型、错误、日志与测试；跨模块只通过显式接口或纯净数据交互。
- 禁止循环依赖；`internal/` 不得被外部模块导入。
- 可选能力（WSL、防火墙）缺失时必须降级运行，不得阻止核心启动。
- 主入口只做参数解析与生命周期编排，不承载业务逻辑。

## 3. 构建、测试与验证

**后端日常迭代/打包**：

```bash
gofmt -w .
go build ./...
go vet ./...
CGO_ENABLED=1 CC=clang go test -race ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./...
```

**前端日常迭代/打包**：

```bash
cd web
pnpm install --frozen-lockfile
pnpm run lint
pnpm run typecheck
pnpm run test:unit
pnpm run build
pnpm run verify:offline
```

**发布前完整验证**：

```bash
cd web && pnpm run build && pnpm run verify:offline && cd ..
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...
GOOS=linux GOARCH=arm CGO_ENABLED=0 go build ./...
GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build ./...
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./...
bash scripts/check-deps.sh
```

规则：

- 最多 3 轮「修复—验证」；未收敛则停止并输出诊断报告（现象、复现、日志、已尝试、怀疑点）。
- 修复缺陷前先补回归测试；保留失败证据。
- `-race` 必须执行；无 C 工具链时在报告中明确说明。
- 生成物必须可幂等重放；`web/dist` 只经构建产生，不得手改。
- 所有 `.ps1`/`.sh` 打包、校验、WASM 工具脚本统一放在 `scripts/`，PowerShell 与 Bash 双份；含中文 `.ps1` 必须 UTF-8 BOM，Bash 必须通过 `bash -n`。
- 远程 WASM 依赖更新/重编译/打包使用 `scripts/build-remote-wasm.ps1` 或 `scripts/build-remote-wasm.sh`，不得手改 `web/public/vendor`。
- 前端改动必须跑单元测试、类型检查、离线资产校验。

**Windows / PowerShell 7+**：

```powershell
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$PSDefaultParameterValues['*:Encoding'] = 'utf8NoBOM'
$env:GOWORK = 'off'
gofmt -w .
go build ./...
go vet ./...
$env:CGO_ENABLED='1'; $env:CC='clang'; go test -race ./...
$env:CGO_ENABLED='0'; $env:CC=$null; $env:GOOS='linux'; $env:GOARCH='amd64'; go build ./...
Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED,Env:CC -ErrorAction SilentlyContinue
```

- Windows 上的调试、运行、构建、测试与脚本一律使用 PowerShell 7.x（`pwsh.exe`），禁止 Git Bash/MSYS/Cygwin/WSL bash；脚本必须显式设置 UTF-8 并检查 `$LASTEXITCODE`。
- 含中文的 `.ps1` 使用 UTF-8 BOM；Go、Markdown、JSON、YAML、SQL、TS、Vue 使用 UTF-8 无 BOM。
- 父级 `go.work` 指向其它仓库时，所有 Go 命令前置 `$env:GOWORK='off'`；禁止提交 `go.work`。

## 4. 后端代码规范（与 ydx 对齐，强制）

### 4.1 ydx 模块引用

- **唯一真源**：`go.mod` / `go.sum`。所有 ydx 组件以 `github.com/shibingli/ydx/<module> vX.Y.Z` 版本化引用。
- **禁止**：本地 `replace`、复制组件源码、提交 `go.work`、修改 go module cache。
- **修改顺序**：ydx 缺陷/增强先在 ydx 仓库完成测试、打子目录标签并推送，再在本项目升级版本。
- **模块命名**：引用时使用正式包名（`errs`、`json`、`xml`、`base64`、`regexpx`、`log`、`router`、`config`、`gc`、`pool`、`buffpool`、`sysinfo` 等），禁止旧前缀 `errx.`、`jsonx.`、`b64x.`、`logx.`。

**ydx 组件映射（强制）**：

| 能力 | 模块 | 用途 | 禁止 |
|---|---|---|---|
| 日志 | `ydx/log` | 结构化日志、级别、字段、UTC JSON | 标准库 `log`/`log/slog`、zap/zerolog/logrus、`fmt.Print*` |
| JSON/XML/Base64 | `ydx/json`、`ydx/xml`、`ydx/base64` | API、存储、配置、导出编解码 | `encoding/json`、`encoding/xml`、`encoding/base64` |
| 正则 | `ydx/regexpx` | 主机名/规则名校验、日志扫描 | `regexp`、第三方正则引擎 |
| Web Router | `ydx/router` | 路由、分组、参数、JSON、SPA、下载 | 裸 `net/http.ServeMux`、第三方 router |
| 中间件 | `ydx/middleware` 及 `requestid`/`accesslog`/`recovery`/`compress`/`cors` | 请求 ID、访问日志、恢复、压缩、CORS | 自建同类中间件 |
| 配置 | `ydx/config` | 分层加载、环境变量、pflag 绑定 | 自建配置解析、隐式全局变量 |
| GC | `ydx/gc` | 空闲窗口 GC 调度、内存压力保护 | 自建 GC 调度器、请求路径 `runtime.GC` |
| 池化 | `ydx/pool`、`ydx/buffpool` | 有界任务池、UDP 包处理、字节缓冲 | 无界 goroutine/队列、跨请求持有池化对象 |
| 系统信息 | `ydx/sysinfo` | CPU/内存/上限探测 | 自建平台分支探测 |
| 错误 | `ydx/errs` | 哨兵错误、包装、详情 | `fmt.Errorf`、字符串匹配错误 |
| HTTP 客户端/反代 | `ydx/client` | HTTP/HTTPS 反向代理、SSE 流式转发、上游 TLS | 裸 `httputil.ReverseProxy`、自建第二套反代 |
| WAF | `ydx/waf` | SecLang 规则、阻断/检测模式、排除路径 | 自建 WAF、Coraza 引擎 |
| WebSocket | `ydx/websocket` | SSH/VNC 实时通道、有界消息、连接追踪 | gorilla/websocket、自建 WS 协议 |
| 国密 | `ydx/guomi` | 主机凭证、管理口令、ACME 私钥缓存 SM4-GCM 加密 | 自实现密码算法、MD5/SHA1 |

### 4.2 中英注释与日志规范（强制）

**适用范围**：Go 包文档、导出/非导出符号 doc、结构体字段、行内注释、TODO/FIXME；前端 TS/Vue/CSS 注释；配置、SQL 迁移、部署清单；日志、错误、CLI 输出、HTTP 用户可见消息。

- **单行/行末注释**：同一行，格式 `English | 中文`，英文在前、中文在后，分隔符固定 ` | `（两侧各一个半角空格）。
- **多行注释**：不使用 `|`；英文块在上、中文块在下，直接上下换行；整块必须两种语言都有。
- **格式红线**：`English|中文`、`English |中文`、`。| English` 均不合规；不得只写中文或只写英文。
- **导出符号**：所有导出类型、函数、方法、常量、变量必须有以符号名开头的 Go doc 注释；包必须有包文档，说明职责边界与「不做什么」。
- **结构体字段**：所有字段（含导出/非导出、领域模型、仓储行、请求/响应 DTO、配置）必须有字段注释；禁止裸字段。
- **方法内注释**：非平凡算法、业务规则、状态机、并发/锁、事务边界、重试/退避、权限判断、数据转换、边界条件与安全校验，必须用双语行内注释说明「为什么」。
- **HTTP 用户可见消息**：成功/校验/403/404/409/422/429/5xx 文案必须单行 `English | 中文`；状态码与稳定错误码保持 ASCII。
- **日志/CLI/错误**：日志文案、CLI 输出、错误哨兵必须单行 `English | 中文`；字段键名保持 ASCII `snake_case`。
- **前端**：TS/Vue 注释同样双语；CSS 注释 `/* English | 中文 */`；用户可见文案走 i18n 词表，不在组件里硬编码中英文。
- **配置/SQL**：YAML/TOML/环境示例注释单行 `# English | 中文`；SQL 注释 `-- English | 中文`。
- **生成文件**：必须带 `// Code generated by <tool>; DO NOT EDIT.`，禁止手改；生成物可幂等重放。
- **敏感信息**：注释、示例、测试夹具不得出现真实密钥、口令、Token、用户敏感数据。
- **TODO/FIXME**：必须写 Owner、关联 issue/CR 与双语说明；禁止无主 TODO。

示例：

```go
// NewManager builds the forwarding manager. | NewManager 构建转发管理器。
func NewManager(...) (*Manager, error) { ... }

// Manager owns the lifecycle of forwarding rules.
// It does not persist runtime statistics.
// Manager 拥有转发规则的生命周期。
// 它不持久化运行期统计。
type Manager struct {
    // store persists rules. | store 持久化规则。
    store storage.Store
}

timeout := 30 * time.Second // dial timeout | 拨号超时

logger.Info("forwarding rule started | 转发规则已启动",
    log.Str("rule_id", rule.ID),
    log.Str("listen", listenAddr),
)

var ErrRuleNotFound = errs.New("forwarding rule not found | 转发规则不存在")
```

### 4.3 错误处理

- **哨兵错误**：包级 `var ErrX = errs.New("english | 中文")`；文案中英同步。
- **包装**：附加细节用 `errs.Detail(ErrX, format, args...)`；保留底层错误用 `errs.Wrap(err, ErrX)` / `errs.WrapDetail(...)`；禁止 `fmt.Errorf`。
- **判定**：只用 `errors.Is` / `errors.As`，禁止字符串匹配判断错误类型。
- **禁止直接 `panic`**：唯一例外是 `recover()` 块中的 `panic(rec)` 重新抛出。
- **自检**：`grep -rn 'fmt\.Errorf' --include=*.go .` 与直接 `panic(` 必须无命中（测试与 recover 重抛除外）。
- **错误码**：对外错误使用稳定 ASCII 错误码（`invalid_argument`、`not_found`、`conflict`、`not_supported`、`unauthorized`、`internal`、`unavailable`），错误文案双语；错误码常量集中在 `internal/web`。

### 4.4 日志

- 统一使用 `github.com/shibingli/ydx/log`（包名 `log`）；禁止标准库 `log`/`log/slog`、zap/zerolog/logrus 与 `fmt.Print*`。
- 结构化字段至少包含 `request_id`（可用时）；转发场景追加 `rule_id`、`protocol`、`listen`、`target`。
- 日志文案遵循 `English | 中文`；字段键名 ASCII `snake_case`。
- 敏感字段必须脱敏：口令、Token、密钥、Basic Auth 头、完整请求体。访问日志不得记录查询串中的敏感参数。
- 日志级别：`debug` 仅开发/排障；`info` 关键业务事件；`warn` 可恢复异常/降级；`error` 需人工关注；`fatal` 禁止在业务层使用。
- 日志输出 JSON、UTC 时间；文件滚动由 `lumberjack` 作为 `io.Writer` 提供，不得另建日志框架。

### 4.5 编解码与正则

- JSON 只用 `ydx/json`，XML 只用 `ydx/xml`，Base64 只用 `ydx/base64`；禁止直接导入 `encoding/json`、`encoding/json/v2`、`encoding/json/jsontext`、`encoding/base64`、`encoding/xml`。
- 正则统一 `ydx/regexpx`；禁止 `regexp`、`regexp2` 或其它正则引擎。回溯模式必须保留强制超时（默认 100ms），不得关闭。
- 自检：

```bash
grep -rnE '"encoding/(json|json/v2|json/jsontext|base64|xml)"' --include=*.go .
grep -rnE '^\s*"(regexp|github\.com/dlclark/regexp2)"\s*$' --include=*.go .
```

两条命令必须无输出（ydx 包装层内部除外）。

### 4.6 代码组织与并发

- 一个文件一个职责；文件超过约 600 行或承担两类职责即拆分；导入分组为「标准库 / 第三方 / 本项目」。
- `gofmt` / `go vet ./...` 必须零告警；新增导出符号必须有 doc 注释。
- 热路径（请求处理、序列化、日志、转发拷贝）禁止反射与每请求 `fmt.Sprintf`；反射仅限启动期装配与请求绑定。
- 共享状态必须显式加锁或使用原子操作/`sync.Pool`；每个 goroutine 必须能回答「何时退出」；禁止无界 goroutine；并发路径必须 `-race` 通过。
- 外部输入必须限长（请求体 `MaxBytesReader`）并设置读写超时；客户端地址/限流/审计必须使用受信代理配置，不得无条件信任 `X-Forwarded-For`。
- 默认无 CGO：源码不得出现 `import "C"`；交叉编译 `CGO_ENABLED=0` 必须通过。
- 接口优先小接口、组合；构造函数 `NewX`；错误 `ErrX`；禁止包级可变全局状态；禁止 `init()` 承载业务逻辑。
- 命名：Go 包小写无下划线、文件名 `snake_case.go`、导出 `CamelCase`；Vue 组件 `PascalCase.vue`、composable `useXxx.ts`、store `useXxxStore.ts`；API JSON `snake_case`、错误码 `lower_snake_case`；规则 ID 统一 ULID。

### 4.7 测试

- TDD：先写失败测试，再实现；缺陷修复必须先补回归测试。
- 表驱动优先；测试文件与被测文件同名 `_test.go`；并发逻辑必须 `-race`。
- 禁止删除测试、弱化断言、`t.Skip` 让流水线变绿；跳过必须有明确原因并写入报告。
- 关键边界必须有守卫测试：监听/目标地址校验、端口冲突、TCP 半关闭、UDP 会话超时、连接上限、请求体限长、认证失败、错误映射。
- 集成测试使用进程内临时端口与临时目录；禁止依赖外网；测试数据必须合成。
- 契约测试覆盖 API 响应信封、错误码、字段命名与 OpenAPI；breaking change 阻断合并。
- 前端测试：Vitest + Vue Test Utils；关键 composable/格式化/错误映射必须有单元测试；Playwright 离线 E2E 作为发版门禁。

### 4.8 版本与资产

- 版本真源：根 `go.mod`、`go.sum`、`web/package.json`、`web/pnpm-lock.yaml`；禁止在模板或常量中手抄版本号。
- 变更 `go.mod` / `go.sum` 后必须运行 `go mod tidy`；提交必须包含同步产物。
- 前端依赖变更必须更新 `pnpm-lock.yaml`，运行 `pnpm run build` 与 `pnpm run verify:offline`；禁止手改 `web/dist`。
- 图标子集由 `web/scripts/build-icons.mjs` 生成到 `web/src/icons/generated.json`；禁止手改生成文件。
- 生产禁止 source map；`verify:offline` 拒绝外部 URL、远程图标/字体/CDN/遥测与 source map。

### 4.9 安全基线

- 默认只监听 `127.0.0.1:8080`；绑定非回环地址时必须在日志与 UI 中提示风险。
- Basic Auth 为可选能力；用户名非空时密码必须非空；比较使用常量时间；认证失败统一文案，不泄露账号状态。
- 管理面必须校验 `Host`、`Origin` 与 `Sec-Fetch-Site`，默认只接受回环、本机接口、绑定主机与 `web.allowed_hosts`；`/healthz`、`/readyz` 豁免 Host 校验。反向代理必须保留原始 Host 并配置允许域名；私钥只能经 HTTPS 或回环提交。
- 安全响应头：CSP（`default-src 'self'`，无 `unsafe-inline`/`unsafe-eval`）、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`、`Permissions-Policy`、`frame-ancestors 'none'`。唯一例外：`/hosts/{id}/ssh`、`/hosts/{id}/vnc`、`/hosts/{id}/rdp` 因 xterm.js/远程桌面画布设置动态样式，允许 `style-src-elem/style-src-attr 'unsafe-inline'`；远程桌面页面额外允许 `script-src 'wasm-unsafe-eval'` 以运行本地 WASM，仍无 `unsafe-inline`/`unsafe-eval`，禁止借此放宽其它页面。
- API 请求体默认上限 1 MiB；JSON 解码拒绝未知字段与多对象；错误响应不泄露内部堆栈。
- ACME 只允许 HTTPS 规则；域名必须是明确 DNS 名称（不接受通配符或 IP）；默认 Let's Encrypt 生产目录，测试用 staging；TLS-ALPN-01 要求 443 端口与 DNS 可达。
- WSL 是可选能力：非 Windows、未安装/未启用 WSL2 或无发行版时，前端必须隐藏导入入口，后端 `/wsl/distros`、`/wsl/ports`、`/wsl/import` 返回 501 `not_supported`；不得影响核心转发、管理面启动与其它功能。
- 所有涉密数据落盘前必须使用 `ydx/guomi` SM4-GCM 加密：远程主机凭证、管理面 Basic Auth 口令（`web.password_enc`）、ACME 账户与证书私钥缓存。密钥文件 0600/NTFS ACL、不得入库明文；API 只返回 `has_password`/`has_private_key`，绝不返回密文/明文。
- 明文 `web.password` 仅作为首次启动迁移输入：加载时必须加密为 `web.password_enc` 并清除配置文件明文；无法完成迁移时失败启动。ACME 缓存不得以 PEM 明文落盘。
- SSH 主机密钥采用 TOFU：首次保存 SHA-256 指纹，后续不匹配失败关闭；不得使用 `ssh.InsecureIgnoreHostKey` 作为默认。
- SSH/VNC 实时通道统一 `ydx/websocket`；所有消息有长度上限，连接登记并可优雅关闭。
- 临时证书替换仅驻留内存，不写数据库、不写日志、不返回前端；私钥只能通过 HTTPS 或本机管理面提交；重启即失效。
- 防火墙命令不得通过 shell 拼接；规则名使用规则 ID 派生；外部命令必须带超时。
- WSL 发行版名必须校验；外部命令输出视为不可信数据，解析失败时失败关闭。
- 不在前端 localStorage 存敏感数据；主题/语言/布局偏好可存本地；Token 不进入 URL、日志或错误消息。
- 文件上传当前不支持；若新增，必须服务端 MIME 嗅探 + 白名单 + 大小限制。

### 4.10 配置与环境

- 配置统一使用 `ydx/config`；优先级：**环境变量 > 配置文件 > 默认值**。环境变量前缀固定 `GPF_`，下划线映射多级嵌套（`GPF_WEB_PORT` → `web.port`）。
- 命令行当前提供 `--config`、`--service`、`--version`；如果后续增加逐键 flag，必须遵循 **命令行 > 环境变量 > 配置文件 > 默认值**，并与 `--config` 在同一个 FlagSet 解析。
- `--config` 是 loader 指令，不是配置键；命令 flag 与配置 flag 必须在同一 FlagSet 只解析一次。
- 默认配置必须安全：生产不得有默认口令、默认密钥、默认开放 CORS；密钥只允许来自环境变量或本地忽略文件。
- 配置变更必须同步默认配置示例、README 与配置测试；破坏性默认值变更需人类批准。
- 可选依赖缺失时降级并告警，不得阻塞核心启动。

### 4.11 枚举、状态与操作常量（强制）

- **适用对象**：协议（`tcp`/`udp`/`both`）、规则状态（`active`/`inactive`/`error`）、错误码、API 路径、HTTP 头、Content-Type、防火墙协议、日志事件名。
- **具名常量**：必须定义在归属包（`internal/models`、`internal/web`、`internal/firewall`），跨包一律引用常量。
- **禁止字面量**：禁止在比较、`switch case`、复合字面量字段、赋值、映射键与路由注册中直接写枚举字符串；测试夹具与 JSON 标签除外。
- **类型化**：状态与枚举优先 `type XStatus string` + `const (...)`；序列化/数据库列值保持不变。
- **守卫**：`go test ./internal/quality -run TestNoHardcodedEnumLiterals` 必须通过（如引入守卫包）。

### 4.12 高性能与内存

- **以测量为准**：性能优化必须先有基准/pprof 或线上指标证据；禁止无数据微优化。
- **热路径红线**：转发拷贝、序列化、日志、路由匹配禁止反射、禁止每请求 `fmt.Sprintf`、禁止无界分配与无界 goroutine；必须使用 `context` 超时/取消。
- **零拷贝与复用**：优先 `AppendXxx`/调用方缓冲/`ydx/buffpool`/`sync.Pool`；预分配 slice/map 容量；避免 `string`↔`[]byte` 往返；池化对象必须归还且不得跨请求持有。
- **连接与会话**：TCP 每规则连接数有上限；UDP 每规则会话数有上限并支持空闲淘汰；超限时拒绝/丢弃并计数。
- **并发**：有界 worker pool、有界队列、背压与超时；每个 goroutine 必须有退出路径；禁止在请求路径无界 `go func()`。
- **健康检查**：群组后端探测必须异步执行，进入 `ydx/pool` 等有界池；探测失败必须指数退避并可在规则停止时取消；不得阻塞 TCP accept、UDP 读循环或 HTTP 请求主路径。
- **基准**：模块/端到端基准放同包 `*_bench_test.go`；PR 记录命令、CPU、`B/op`、`allocs/op` 与对比数据。

### 4.13 运行时与可观测性

- **GC 观测**：性能/内存判断使用 `runtime/metrics`；禁止在热路径调用 `runtime.ReadMemStats`（STW）；禁止在请求路径调用 `runtime.GC` / `debug.FreeOSMemory`。
- **GC 调参**：`GOGC`/`GOMEMLIMIT` 只允许在启动配置/部署层设置；不得由业务代码动态改写。
- **健康检查**：`/healthz` 只表示进程存活；`/readyz` 必须检查存储可用与迁移版本，可选依赖缺失降级并告警。
- **指标**：请求量、错误率、延迟分位、队列深度、连接数、GC/堆必须可观测；标签禁止高基数用户输入。
- **日志**：按 §4.4；访问日志不得记录 Basic Auth 头与请求体。

### 4.14 优雅退出、服务化与交付

- **关停顺序**：停止接入 → 等待在途请求排空 → 关闭长连接 → 停止后台 worker/定时器 → 关闭存储/日志。任何入口不得 `os.Exit`/`log.Fatal` 跳过清理。
- **超时**：全局只允许一个 shutdown timeout；超时记录错误但继续执行后续清理；关闭错误用 `errors.Join` 聚合。
- **长连接**：TCP/UDP 转发器必须登记并监听关闭信号；禁止只等对端断开导致排空拖到超时。
- **服务化**：安装/卸载/运行必须经统一 CLI/服务管理入口；禁止手写 systemd/注册表/init 脚本或 fork/daemonize 自建后台。
- **镜像/交付**：产物为 `CGO_ENABLED=0` 静态二进制，前端资产 `go:embed`；同一交付物只允许一个构建入口。

### 4.15 OpenAPI 与 HTTP 契约

- 对外 HTTP 处理器必须同步维护 `api/openapi.yaml`；请求/响应使用命名结构体，禁止匿名 `map[string]any` 作为契约。
- API 路径统一 `/api/v1`；资源名复数、kebab/lower；JSON 字段 `snake_case`；错误码稳定 ASCII `lower_snake_case`；`request_id` 透传。
- 主要资源：`/rules`、`/rules/{id}/toggle`、`/rules/{id}/tls`、`/access/rules`、`/access/status`、`/host-groups`、`/hosts`、`/hosts/{id}/ssh`、`/hosts/{id}/vnc`、`/hosts/{id}/rdp`、`/diagnostics`、`/wsl/*`、`/meta`、`/healthz`、`/readyz`。
- 响应信封：`success`、`code`、`message`、`data`、`request_id`、`retryable`；错误时 `data` 省略。
- 分页：当前规则列表规模小，允许全量返回；超过 1000 条时必须引入游标分页。
- 版本：N/N-1 兼容；`/api` 作为 `/api/v1` 的兼容别名保留一个发布周期，弃用需在 README 标注。
- 安全：CORS 默认关闭（同源 SPA）；请求体限长；所有写接口服务端校验。

## 5. 存储规范（bbolt）

- **唯一存储**：bbolt 嵌入式 KV；单文件；禁止引入外部数据库或第二套持久化。
- **Bucket**：`rules`（规则 JSON）、`access_rules`（访问规则 JSON）、`meta`（`schema_version`、`created_at`）。
- **写入**：所有写入在单个 bbolt 事务内完成；保存前清理运行期字段（状态、错误、统计）。
- **读取**：列表按 `created_at` 排序；转发规则/主机等非安全关键记录的损坏不得导致整个列表失败，必须记录错误并跳过（同时计入诊断）。
- **访问规则**：访问规则是安全边界，任何一条损坏都必须失败关闭（拒绝加载并返回 `storage_corrupt`），绝不可静默跳过；不得在损坏状态下按默认动作放行。
- **备份**：支持直接复制数据库文件；运行中备份必须使用 bbolt `Tx.WriteTo` 或停写快照。
- **迁移**：schema 版本单调递增；迁移必须幂等、可重放；失败保留现场并停止。
- **禁止**：在 bbolt 中存储主密钥、明文口令/私钥、Token 或未加密的用户敏感数据；远程主机凭证只允许以 SM4-GCM 密文存储。禁止把运行期统计写回数据库。

## 6. 前端规范（Vue 3 + Tailwind CSS v4 + Iconify 离线）

### 6.1 技术栈与目录

| 项 | 要求 |
|---|---|
| 框架 | Vue 3.x，Composition API，`<script setup lang="ts">`；禁止 Options API |
| 路由 | Vue Router 4.x；history 模式；路由级懒加载 |
| 状态 | Pinia；按领域拆 store；服务端状态通过 API 客户端 + composable 获取 |
| 工具 | VueUse、TypeScript（strict）、Vite、ESLint、Prettier |
| CSS | Tailwind CSS v4.x；**CSS-first `@theme` 是唯一 token 真源**；禁止 `tailwind.config.js` 重复主题/CSS-in-JS/第二套 CSS 框架 |
| 组件 | 分层 `primitives/states/composites/domain`；常用控件必须封装状态；禁止裸控件/自写状态/自写分页 |
| 图标 | Iconify：`@iconify/vue` + 本地 `@iconify-json/lucide`；构建期子集化；禁止运行时远程图标 API |
| 远程终端 | `@xterm/xterm` + `@xterm/addon-fit`（本地依赖）；VNC 使用 vnc-rs WASM（本地依赖）；禁止运行时 CDN |
| i18n | `vue-i18n`；本地 `zh-CN`/`en-US` 词表；默认 `zh-CN`；语言持久化 |
| 测试 | Vitest、Vue Test Utils；Playwright 离线 E2E（发版门禁） |
| 包管理 | `pnpm`，Node 24 LTS（仅构建期）；`pnpm-lock.yaml` 提交 |

### 6.2 Tailwind CSS v4 CSS-first（强制）

- 唯一入口 `web/src/styles/tailwind.css`：`@import "tailwindcss";`、`@source "../**/*.{vue,ts}";`、`@theme { ... }`。
- Token 只在 `@theme` 定义（`--color-*`/`--font-*`/`--radius-*`/`--shadow-*` 等）；暗色只覆盖同名 CSS 变量；禁止 `tailwind.config.js` 重复颜色/主题。
- 组件只用语义工具类（`bg-surface`、`text-foreground`、`border-border`、`text-danger`）；禁止裸 `#hex`/`rgb()`/`hsl()`、CSS-in-JS、第二套 CSS 框架。
- 动态类名必须用完整类名映射，禁止 `bg-${color}`；复杂组合可 `@layer components`，但必须基于 token。
- 暗色/亮色两套完整；`data-theme=light|dark|system`；切换无闪烁、持久化、尊重 `prefers-color-scheme`。
- 响应式：1366×768 至 4K、100%–200% 缩放无横向滚动；移动端关键任务可用；触控目标 ≥44px。

### 6.3 100% 离线红线

- 运行期禁止访问公网 CDN、Google Fonts、外部图标 API、外部遥测、远程 source map、远程图片。
- `web/dist` 是唯一产物；`go:embed` 嵌入二进制；禁止从磁盘外部目录加载前端。
- 图标只允许本地 `@iconify-json/lucide` 数据；禁止 `https://api.iconify.design` 等运行时请求。
- 字体只允许系统字体栈或本地 WOFF2；禁止 Google Fonts/字体 CDN。
- 生产禁止 source map；`pnpm run verify:offline` 必须扫描 `web/dist`，拒绝外部 URL、远程图标/字体/CDN/遥测与 `.map` 文件。
- CSP：`default-src 'self'`；`script-src 'self'`；`style-src 'self'`；`connect-src 'self'`；`img-src 'self' data: blob:`；`font-src 'self'`；`object-src 'none'`；`frame-ancestors 'none'`；`base-uri 'none'`。
- 禁止 `eval`/`new Function`/内联 `<script>`/`onclick=`；Vue 使用 runtime-only 构建。

### 6.4 Iconify 离线图标系统

- 只使用本地安装的 `@iconify-json/lucide`；在 `src/icons/registry.ts` 显式注册所需图标；`Icon.vue` 从本地数据渲染。
- 图标命名使用集合前缀（如 `lucide:play`）；业务组件禁止直接 import 图标 JSON。
- 图标组件必须支持 `size`、`color`（继承 currentColor）、`aria-label`/`aria-hidden`、`title`；装饰性图标 `aria-hidden=true`。
- 图标子集化：`pnpm run icons:build` 扫描源码中的 `lucide:*` 并生成 `src/icons/generated.json`；`pnpm run icons:verify` 校验所有使用图标存在且无远程请求。

### 6.5 Vue 3 架构约定

- 页面/功能按 `features/<domain>/` 组织：`views/`、`components/`、`composables/`、`api.ts`、`types.ts`、`routes.ts`。
- 组件必须 `defineProps`/`defineEmits` 类型化；禁止 `any`；`v-model` 显式。
- 业务逻辑放 composable/store/service；组件只做展示与交互编排；禁止在模板写复杂表达式/请求。
- 路由守卫只做体验与预检；服务端仍必须校验；未授权路由跳转 403/404。
- 数据请求统一 `api/client.ts`：注入 `request_id`、超时、取消、错误映射；组件禁止裸 `fetch`。
- 表单校验以后端错误码为源；提交中禁用重复提交；成功后按服务端返回刷新/关闭。
- 列表统一空态/加载/错误/无权限四态；长列表虚拟滚动。
- 禁止 `v-html` 渲染不可信内容；禁止 `eval`。
- 状态管理：UI 状态与领域 store 分离；切换语言/主题不得丢失未提交表单。

### 6.6 组件、表单与交互

- 统一设计系统 `components/ui`：Button、Input、Select、Switch、Textarea、Dialog、Drawer、Badge、Table、EmptyState、Skeleton、ErrorState、ConfirmDialog、Toast。
- 所有组件必须具备 default/hover/focus/active/disabled/loading/error 状态；键盘可操作；焦点可见；ARIA 正确；暗色可读。
- 表单字段四件套：label、control、hint、error；`for`/`id` 配对；每个输入有 `name`；错误用 `aria-describedby` 关联。
- 危险操作二次确认；确认文案说明对象与后果；确认按钮使用危险语义；禁止 `window.alert/confirm/prompt`。
- 表格：列配置；排序/筛选；行操作不超过一个高频按钮，其余进「更多」；空态保留表头与工具栏。
- 移动端：关键任务可用；抽屉/对话框全屏或底部；触控目标 ≥44px；键盘不遮挡输入。
- 可访问性：WCAG 2.2 AA；键盘/焦点/ARIA/对比度/200% 缩放/减少动效；Toast `aria-live`；对话框焦点陷阱与恢复。

### 6.7 i18n、文案与可访问性

- 词表放 `src/i18n/locales/zh-CN.ts`、`en-US.ts`；key 使用英文 `snake_case`；禁止中文 key、含空格 key、`English | 中文` 拼接 key。
- 值只允许目标语言单语；技术缩写/专有名词（TCP、UDP、WSL2、API）可保留。
- 所有用户可见文案必须走 `t()`；日期/时间/数字用 `Intl`；页面语言单显；`<html lang>` 同步。
- 错误文案必须可操作：说明发生了什么、下一步；不得泄露账号/内部堆栈。
- 可访问性测试：axe 零严重/关键；键盘走查；明暗对比度；200% 缩放。

### 6.8 前端安全

- 认证：Basic Auth 由浏览器原生处理；禁止把口令写入 localStorage/日志/URL。
- XSS：默认转义；禁止 `v-html`；禁止内联事件处理器。
- CSP：按 §6.3；无 `unsafe-inline`/`unsafe-eval`。
- 敏感数据：不在前端日志/控制台/错误上报中输出口令、Token、用户数据；不接入外部遥测。
- 依赖：`pnpm audit`/SBOM/许可证检查；锁定版本；禁止来源不明的包。

### 6.9 构建、嵌入与离线包

- `pnpm run build`：生成 `web/dist`；所有资源本地；`base` 为 `/`。
- `web/embed.go`：`//go:embed all:dist`；`internal/web` 通过 `ydx/afs` + `ydx/router.SPAFS` 托管；SPA 非 API 路由回退 `index.html`。
- 缓存：`index.html` no-cache；带 hash 的静态资源 `immutable` 长缓存；API 响应 `no-store`。
- 离线包：二进制、默认配置、LICENSE、校验和；安装不访问互联网。

## 7. AI/Agent 相关

本项目当前不包含 AI/Agent 能力。禁止在代码、界面、文档中引入未实现的 AI 功能或宣传。若未来引入，必须单独走需求、安全、数据合规评审。

## 8. 变更、提交与 PR（强制）

### 8.1 分支

- 分支：`feat/<scope>`、`fix/<scope>`、`chore/<scope>`、`docs/<scope>`、`refactor/<scope>`；不直接提交默认分支。
- 禁止使用 AI 工具名、模型名作为分支名或 scope。

### 8.2 提交信息

- 中文 Conventional Commits，格式 `<类型>(<范围>): <中文简述>`。
- 类型限：`feat/fix/refactor/perf/test/docs/chore/build/ci/style`。
- 范围：受影响的包名或领域（如 `forward`、`web`、`config`、`ui`、`build`）。
- 简述：中文，动词开头，不超过 50 字，句末不加句号。
- 提交正文说明：为什么改、影响面、验证方式；缺陷修复必须附复现与回归测试。
- 提交信息末尾署名固定为：

```text
Co-Authored-By: Eric Shi <shibingli@sina.com>
```

- 自动化流程提交前设置作者身份：

```bash
git -c user.name="Eric Shi" -c user.email="shibingli@sina.com" commit ...
```

- **禁止**在提交信息、作者、共同作者、脚注、PR 描述中出现 Claude、ChatGPT、Anthropic、AI 助手、模型名等任何 AI 标识。
- 示例：

```text
fix(forward): 修正 UDP 会话并发关闭竞态

- 在会话创建与停止之间复用同一把生命周期锁
- 补充 -race 回归测试

Co-Authored-By: Eric Shi <shibingli@sina.com>
```

### 8.3 PR

- PR 描述末尾固定添加：

```text
Co-Authored-By: Eric Shi <shibingli@sina.com>
```

- PR 必须包含：目的、影响范围、测试证据（命令与真实结果）、风险与回滚、关联 issue/文档。
- 不提交生成物/密钥/大文件；不修改 `LICENSE` 版权行。
- 文档：新增功能必须更新 README、API 契约、配置示例与 i18n/帮助文案。

## 9. 代理工作流

1. 先读 `AGENTS.md`、`CLAUDE.md` 与本次相关代码/文档。
2. 明确变更属于哪个模块、是否涉及 ydx/配置/存储/安全/前端离线资产。
3. 先写/补测试（TDD），再实现；计划不超过 10 步。
4. 运行 §3 验证；最多 3 轮；未收敛输出诊断报告。
5. 更新文档、OpenAPI、配置示例、i18n 与变更记录。
6. 提交/PR；附证据与回滚方案。
7. 不确定时停止并提问，不要猜测高风险设计。

## 10. 禁止清单（速查）

- ❌ 修改 `LICENSE` 条款、手改 `web/dist`。
- ❌ 本地 `replace` ydx、复制 ydx 源码、提交 `go.work`。
- ❌ 硬编码密钥、Token、密码；把口令写入日志/前端存储。
- ❌ CDN、外部字体、外部图标 API、外部遥测、远程 source map。
- ❌ `fmt.Errorf`、标准库 `log`/`log/slog`、`regexp`、`encoding/json`/`base64`/`xml`。
- ❌ 数据库外键/级联/触发器/GORM 关系约束（本项目无 SQL 数据库，仍不引入）。
- ❌ 无界 goroutine/队列、请求路径 `runtime.GC`、热路径 `runtime.ReadMemStats`。
- ❌ 删除测试、弱化断言、跳过验证。
- ❌ 使用 `github.com/gorilla/websocket` 或其他非 ydx WebSocket 库。
- ❌ 在日志/注释/提交/前端状态/URL 中输出敏感数据。
- ❌ 端口转发器无连接/会话上限。
- ❌ 前端运行时请求公网图标/字体/CDN/遥测。
- ❌ 在提交信息或 PR 中出现任何 AI 标识。

## 11. 参考文档索引

| 主题 | 文档 |
|---|---|
| 用户使用/配置/API | `README.md` |
| 需求/设计/验证文档 | `docs/文档总览.md` 及各目录索引 |
| 代理工作方式 | `CLAUDE.md` |
| API 契约 | `api/openapi.yaml` |
| 构建发版 | `scripts/build.ps1`、`scripts/build.sh`、`.github/workflows/release.yml` |

---

_本文件与 `CLAUDE.md` 配套；如有冲突，以更严格的安全/合规要求为准。_