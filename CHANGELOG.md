# Changelog

## v2.0.0 — 2026-12-16

Go Port Forward 2.0.0 是一次完整重构版本：管理面迁移到 Vue 3 + Tailwind CSS v4 + 本地 Iconify，后端统一到 ydx 版本化模块，新增七层群组负载均衡、WebSocket/SSE、WAF 控制台、GEO 访问控制、全在线远程主机控制与完整的离线构建/发布链路。

### 新增与增强

#### 转发与七层能力

- TCP、UDP、TCP+UDP、HTTP、HTTPS 统一规则模型；`listen_port=0` 自动分配空闲端口。
- 多后端群组转发：轮询、加权轮询、最少连接、随机、客户端 IP 哈希、URI 哈希六种四层/七层算法。
- 异步健康检查：TCP、HTTP、HTTPS 探测；失败阈值、指数退避、恢复阈值、自动下线/恢复；全部后端不可用时 HTTP 503 / TCP 拒绝 / UDP 丢弃。
- HTTP/HTTPS 条件路由：Header、URL Query、User-Agent、Path、Path+Query，按优先级与数组顺序匹配后选择后端子集。
- HTTP/HTTPS 三态开关：`websocket_enabled`、`sse_enabled`、`header_forwarding`，缺省开启；关闭 WebSocket/SSE 分别返回 426/406。
- WebSocket 升级原样桥接（保留 `Sec-WebSocket-*`、子协议与自定义头）；SSE 逐块 Flush，不整包缓冲。
- 请求/响应逐跳头净化，保留端到端与自定义头；`Content-Type` 原样转发，不重写 MIME；上游连接池可调。
- HTTPS 静态证书、ACME TLS-ALPN-01 自动签发/续期、30 天自签名回退、临时 PEM 证书仅内存热替换。
- 独立上游 Host 池、根 CA、SNI 覆盖、Host 保留、重定向与连接复用；升级 `ydx/client` 至 v0.1.20。

#### 安全与访问控制

- 全局访问规则：IP、子网、域名（`*.example.com`）、GEO 本地前缀库、正则；优先级升序、首个命中、默认动作、可信代理。
- GEO 本地 JSON 启动加载：相对配置目录、多文件顺序、最长前缀匹配、全无效启动失败、无数据失败关闭。
- 按规则 WAF：`block`/`detect`/`off`、SecLang 内联指令/规则文件、路径排除、请求/响应体检测；未配置规则时使用内置基线。
- WAF 控制台 `/waf`：按规则启停/切换模式、编辑指令、规则文件、排除路径、请求/响应体设置；指令支持拖放与上下移动排序。
- 涉密数据统一 SM4-GCM：SSH 主机凭证、`web.password_enc`、ACME 账户/证书私钥缓存；ACME 旧明文首次读取就地迁移。
- 管理面安全：默认回环监听、Basic Auth 常量时间比较、Host/Origin/Sec-Fetch-Site 校验、严格 JSON Content-Type、1 MiB 请求体、CSP/安全响应头。
- SSH 主机密钥与 RDP 证书 TOFU；指纹不匹配失败关闭；VNC/RDP 密码不落库、不进 URL/日志。

#### 远程主机控制（全在线）

- 主机分组、主机 CRUD 与名称/地址/用户名/描述/标签/分组名检索。
- SSH：xterm.js 网页终端，`ydx/websocket` 桥接，会话/消息/空闲限制。
- VNC：vnc-rs WASM 客户端，`icon-remote-vnc.v1` WebSocket 子协议，原始 RFB 二进制桥接；密码在浏览器 WASM 内处理。
- RDP：IronRDP WASM 在线桌面，`/api/v1/hosts/{id}/rdp-ws` RDCleanPath 代理，TLS 终止、证书链转发、RDP 证书 TOFU。
- 本地离线 WASM 资产与源码/重打包脚本；无服务端桌面渲染。

#### 管理面与前端

- Vue 3 + Vue Router + Pinia + VueUse + Vue I18n + Vite + TypeScript。
- Tailwind CSS v4 CSS-first `@theme` 语义 token；明暗主题；1366×768–4K 响应式布局。
- Iconify 本地 Lucide 子集，构建期子集化，运行期零 CDN、零外部字体/图标/遥测。
- 总览、规则（群组/ACME/临时证书/L7 开关）、诊断、访问控制、WAF、远程主机、设置、WSL 导入页面。
- 诊断：运行时/GC/协程池/协议分布/热点与错误规则；群组后端健康、活动数、失败数、最近探测错误。
- 中英双语、可访问性、离线资产校验与截图。

#### 平台与交付

- Windows WSL2 能力探测、发行版发现与端口批量导入；非 Windows/未安装 WSL 时隐藏入口并返回 `not_supported`。
- Windows netsh、Linux iptables、macOS pfctl 防火墙联动；按规则稳定 ID 命名，详情失败可回滚/明确报告。
- Windows Service、Linux systemd、macOS launchd 系统服务；`ydx/gc` 后台 GC 调度。
- bbolt schema v3；ULID；运行期字段不入库；损坏规则隔离、访问规则损坏失败关闭。
- `scripts/` 统一 PowerShell/Bash 构建、依赖守卫、WASM 更新/编译/打包脚本；发布包复制完整 `configs/`（含 GEO 示例）与许可证。
- GitHub CI：后端 build/vet/race/依赖守卫，前端 lint/typecheck/unit/build/offline，脚本兼容性、WASM 资产/许可证检查；Release 构建 7 平台。
- Apache-2.0 许可与 NOTICE；IronRDP/vnc-rs 许可证随包；第三方声明与测试依赖边界明确。

### 性能基线

- `ydx/client v0.1.20`，受控 8 核、64 并发、4 KiB HTTP、12 秒：4 台集群 216k–219k RPS、p99 0.961–0.988 ms、峰值 RSS 33.2–33.8 MiB、0 错误。
- 32 并发对照：209,004 RPS、p99 0.571 ms、峰值 29.4 MiB。
- 完整方法、历史对比与风险见 `docs/03-验证与确认/性能与资源对比报告.md`。

### 兼容性与升级说明

- 管理 API 基线为 `/api/v1`，保留 `/api` 兼容别名。
- 数据库 schema 为 v3；v0/v1 自动补桶并清理运行期字段，v2→v3 允许群组字段持久化。
- 旧 `/api/v1/hosts/{id}/rdp` 文件下载保留兼容，Web 控制台使用 `/rdp-ws` 在线桌面。
- 构建最低 Go 1.27.5、Node 24 LTS、pnpm 12.21.0；运行期单二进制，无 Node/CDN/外部数据库。

### 已知限制

- 不支持通用 WebSocket 转发规则、CONNECT 隧道、VPN、内网穿透、集群/多租户/RBAC。
- ACME 仅 TLS-ALPN-01，不支持 DNS-01/HTTP-01、通配符/IP 证书、证书托管平台。
- WAF 不内置完整 OWASP CRS，规则文件由部署方提供。
- 真实 ACME 签发、生产 RDP/VNC 目标、WebSocket 认证/Origin、自动化浏览器 E2E、WAF 控制台自动化、TLS/WS/SSE/UDP/TCP soak 仍需按验收计划补充。