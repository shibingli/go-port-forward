# CLAUDE.md — Go Port Forward

Claude Code 在本仓库工作时的补充约定。**先读 `AGENTS.md`（代理契约）与 `README.md` 的相关章节；本文件只补充 Claude 特定的工作方式，不替代 `AGENTS.md`。冲突时以更严格的安全/合规要求为准。**

## 1. 项目一句话

Go Port Forward 是轻量级跨平台 **TCP / UDP / Both / HTTP / HTTPS** 端口转发网关，内置 Vue 3 + Tailwind CSS v4 + Iconify 离线管理面，单二进制、零外部运行时、规则持久化、运行诊断、WSL2 端口导入、按规则 WAF、全局访问控制、ACME 自动证书、多后端群组负载均衡与异步健康检查、HTTP 条件路由、远程主机控制（SSH/VNC/RDP）与跨平台防火墙联动。

| 项 | 值 |
|---|---|
| Go | **1.27.5**（`go.mod` 为唯一真源） |
| 存储 | **bbolt** 嵌入式 KV（单文件） |
| 后端组件 | `github.com/shibingli/ydx/*` 版本化模块；禁止本地 `replace`/复制源码 |
| ACME | `golang.org/x/crypto/acme` + `acme/autocert`；TLS-ALPN-01；临时证书仅内存替换 |
| 远程主机 | `ydx/websocket` + `golang.org/x/crypto/ssh` + 本地 xterm.js、IronRDP WASM 与 vnc-rs WASM；凭证 `ydx/guomi` SM4-GCM |
| 前端 | **Vue 3 全家桶**（Vue Router、Pinia、VueUse、Vite、TypeScript）+ **Tailwind CSS v4** + **Iconify 本地图标**；**100% 离线资产** |
| 构建 | 后端无 CGO；前端 `pnpm` + Vite，`web/dist` 经 `go:embed` 嵌入二进制；运行期无 Node/CDN |
| 许可证 | Apache-2.0；根目录 `LICENSE` |
| 规范真源 | `AGENTS.md` + 本文件；冲突取更严格者 |

## 2. 开始前

1. 读 `AGENTS.md`，再读本次相关代码与 README。
2. 明确变更属于哪个领域模块：`app`、`config`、`logging`、`models`、`storage`、`forward`、`firewall`、`wsl`、`web`、`svc`、`version`、`web`（前端）。
3. 确认边界：是否涉及 ydx？是否涉及配置默认值/存储 schema/API/安全/前端离线资产？
4. 不确定时先提问；不要猜测高风险设计（监听地址默认值、认证、防火墙、数据删除、并发上限）。
5. **所有 AI/智能体交互全部使用中文**；代码标识符、协议字段、命令保持原文。

## 3. 工作方式

- **小步**：先读代码与测试，再写计划；计划不超过 10 步。
- **TDD**：先写失败测试，再实现；修复缺陷前补回归测试。
- **验证**：每轮修改后运行第 4 节命令；最多 3 轮，未收敛则输出诊断报告（现象、复现、日志、已尝试、怀疑点）。
- **文档**：新增/修改功能必须同步 README、API 契约、配置示例、i18n 与截图。
- **不越界**：不修改 `LICENSE` 条款、不手改 `web/dist`；不引入 CDN/外部字体/外部图标/外部遥测。
- **终端**：Windows 上的调试、运行、构建、测试与脚本一律使用 PowerShell 7.x（`pwsh.exe`），禁止 `cmd.exe`、Git Bash/MSYS/Cygwin/WSL bash；脚本必须显式设置 UTF-8，文本读写显式 `utf8`/`utf8NoBOM`，并做中文往返校验；Linux/远程使用 bash；含中文 `.ps1` 用 UTF-8 BOM；Go/Markdown/JSON/YAML/TS/Vue 用 UTF-8 无 BOM；父级 `go.work` 存在时前置 `$env:GOWORK='off'`。
- **脚本位置**：所有 `.ps1`/`.sh` 打包、校验、WASM 工具脚本统一放在 `scripts/`，且必须同时提供 PowerShell 与 Bash 版本；禁止在仓库根目录新增脚本。发布入口为 `scripts/build.ps1` / `scripts/build.sh`。

## 4. 验证命令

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
```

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

- 每条原生命令后检查 `$LASTEXITCODE`；失败立即停止，不得用 `cmd /c` 或 `bash -c` 绕过终端约定。
- 前端改动必须跑单元测试、类型检查与离线资产校验。

## 5. 技术约束速查

- Go 1.27.5+；ydx 版本化模块；禁止本地 `replace`/复制源码。
- **禁硬编码字符串**：路由、Header、Content-Type、状态/协议/错误码/配置键必须常量引用；前端 API 路径与状态同样集中常量；可见文案走 i18n。豁免 JSON 标签、日志/错误双语文案、第三方协议字段。
- 编解码/正则/日志/错误：`ydx/json`、`ydx/xml`、`ydx/base64`、`ydx/regexpx`、`ydx/log`、`ydx/errs`；禁止标准库 `encoding/json`/`base64`/`xml`、`regexp`、`log`、`fmt.Errorf`。
- 路由/SPA/JSON：`ydx/router`；禁止裸 `net/http.ServeMux`、`html/template`。
- HTTP/HTTPS 反代：`ydx/client`（Host 池、`Handler`、SSE、WebSocket 原样桥接、头净化/MIME）；WAF：`ydx/waf`；访问控制：`ydx/regexpx` + 本地 GEO JSON。
- ACME：`golang.org/x/crypto/acme/autocert`；HTTPS 规则可无静态证书；签发前自签名回退；临时证书 `PUT/DELETE /rules/{id}/tls` 只驻留内存。
- 远程主机：SSH/VNC/RDP WebSocket 必须用 `ydx/websocket`；SSH 主机密钥与 RDP 证书 TOFU；凭证 SM4-GCM 加密、API 不返回密文；VNC 使用 vnc-rs WASM，RDP 使用 IronRDP WASM + RDCleanPath，不做服务端桌面渲染。
- 配置：`ydx/config`；环境变量前缀 `GPF_`；优先级 命令行 > 环境变量 > 配置文件 > 默认值。
- GC：`ydx/gc`；禁止自建 GC 调度器与请求路径 `runtime.GC`。
- 池化：`ydx/pool`（UDP 包处理）、`ydx/buffpool`（拷贝缓冲）；TCP 连接使用有界信号量；禁止无界 goroutine/队列。
- 存储：bbolt；`ydx/json` 编解码；保存前清理运行期字段；schema 版本迁移幂等。
- 安全：默认 `127.0.0.1`；Basic Auth 常量时间比较；CSP 无 `unsafe-inline`/`unsafe-eval`（终端/VNC/RDP 页面仅允许 style-src-elem/attr `unsafe-inline` 与 `wasm-unsafe-eval` 以支持 xterm.js 和本地 WASM，脚本仍严格）；请求体 1 MiB；外部命令带超时；防火墙规则名使用规则 ID；ACME 仅 HTTPS 且域名非通配/IP；临时私钥不落库/日志。
- API：`/api/v1`；响应信封 `success/code/message/data/request_id/retryable`；错误码稳定 ASCII；`/api` 兼容别名保留一个发布周期。
- 前端：Vue 3 + Vue Router + Pinia + VueUse + Vite + TypeScript；Tailwind CSS v4 `@theme` 语义 token；Iconify 本地 JSON；**100% 离线**；`web/dist` 经 `go:embed` 嵌入二进制。
- 前端安全：CSP、无 `eval`/`new Function`/内联脚本；口令不落 localStorage/URL/日志；前端权限判定不是安全边界。
- 前端 UI：中文优先、明暗主题、1366×768–4K、100%–200% 缩放、WCAG 2.2 AA、键盘/焦点/ARIA。

## 6. 注释与日志速查（强制）

- 单行/行末：`English | 中文`，英文在前，分隔符固定 ` | `。
- 多行：英文块在上、中文块在下，**不用 `|`**；两种语言都必须有。
- 日志/错误/CLI/HTTP 用户消息：单行 `English | 中文`；字段键名 ASCII `snake_case`；状态码/错误码 ASCII。
- 所有导出符号、包、结构体字段、方法内非平凡逻辑必须注释；前端 TS/Vue/CSS 注释同样双语；配置注释同样双语。
- 生成文件必须 `// Code generated by <tool>; DO NOT EDIT.`；禁止手改。
- 禁止在注释/日志/示例/测试夹具中出现密钥、Token、口令、用户敏感数据。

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

logger.Info("forwarding rule started | 转发规则已启动",
    log.Str("rule_id", rule.ID),
    log.Str("listen", listenAddr),
)

var ErrRuleNotFound = errs.New("forwarding rule not found | 转发规则不存在")
```

## 7. 并发与转发重点

- TCP：每规则连接数上限；连接处理 goroutine 必须可被停止信号唤醒；半关闭使用 `CloseWrite`；双向拷贝使用 `ydx/buffpool`。
- UDP：每规则会话数上限与空闲淘汰；上游读取协程与包处理 worker 都必须有退出路径；Stop 与创建会话共用生命周期锁，禁止 WaitGroup Add/Wait 竞态。
- 拨号重试必须有界、可取消；错误计入规则错误状态与诊断。
- 统计字段使用原子操作；避免在锁内做阻塞 I/O。
- 变更转发器后必须跑 `go test -race ./internal/forward/...`。

## 8. 前端离线与组件速查

- **Tailwind CSS v4 CSS-first 唯一**：token 只在 `web/src/styles/tailwind.css` 的 `@theme` 定义；禁止 `tailwind.config.js` 重复主题、CSS-in-JS、第二套 CSS、裸色值（token 定义除外）；组件只用语义工具类。
- **组件模块化/状态组件**：`components/ui/{primitives,states,composites}` + `components/domain`；一个组件一个目录；页面只组合，禁止裸控件/自写状态/自写确认框。
- 运行期禁止公网 CDN/字体/图标 API/遥测/远程 source map；所有资产本地化。
- Iconify 只用本地 `@iconify-json/lucide`，构建期子集化；禁止 `api.iconify.design`；`pnpm run icons:verify` 阻断。
- `web/dist` 是唯一产物；`go:embed` 嵌入；SPA 非 API 路由回退 `index.html`；带 hash 资产长缓存，`index.html` no-cache。
- CSP：`default-src 'self'`；`script-src 'self'`；`style-src 'self'`；`connect-src 'self'`；`object-src 'none'`；`frame-ancestors 'none'`；无 `unsafe-inline`/`unsafe-eval`。
- 发布前必须 `pnpm run build`、`pnpm run verify:offline` 全通过。

## 9. 提交与 PR（强制）

- 分支：`feat/<scope>`、`fix/<scope>`、`chore/<scope>`、`docs/<scope>`、`refactor/<scope>`；不直接提交默认分支。
- 提交信息：中文 Conventional Commits，格式 `<类型>(<范围>): <中文简述>`；类型限 `feat/fix/refactor/perf/test/docs/chore/build/ci/style`，简述动词开头、≤50 字、句末不加句号。
- 提交信息末尾固定：

```text
Co-Authored-By: Eric Shi <shibingli@sina.com>
```

- 自动化流程提交前设置作者身份：`git -c user.name="Eric Shi" -c user.email="shibingli@sina.com" commit ...`。
- **禁止使用 Claude、ChatGPT、Anthropic、AI 助手、模型名等任何 AI 标识作为作者/共同作者/署名/脚注**；提交信息/PR/分支名/代码注释/文档不得出现 AI 标识。
- PR 描述末尾固定：

```text
Co-Authored-By: Eric Shi <shibingli@sina.com>
```

- PR 必须包含：目的、影响范围、测试证据（命令与真实结果）、风险与回滚、关联 issue/文档。

## 10. 禁止清单

- ❌ 修改 `LICENSE` 条款、手改 `web/dist`。
- ❌ 本地 `replace` ydx、复制 ydx 源码、提交 `go.work`。
- ❌ 硬编码密钥/Token/密码；把口令写入日志/前端存储。
- ❌ CDN、外部字体、外部图标 API、外部遥测、远程 source map。
- ❌ `fmt.Errorf`、标准库 `log`/`log/slog`、`regexp`、`encoding/json`/`base64`/`xml`。
- ❌ 无界 goroutine/队列、请求路径 `runtime.GC`、热路径 `runtime.ReadMemStats`。
- ❌ 删除测试、弱化断言、跳过验证。
- ❌ 使用 `github.com/gorilla/websocket` 或其他非 ydx WebSocket 库。
- ❌ 在日志/注释/提交/前端状态/URL 中输出敏感数据。
- ❌ 端口转发器无连接/会话上限。
- ❌ 前端运行时请求公网图标/字体/CDN/遥测。
- ❌ 在提交信息或 PR 中出现任何 AI 标识。

## 11. 何时停下来问

- 需要改变默认监听地址、认证策略、安全策略或配置默认值。
- 需要修改存储 schema、公共 API、防火墙行为或系统服务安装方式。
- 需要新增第三方依赖或引入新的运行时组件。
- 需要访问/迁移用户配置、日志或数据库文件。
- 发现需求/设计与实现冲突，或需求不明确。
- 需要执行自动化高危动作（删除数据、改网络、改权限、关机）。

## 12. 推荐阅读顺序

| 任务 | 先读 |
|---|---|
| 通用 | `AGENTS.md` → `README.md` → 本文件 |
| 转发核心 | `internal/forward/`、`internal/models/`、`internal/storage/` |
| Web/API | `internal/web/`、`api/openapi.yaml` |
| 配置/日志 | `internal/config/`、`internal/logging/` |
| 前端 | `web/src/`、`web/package.json`、`web/src/styles/tailwind.css` |
| 构建发版 | `scripts/build.ps1`、`scripts/build.sh`、`.github/workflows/release.yml` |

---

_与 `AGENTS.md` 配套；冲突时以更严格的安全/合规要求为准。_