// Shared API types mirroring the Go JSON contracts. | 与 Go JSON 契约一致的前端共享类型。

export type Protocol = 'tcp' | 'udp' | 'both' | 'http' | 'https'
export type RuleStatus = 'active' | 'inactive' | 'error'
export type AccessAction = 'allow' | 'deny'
export type AccessRuleType = 'ip' | 'subnet' | 'domain' | 'geo' | 'regex'
export type AccessField = 'ip' | 'host' | 'path' | 'user_agent' | 'method'
export type WafMode = 'off' | 'detect' | 'block'

export type LBAlgorithm =
  | 'round_robin'
  | 'weighted_round_robin'
  | 'least_conn'
  | 'random'
  | 'ip_hash'
  | 'uri_hash'

export type HealthCheckType = 'tcp' | 'http' | 'https'
export type HTTPRouteMatchType = 'header' | 'query' | 'user_agent' | 'path' | 'path_query'

export interface Backend {
  id?: string
  name?: string
  address: string
  port: number
  weight: number
  enabled: boolean
}

export interface HealthCheck {
  enabled: boolean
  type: HealthCheckType
  path?: string
  method?: string
  host?: string
  expected_status?: number[]
  interval_seconds?: number
  timeout_seconds?: number
  fail_threshold?: number
  rise_threshold?: number
}

export interface HTTPRoute {
  id?: string
  name?: string
  priority: number
  match_type: HTTPRouteMatchType
  match_name?: string
  match_pattern: string
  backend_ids?: string[]
  backend_indexes?: number[]
}

export interface ForwardRule {
  id: string
  name: string
  listen_addr: string
  listen_port: number
  protocol: Protocol
  target_addr: string
  target_port: number
  comment: string
  enabled: boolean
  add_firewall: boolean
  created_at: string
  updated_at: string
  status: RuleStatus
  error_msg?: string
  bytes_in: number
  bytes_out: number
  active_conns: number
  total_conns: number
  rejected_conns: number
  dropped_packets: number
  target_scheme?: string
  tls_cert_file?: string
  tls_key_file?: string
  acme_enabled: boolean
  acme_domains?: string[]
  acme_email?: string
  acme_directory?: string
  acme_cache_dir?: string
  tls_state?: string
  tls_expires_at?: string
  upstream_root_ca_file?: string
  upstream_server_name?: string
  preserve_host: boolean
  websocket_enabled?: boolean
  sse_enabled?: boolean
  header_forwarding?: boolean
  waf_enabled: boolean
  waf_mode?: WafMode
  waf_rule_files?: string[]
  waf_directives?: string[]
  waf_exclude_paths?: string[]
  waf_request_body_limit?: number
  waf_response_body_access: boolean
  backends?: Backend[]
  load_balance?: LBAlgorithm
  health_check?: HealthCheck | null
  http_routes?: HTTPRoute[]
}

export interface CreateRuleInput {
  name: string
  listen_addr: string
  listen_port: number
  protocol: Protocol
  target_addr: string
  target_port: number
  comment: string
  enabled: boolean
  add_firewall: boolean
  target_scheme: string
  tls_cert_file: string
  tls_key_file: string
  acme_enabled: boolean
  acme_domains: string[]
  acme_email: string
  acme_directory: string
  acme_cache_dir: string
  upstream_root_ca_file: string
  upstream_server_name: string
  preserve_host: boolean
  websocket_enabled?: boolean
  sse_enabled?: boolean
  header_forwarding?: boolean
  waf_enabled: boolean
  waf_mode: WafMode
  waf_rule_files: string[]
  waf_directives: string[]
  waf_exclude_paths: string[]
  waf_request_body_limit: number
  waf_response_body_access: boolean
  backends: Backend[]
  load_balance: LBAlgorithm
  health_check: HealthCheck | null
  http_routes: HTTPRoute[]
}

export type UpdateRuleInput = Partial<Omit<CreateRuleInput, 'name'>> & { name?: string }

export interface Stats {
  total_rules: number
  enabled_rules: number
  active_rules: number
  error_rules: number
  total_bytes_in: number
  total_bytes_out: number
  total_conns: number
  active_conns: number
  rejected_conns: number
  dropped_packets: number
}

export interface DashboardData {
  stats: Stats
  rules: ForwardRule[]
}

export interface AccessRule {
  id: string
  name: string
  action: AccessAction
  type: AccessRuleType
  field?: AccessField
  value: string
  priority: number
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface CreateAccessRuleInput {
  name: string
  action: AccessAction
  type: AccessRuleType
  field: AccessField
  value: string
  priority: number
  enabled: boolean
}

export type UpdateAccessRuleInput = Partial<CreateAccessRuleInput>

export interface AccessStatus {
  enabled: boolean
  default_action: AccessAction
  rule_count: number
  geo_configured: boolean
  geo_loaded: boolean
  geo_countries: string[]
}

export interface ProtocolTraffic {
  configured_rules: number
  active_forwarders: number
  bytes_in: number
  bytes_out: number
  active_conns: number
  total_conns: number
}

export interface RuleTrafficSummary {
  id: string
  name: string
  protocol: Protocol
  status: RuleStatus
  listen_addr: string
  listen_port: number
  bytes_in: number
  bytes_out: number
  total_bytes: number
  active_conns: number
  total_conns: number
  updated_at?: string
  last_error_at?: string
  last_status_change_at?: string
}

export interface RuleErrorSummary {
  id: string
  name: string
  protocol: Protocol
  status: RuleStatus
  listen_addr: string
  listen_port: number
  error: string
  error_count: number
  updated_at?: string
  last_error_at?: string
  last_status_change_at?: string
}

export interface ManagerDiagnostics {
  stats: Stats
  hot_rules: RuleTrafficSummary[]
  top_active_rules: RuleTrafficSummary[]
  top_traffic_rules: RuleTrafficSummary[]
  top_error_rules: RuleErrorSummary[]
  errors?: RuleErrorSummary[]
  protocols: {
    tcp: ProtocolTraffic
    udp: ProtocolTraffic
    http: ProtocolTraffic
    https: ProtocolTraffic
  }
  rule_health: { active: number; inactive: number; error: number }
  cached_rules: number
  active_forwarders: number
  error_rules: number
  dropped_packets: number
  rejected_conns: number
  backends?: BackendDiagnostics[]
}

export interface BackendDiagnostics {
  rule_id: string
  rule_name: string
  backend_id: string
  name?: string
  address: string
  port: number
  weight: number
  enabled: boolean
  healthy: boolean
  inflight: number
  failures: number
  rises: number
  last_error?: string
  last_check?: string
}

export interface RuntimeDiagnostics {
  goroutines: number
  heap_alloc_bytes: number
  heap_inuse_bytes: number
  heap_objects: number
  pause_total_ns: number
  goroutines_running: number
  goroutines_runnable: number
  goroutines_waiting: number
  goroutines_syscall: number
  threads_live: number
  num_gc: number
  num_cpu: number
  gomaxprocs: number
  memory_total_bytes?: number
  memory_available_bytes?: number
  last_gc?: string
}

export interface PoolDiagnostics {
  running: number
  free: number
  cap: number
  queued: number
  rejected: number
  dropped: number
}

export interface DiagnosticsData {
  timestamp: string
  runtime: RuntimeDiagnostics
  manager: ManagerDiagnostics
  pool: PoolDiagnostics
}

export interface MetaData {
  version: string
  build_time: string
  commit: string
  go_version: string
  os: string
  arch: string
  remote_available: boolean
}

export interface WslDistro {
  name: string
  state: string
  version: string
  default: boolean
}

export interface WslPort {
  protocol: string
  process: string
  local_addr: string
  port: number
}

export interface WslCapability {
  supported: boolean
  installed: boolean
  enabled: boolean
  has_distros: boolean
  show_import: boolean
  reason?: string
  distros?: WslDistro[]
}

export interface ImportResult {
  created: ForwardRule[]
  failed?: Array<{ port: number; protocol: string; error: string }>
}

export interface ApiEnvelope<T> {
  success: boolean
  code?: string
  message?: string
  data?: T
  request_id?: string
}

// Remote host management contracts. | 远程主机管理契约。
export type HostProtocol = 'ssh' | 'rdp' | 'vnc'
export type HostAuthType = 'none' | 'password' | 'key'

export interface HostGroup {
  id: string
  name: string
  description: string
  created_at: string
  updated_at: string
}

export interface HostView {
  id: string
  group_id: string
  name: string
  address: string
  port: number
  protocol: HostProtocol
  username: string
  auth_type: HostAuthType
  description: string
  tags: string[]
  fingerprint?: string
  has_password: boolean
  has_private_key: boolean
  last_connected_at?: string
  created_at: string
  updated_at: string
}

export interface CreateHostInput {
  group_id: string
  name: string
  address: string
  port: number
  protocol: HostProtocol
  username: string
  auth_type: HostAuthType
  password: string
  private_key: string
  passphrase: string
  description: string
  tags: string[]
}

export type UpdateHostInput = Partial<CreateHostInput>