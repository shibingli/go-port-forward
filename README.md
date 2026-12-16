# Go Port Forward

跨平台 **TCP / UDP / HTTP / HTTPS** 端口转发网关，内置管理控制台、按规则 WAF、全局访问控制、ACME 自动证书、运行诊断、WSL2 端口导入与跨平台防火墙联动。

A cross-platform TCP / UDP / HTTP / HTTPS forwarding gateway with an embedded Vue 3 console, per-rule WAF, global access control, ACME certificates, diagnostics, WSL2 import, and cross-platform firewall integration.

## 源码与下载

| 平台 | 地址 |
|---|---|
| GitHub | https://github.com/shibingli/go-port-forward |
| Gitee 镜像 | https://gitee.com/shibingli/go-port-forward |
| Releases | https://github.com/shibingli/go-port-forward/releases |

## 功能特性

- **四层与七层转发**：TCP、UDP、TCP + UDP、HTTP、HTTPS；HTTP/HTTPS 基于 `ydx/client` 反向代理，支持 WebSocket 升级原样桥接、SSE 流式响应、上游 HTTPS、Host 保留与 `X-Forwarded-*`；`websocket_enabled`、`sse_enabled`、`header_forwarding` 三个三态开关缺省均为开启；关闭 WebSocket/SSE 时分别返回 426/406，关闭 `header_forwarding` 时清理客户端伪造的转发头。
- **群组转发与负载均衡**：单条规则可配置多个后端；支持轮询、加权轮询、最少连接、随机、客户端 IP 哈希与 URI 哈希；后端异步健康检查（TCP 或 HTTP 状态）自动下线/恢复；HTTP/HTTPS 可按 Header、URL 查询、User-Agent、路径或路径+查询路由到后端子集；`listen_port=0` 自动分配空闲端口。
- **按规则 WAF**：基于 `ydx/waf` 的 SecLang 引擎；支持 `block` / `detect` / `off`、内联指令、本地规则文件、排除路径、请求体上限与响应体检测；控制台 `/waf` 页列出全部 HTTP/HTTPS 规则，可按规则启停/切换模式、编辑内联指令并拖放或使用上下按钮排序，保存复用 `PUT /api/v1/rules/{id}`，不新增后端 API。WAF 仍按转发规则独立生效，不是全局共享规则库。
- **全局访问控制**：按 IP、子网、域名（含 `*.example.com`）、GEO 本地前缀库与正则放行/拦截；按优先级首个命中决定结果。
- **ACME 自动证书**：HTTPS 规则可通过 Let's Encrypt / 自定义 ACME 目录自动获取与续期（TLS-ALPN-01）；签发前自动使用临时自签名证书，成功后续期热替换。
- **临时证书替换**：运行中 HTTPS 规则可通过管理 API 注入 PEM 证书与私钥，仅驻留内存，重启即失效，适合 ACME 失败或紧急轮换。
- **规则生命周期**：创建、更新、启停、删除；启动时自动恢复启用规则；运行期字段不落盘。
- **流量与诊断**：每规则字节数、活动/累计连接、拒绝连接、丢弃数据包；运行时/GC/协程池/协议分布/热点与错误规则快照；群组后端健康、活动数、连续失败与最近探测错误。
- **远程主机控制（简化版）**：主机分组与检索；SSH 网页终端（xterm.js + `ydx/websocket`）、VNC 网页客户端（vnc-rs WASM + WebSocket 子协议 `icon-remote-vnc.v1`）、RDP 网页桌面（IronRDP WASM + `/rdp-ws` RDCleanPath）；SSH 主机凭证、管理口令与 ACME 私钥缓存使用 SM4-GCM 加密，SSH 主机密钥与 RDP 证书 TOFU。
- **WSL2 端口导入**：仅在 Windows 且已安装/启用 WSL2、存在发行版时显示；其它平台隐藏入口并返回 501，不影响核心转发。
- **跨平台防火墙**：Windows netsh、Linux iptables、macOS pfctl；规则名基于稳定 ID，无 shell 拼接。
- **系统服务**：Windows Service、Linux systemd、macOS launchd。
- **单二进制与离线前端**：Vue 3 + Vue Router + Pinia + VueUse + Vite + TypeScript；Tailwind CSS v4；Iconify 本地 Lucide 子集；零运行时 CDN。
- **安全默认**：管理面默认仅监听 `127.0.0.1`；可选 Basic Auth；Host/Origin 校验；CSP、`X-Content-Type-Options`、`Referrer-Policy`、`Permissions-Policy`；API 请求体限长；错误信封不泄露堆栈；涉密数据 SM4-GCM 落盘。

## 界面

![转发总览](docs/images/首页.png)

![访问控制](docs/images/访问控制.png)

![运行诊断](docs/images/诊断工具.png)

![WAF 管理](docs/images/WAF管理.png)

![WAF 规则编辑](docs/images/WAF规则配置.png)

![添加转发规则](docs/images/添加转发.png)

## 快速开始

### 依赖

- Go **1.27.5+**
- 前端构建：Node.js 24+、pnpm 12.21.0+
- 防火墙管理需要管理员 / root 权限
- ACME 需要公网 **443** 端口可达，且证书域名 DNS 已指向本机

### 构建

```bash
# 1. 构建前端（生成 web/dist）
cd web
pnpm install --frozen-lockfile
pnpm run build
cd ..

# 2. 构建后端（前端已通过 go:embed 嵌入）
go build -o go-port-forward ./cmd/go-port-forward
```

一键跨平台构建：

```powershell
# Windows PowerShell 7+
pwsh -File scripts\build.ps1
pwsh -File scripts\build.ps1 -Target windows
```

```bash
# Linux / macOS
bash scripts/build.sh
bash scripts/build.sh linux
```

构建脚本会先构建前端，再交叉编译 Windows / Linux / macOS（amd64 / arm64 / arm），产物输出到 `dist/`。每个发布包会完整复制 `configs/` 下的示例文件（含 `config.example.yaml`、`geo.example.json`），并保留根目录 `config.yaml.example` 兼容旧运行说明。脚本说明见 `scripts/README.md`；WASM 升级使用 `scripts/build-remote-wasm.ps1 -Update -Package` 或 `scripts/build-remote-wasm.sh --update --package`。

### 运行

```bash
./go-port-forward
# 指定配置
./go-port-forward --config /path/to/config.yaml
# 查看版本
./go-port-forward --version
```

首次运行会在可执行文件同目录生成 `config.yaml`。默认访问 `http://127.0.0.1:8080`。

### 系统服务

```bash
./go-port-forward --service install
./go-port-forward --service run
./go-port-forward --service uninstall
```

## 配置

完整示例见 `configs/config.example.yaml`。环境变量前缀为 `GPF_`，下划线映射层级，例如 `GPF_WEB_PORT=9090`、`GPF_SECURITY_ENABLED=true`。

```yaml
web:
  host: 127.0.0.1
  port: 8080
  username: ""
  password: ""              # plaintext bootstrap only; migrated to password_enc at startup
  password_enc: ""          # SM4-GCM encrypted Basic Auth password
  read_timeout_seconds: 15
  write_timeout_seconds: 30
  idle_timeout_seconds: 60
  max_body_bytes: 1048576
  # Extra Host header names accepted by the management UI. Loopback names,
  # local interface addresses, and the bind host are always accepted.
  # 管理界面额外接受的 Host 头名称。回环名称、本机接口地址与绑定主机始终被接受。
  allowed_hosts: []

storage:
  path: data/rules.db

log:
  level: info
  path: logs/app.log
  max_size_mb: 50
  max_backups: 5
  max_age_days: 30
  compress: true
  console: true

forward:
  buffer_size: 32768
  dial_timeout_seconds: 10
  dial_retries: 3
  tcp_idle_timeout_seconds: 0
  udp_timeout_seconds: 30
  max_conns_per_rule: 4096
  max_conns_total: 8192
  max_udp_sessions_per_rule: 4096
  max_udp_sessions_total: 8192
  udp_workers: 0
  udp_queue: 4096
  http_timeout_seconds: 60
  http_max_body_bytes: 0
  http_flush_interval_ms: 50

gc:
  enabled: true
  interval_seconds: 600
  strategy: balanced
  memory_threshold_mb: 64
  enable_monitoring: true

security:
  enabled: false
  apply_to_management: false
  default_action: allow
  geo_files: []
  trusted_proxies: []
  secret_key_file: data/hosts.key

remote:
  known_hosts_file: ""
  max_sessions: 32
  idle_timeout_seconds: 1800
  dial_timeout_seconds: 10
  max_message_bytes: 1048576
```

### 安全提示

- 默认只监听回环地址。绑定到 `0.0.0.0` 前请启用 Basic Auth 或访问控制。
- 所有涉密数据落盘前均使用 `ydx/guomi` **SM4-GCM** 加密：SSH 主机密码/私钥/口令、`web.password`（首次加载自动迁移为 `web.password_enc` 并清除配置文件明文）、ACME 账户与证书私钥缓存。主密钥文件 `security.secret_key_file` 需按 0600/NTFS ACL 保护；丢失后相关密文不可恢复。
- 管理面校验 `Host`、`Origin` 与 `Sec-Fetch-Site`：默认只接受 `localhost`、本机接口地址、绑定主机与 `web.allowed_hosts`。通过反向代理或自定义 DNS 域名访问时，必须把该域名加入 `web.allowed_hosts`，否则返回 `421 invalid_host`；代理还必须保留原始 `Host`。管理面本身不内置 TLS，跨主机访问请置于 TLS 反向代理之后。
- `security.apply_to_management=true` 会用同一套访问规则保护管理 UI/API；请先添加允许本机/办公网的规则，避免自锁。
- GEO 数据完全本地：`geo_files` 指向 JSON 文件，格式为 `{"CN":["1.0.1.0/24"],"US":["203.0.113.0/24"]}`；配置了 GEO 规则但数据缺失时请求失败关闭。

## 转发规则

### TCP / UDP / Both

- `protocol`: `tcp`、`udp`、`both`
- `listen_addr` / `listen_port`：本地监听
- `target_addr` / `target_port`：上游目标
- `add_firewall`：自动添加主机防火墙放行规则
- 每规则连接/会话上限、TCP 半关闭、UDP 会话空闲淘汰、拨号重试。

### HTTP / HTTPS

- `protocol`: `http`、`https`
- `target_scheme`: `http` 或 `https`（上游协议）
- `preserve_host`：保留客户端 Host 头
- `upstream_root_ca_file` / `upstream_server_name`：上游 HTTPS 自定义根 CA / SNI
- `tls_cert_file` / `tls_key_file`：HTTPS 监听静态证书（ACME 关闭时必填）
- `websocket_enabled` / `sse_enabled`：分别控制 WebSocket 升级与 `text/event-stream` 流式响应（缺省均为开启）；关闭时分别返回 426/406。
- `header_forwarding`：是否追加 `X-Forwarded-For/Proto/Host`（缺省开启）；关闭时清理客户端伪造的转发头。
- 请求转发保留端到端与自定义头，移除 `Connection` 及其列出的逐跳头、`Keep-Alive`、`Proxy-*`、`TE`、`Trailer`、`Transfer-Encoding`、`Upgrade`（WebSocket 握手除外）；响应头同样移除逐跳字段，`Content-Type` 原样转发，MIME 不被重写。
- WAF 与访问控制对 HTTP/HTTPS 全量生效。

### 群组转发与负载均衡

群组规则通过 `backends` 启用，原有单目标 `target_addr` / `target_port` 可省略；`listen_port=0` 会由系统分配空闲端口（`both` 保证 TCP/UDP 同端口）。

```json
{
  "name": "api-group",
  "protocol": "http",
  "listen_port": 0,
  "backends": [
    {"address": "10.0.0.11", "port": 8080, "weight": 2, "enabled": true},
    {"address": "10.0.0.12", "port": 8080, "weight": 1, "enabled": true}
  ],
  "load_balance": "weighted_round_robin",
  "health_check": {
    "enabled": true,
    "type": "http",
    "path": "/healthz",
    "method": "HEAD",
    "expected_status": [200],
    "interval_seconds": 10,
    "timeout_seconds": 3,
    "fail_threshold": 3,
    "rise_threshold": 2
  },
  "http_routes": [
    {
      "name": "mobile",
      "priority": 10,
      "match_type": "user_agent",
      "match_pattern": "(?i)mobile",
      "backend_indexes": [0]
    }
  ]
}
```

- 四层（TCP/UDP/Both）：每次 TCP 连接或 UDP 会话创建时选择后端；TCP `least_conn` 按活动连接、UDP 按活动会话计数。
- 七层（HTTP/HTTPS）：每个请求选择后端；`uri_hash` 使用请求 URI，`ip_hash` 优先使用访问控制解析后的客户端 IP。
- 健康检查：调度器每个群组一个协程，探测任务进入 `ydx/pool` 有界 worker 池；失败按指数退避重试，连续失败达到阈值后下线，连续成功达到阈值后恢复。全部后端不可用时返回 HTTP 503（四层直接拒绝）。
- HTTP 路由按 `priority` 升序、再按数组顺序求值，首个命中的正则决定后端子集；`backend_indexes` 是创建时的便捷字段，服务端会解析为 `backend_ids` 并持久化。路由类型支持 `header`、`query`、`user_agent`、`path`、`path_query`。
- 群组规则与 ACME、WAF、访问控制、防火墙、统计、诊断同时生效；WAF/访问控制仍作用于整个监听入口。
- HTTPS 健康检查使用系统信任根校验；自签名后端需使用受信任证书或改用 TCP 探测。

### WAF

```json
{
  "waf_enabled": true,
  "waf_mode": "block",
  "waf_directives": [
    "SecRule REQUEST_URI \"@contains /admin\" \"id:200001,phase:1,deny,status:403\""
  ],
  "waf_rule_files": ["/etc/go-port-forward/waf/custom.conf"],
  "waf_exclude_paths": ["/healthz"],
  "waf_request_body_limit": 8388608,
  "waf_response_body_access": false
}
```

- 未提供自定义规则时使用内置基线（SQLi / XSS / 路径穿越）。
- `waf_mode=detect` 只记录不拦截；`block` 拦截；`off` 关闭。
- WAF 引擎构建失败会使规则启动失败，并在规则状态中显示错误。
- 控制台 `/waf` 页按规则编辑 `waf_enabled`、`waf_mode`、内联指令、规则文件、排除路径、请求体上限与响应体检测；指令支持拖放和上下移动排序。保存调用既有 `PUT /api/v1/rules/{id}`，没有独立的 WAF 规则库 API。
- WAF 只作用于 HTTP/HTTPS 规则；规则变更会触发对应转发器重启，非 L7 规则不携带这些字段。

### ACME 自动证书

```json
{
  "protocol": "https",
  "listen_port": 443,
  "acme_enabled": true,
  "acme_domains": ["example.com", "www.example.com"],
  "acme_email": "ops@example.com",
  "acme_directory": "production",
  "acme_cache_dir": "data/acme/example"
}
```

- `acme_directory`: `production`（默认）、`staging` 或自定义 HTTPS ACME Directory URL；Web 表单提供三种选择，自定义 URL 会校验为 HTTPS。ACME 获取在后台进行，首个握手不会被网络等待阻塞，未取得证书时返回静态/自签名证书。
- `acme_cache_dir` 中的账户与证书私钥使用 SM4-GCM 加密落盘；旧版明文缓存会在首次读取时就地迁移，不改变 ACME 行为。
- 使用 **TLS-ALPN-01**，需要 443 端口与 DNS 可达；不支持通配符或 IP 证书。
- 首次签发前使用临时自签名证书；签发成功后热替换，无需重启。
- `tls_state` 会显示 `static` / `acme` / `self-signed` / `temporary`。
- 临时证书替换：

```bash
curl -X PUT http://127.0.0.1:8080/api/v1/rules/<id>/tls \
  -H 'Content-Type: application/json' \
  -d '{"cert_pem":"-----BEGIN CERTIFICATE-----\n...","key_pem":"-----BEGIN PRIVATE KEY-----\n..."}'

curl -X DELETE http://127.0.0.1:8080/api/v1/rules/<id>/tls
```

> 临时证书仅驻留内存、不写入数据库与日志，重启后失效。

## 访问控制

访问规则按 `priority` 升序执行，首个命中决定结果；无命中时使用 `security.default_action`。

| 类型 | 说明 | 示例值 |
|---|---|---|
| `ip` | 精确 IP | `203.0.113.7` |
| `subnet` | CIDR 前缀 | `10.0.0.0/8` |
| `domain` | 精确域名或 `*.example.com` 子域通配 | `*.example.com` |
| `geo` | 本地 GEO 数据中的国家代码 | `CN` |
| `regex` | 对 `ip` / `host` / `path` / `user_agent` / `method` 的 512 字节内正则 | `^/admin` |

示例：

```json
{
  "name": "allow office network",
  "action": "allow",
  "type": "subnet",
  "value": "10.10.0.0/16",
  "priority": 10,
  "enabled": true
}
```

### GEO 数据

- 在 `security.geo_files` 中列出一个或多个 JSON 文件；相对路径按配置文件目录解析。示例见 `configs/geo.example.json`，格式为“两位国家码 → CIDR 数组”：

```json
{
  "CN": ["1.0.1.0/24", "2001:db8:100::/48"],
  "US": ["203.0.113.0/24"]
}
```

- 只支持本地文件，不访问在线 GeoIP 服务；文件在进程启动时一次性加载，修改后需重启生效。多个文件按顺序加载，相同 CIDR 以后加载的文件为准。
- 支持 IPv4/IPv6 CIDR；查询使用最长前缀匹配。非两位国家码、非法 CIDR 会被跳过；若所有文件都没有有效前缀，启动失败（失败关闭），不会静默放行 GEO 规则。
- 规则库里存在启用的 GEO 规则但当前没有可用 GEO 数据时：规则创建/更新会被拒绝，运行期请求返回 HTTP 503（TCP 拒绝），并在 `/api/v1/access/status` 中显示 `geo_configured=true`、`geo_loaded=false`。
- GEO 数据准确性、授权与更新频率由部署方负责；建议使用可信商业/开源数据集并纳入配置管理。

> 原始 TCP/UDP 只具备客户端 IP，因此域名/路径类规则只对 HTTP/HTTPS 生效。

## 远程主机控制

![远程主机](docs/images/远程主机.png)

![SSH 终端](docs/images/SSH终端.png)

![VNC 控制台](docs/images/VNC控制台.png)

![RDP 桌面](docs/images/RDP桌面.png)

### 主机与分组

- 主机分组支持创建、更新、删除；分组非空时禁止删除（409）。
- 主机支持 SSH / RDP / VNC；端口留空按协议默认：SSH 22、RDP 3389、VNC 5900。
- 主机可通过名称、地址、用户名、描述、标签和分组名检索，也可按 `group_id` 过滤。
- 仅 **SSH** 持久化凭证（密码、私钥、私钥口令），使用 `ydx/guomi` **SM4-GCM** 加密存储，主密钥来自 `security.secret_key_file`（首次启动自动生成 16 字节密钥，Unix 下文件权限 0600；Windows 依赖 NTFS ACL）。API 只返回 `has_password` / `has_private_key`，绝不返回明文或密文。
- **RDP/VNC 不持久化密码**：RDP 在浏览器内 IronRDP 客户端输入目标密码；VNC 在 vnc-rs WASM 客户端输入密码。服务端会丢弃这两类协议提交的密码/私钥，只保留用户名。RDP 目标证书使用 TOFU 指纹固定；主密钥文件丢失时远程控制会失败关闭并拒绝静默生成新密钥。

### SSH 网页终端

- 入口：主机列表「连接」→ SSH；后端通过 `ydx/websocket` 升级，`golang.org/x/crypto/ssh` 建立 PTY。
- 首次连接采用 TOFU：保存主机公钥 SHA-256 指纹；后续指纹不匹配则拒绝连接。用户确认主机重装后可重置指纹。
- 消息：二进制帧为终端输入/输出；文本 JSON 用于 `resize`、`ready`、`exit`、`error`。
- 会话受 `remote.max_sessions`、`remote.idle_timeout_seconds`、`remote.max_message_bytes` 限制，进程退出时统一关闭。

### VNC 网页客户端

- 入口：主机列表「连接」→ VNC；前端使用本地 **vnc-rs WASM** 客户端，后端通过 `ydx/websocket` 将二进制帧原样桥接到目标 VNC TCP，WebSocket 子协议为 `icon-remote-vnc.v1`。
- VNC 密码由用户在页面输入，API 不返回、不写入 URL/日志；RFB 认证在浏览器 WASM 内完成。当前 vnc-rs 客户端使用密码认证。
- WASM 资产随二进制离线分发，运行期不访问 CDN。

### RDP

- 入口：主机列表「连接」→ 浏览器内 **IronRDP WASM** 桌面；后端 `/api/v1/hosts/{id}/rdp-ws` 实现 RDCleanPath 代理，终止目标 TLS 并把证书链交给浏览器客户端。
- RDP 密码只在浏览器内使用并发送给目标 RDP 服务，不写入数据库/URL/日志；用户名默认来自主机记录，可在本次连接中修改。首次连接以 TOFU 固定目标 RDP 证书 SHA-256 指纹，后续不匹配失败关闭；可在主机编辑器中重置指纹。
- WASM 资产随二进制离线分发；旧的 `.rdp` 文件接口保留用于兼容。

> 安全边界：远程主机控制不包含审批、录像、命令策略、OTP 等高级能力；管理面 Basic Auth/访问控制与网络隔离仍是必需的安全边界。VNC/RDP 目标端口需要从本机可达。

## WSL2 端口导入

![WSL2 导入](docs/images/WSL2导入.png)

仅在 Windows 且 WSL2 能力可用时显示导入入口；可查看发行版、监听端口并批量创建转发规则。非 Windows 或未安装 WSL2 时入口隐藏，API 返回 `not_supported`，不影响核心转发。

## REST API

所有接口同时提供 `/api/v1` 与 `/api` 兼容别名。

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/v1/rules` | 规则列表 |
| `POST` | `/api/v1/rules` | 创建规则 |
| `GET` | `/api/v1/rules/{id}` | 获取规则 |
| `PUT` | `/api/v1/rules/{id}` | 更新规则 |
| `DELETE` | `/api/v1/rules/{id}` | 删除规则 |
| `PUT` | `/api/v1/rules/{id}/toggle` | 启用/禁用 |
| `PUT` | `/api/v1/rules/{id}/tls` | 安装临时证书 |
| `DELETE` | `/api/v1/rules/{id}/tls` | 清除临时证书 |
| `GET` | `/api/v1/dashboard` | 规则 + 聚合统计 |
| `GET` | `/api/v1/stats` | 全局统计 |
| `GET` | `/api/v1/diagnostics` | 运行诊断快照 |
| `GET` | `/api/v1/meta` | 版本/构建信息 |
| `GET` | `/api/v1/access/rules` | 访问规则列表 |
| `POST` | `/api/v1/access/rules` | 创建访问规则 |
| `GET` | `/api/v1/access/rules/{id}` | 获取访问规则 |
| `PUT` | `/api/v1/access/rules/{id}` | 更新访问规则 |
| `DELETE` | `/api/v1/access/rules/{id}` | 删除访问规则 |
| `GET` | `/api/v1/access/status` | 访问控制状态 |
| `GET` | `/api/v1/host-groups` | 主机分组列表 |
| `POST` | `/api/v1/host-groups` | 创建主机分组 |
| `GET` | `/api/v1/host-groups/{id}` | 获取主机分组 |
| `PUT` | `/api/v1/host-groups/{id}` | 更新主机分组 |
| `DELETE` | `/api/v1/host-groups/{id}` | 删除空分组 |
| `GET` | `/api/v1/hosts?q=&group_id=` | 主机列表/检索 |
| `POST` | `/api/v1/hosts` | 创建主机 |
| `GET` | `/api/v1/hosts/{id}` | 获取主机 |
| `PUT` | `/api/v1/hosts/{id}` | 更新主机 |
| `DELETE` | `/api/v1/hosts/{id}` | 删除主机 |
| `DELETE` | `/api/v1/hosts/{id}/fingerprint` | 重置 SSH/RDP TOFU 指纹 |
| `GET` | `/api/v1/hosts/{id}/rdp` | 旧 `.rdp` 文件下载（仅兼容；控制台不使用） |
| `GET` | `/api/v1/hosts/{id}/rdp-ws` | IronRDP RDCleanPath WebSocket |
| `GET` | `/api/v1/hosts/{id}/ssh` | SSH WebSocket |
| `GET` | `/api/v1/hosts/{id}/vnc` | VNC WebSocket |
| `GET` | `/api/v1/wsl/capability` | WSL2 能力探测 |
| `GET` | `/api/v1/wsl/distros` | WSL2 发行版 |
| `GET` | `/api/v1/wsl/ports/{distro}` | 发行版监听端口 |
| `POST` | `/api/v1/wsl/import` | 批量导入 WSL2 端口 |
| `GET` | `/healthz` | 进程存活 |
| `GET` | `/readyz` | 存储就绪 |

WAF 控制台没有独立 API：页面通过 `PUT /api/v1/rules/{id}` 更新 `waf_*` 字段，并复用规则列表读取数据。主机/分组与远程 WebSocket 路由仅在远程主机控制服务可用（主密钥加载成功）时注册；不可用时核心转发继续运行。

响应信封：

```json
{
  "success": true,
  "code": "ok",
  "message": "",
  "data": {},
  "request_id": "…",
  "retryable": false
}
```

错误码：`invalid_argument`、`not_found`、`conflict`、`not_supported`、`unauthorized`、`forbidden`、`invalid_host`、`storage_corrupt`、`unavailable`、`internal`。管理面 Host/Origin 校验失败返回 `421 invalid_host` 或 `403 forbidden`；访问规则损坏返回 `503 storage_corrupt`；防火墙同步失败返回 `502 unavailable`。

## 运行诊断

诊断页提供：

- 运行时：协程、堆分配/占用、GC 次数与暂停、系统线程、CPU/内存。
- UDP Worker 池：运行中、空闲、容量、排队、拒绝。
- 规则健康与协议分布（TCP / UDP / HTTP / HTTPS）。
- 热点规则、活跃连接 Top、流量 Top、错误 Top。
- 错误规则 drill-down、复制/下载 JSON 快照、5 秒自动刷新。
- 四机 HTTP 转发性能与资源基线见 [性能与资源对比报告](docs/03-验证与确认/性能与资源对比报告.md)。

## 项目结构

```text
cmd/go-port-forward/      # CLI、系统服务、优雅退出
internal/
  app/                    # 组合根与生命周期
  config/                 # ydx/config 分层配置
  logging/                # ydx/log + 滚动文件
  models/                 # 领域模型、校验、ULID
  storage/                # bbolt 规则/访问规则/主机/分组
  forward/                # TCP/UDP/HTTP(S)、TLS/ACME、连接/会话上限
  access/                 # 访问规则、GEO 索引、可信代理
  remote/                 # 主机/分组、SSH/VNC/RDP、凭证加密、WebSocket/RDCleanPath 网关
  secret/                 # SM4-GCM 密钥盒与主密钥加载
  firewall/               # Windows/Linux/macOS 防火墙
  wsl/                    # WSL2 发现与端口导入
  web/                    # ydx/router API + 内嵌 SPA
  svc/                    # 系统服务
  version/                # 版本信息
web/                      # Vue 3 + Tailwind v4 + Iconify 本地子集
web/src/features/waf/     # WAF 控制台（WafView / WafRuleDrawer）
web/remote-wasm/          # IronRDP / vnc-rs WASM 源码与重打包说明
web/public/vendor/        # 离线 WASM 发布资产与许可证
scripts/                  # 构建/依赖检查/WASM 脚本，见 scripts/README.md
docs/                     # 软件工程/CMMI 文档与截图
api/                      # OpenAPI 契约
configs/                  # 配置示例（含 geo.example.json）
```

## 安全基线

- 默认回环监听；Basic Auth 可选且常量时间比较。
- CSP、`X-Content-Type-Options`、`Referrer-Policy`、`Permissions-Policy`、HSTS（TLS 时）。
- API 请求体 1 MiB；JSON 拒绝未知字段与多对象。
- 访问控制、WAF 与 ACME 临时证书均带明确失败关闭语义；防火墙同步失败会返回 `502`，创建规则时回滚，更新/删除会明确报告失败而不是伪报成功。
- 涉密数据（主机凭证、管理口令、ACME 私钥缓存）SM4-GCM 加密；SSH 主机密钥与 RDP 证书 TOFU；SSH/VNC/RDP 使用 `ydx/websocket`，消息/会话有界；VNC/RDP 密码不落库/日志。
- 前端运行期零 CDN、零外部图标/字体、零远程 source map；xterm.js 与 IronRDP/vnc-rs WASM 均为本地依赖；`pnpm run verify:offline` 阻断外链。

## 变更日志

完整版本历史与 v2.0.0 新功能列表见 [CHANGELOG.md](CHANGELOG.md)。

## 许可证

本项目以 [Apache License 2.0](LICENSE) 开源发布：

- 任何个人、组织或企业均可免费使用、修改、分发，包括商业使用，无需支付许可费。
- 再分发或商用引用时，请保留 `LICENSE`、`NOTICE` 与 `THIRD-PARTY-NOTICES.md`，并在产品文档、关于页面或发布说明中声明来源：**Go Port Forward（https://github.com/shibingli/go-port-forward）**。
- 不得使用本项目名称、作者或贡献者名义为产品或服务背书。
- 第三方组件的许可证与版权归各自权利人所有，详见 `THIRD-PARTY-NOTICES.md` 与随包许可证文件。

以上为许可说明与来源声明请求，不构成对 Apache License 2.0 所授予权利的额外限制。
