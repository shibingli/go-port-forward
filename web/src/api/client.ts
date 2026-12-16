import { i18n } from '@/i18n'
import type {
  AccessRule,
  AccessStatus,
  ApiEnvelope,
  CreateAccessRuleInput,
  CreateHostInput,
  CreateRuleInput,
  DashboardData,
  DiagnosticsData,
  ForwardRule,
  HostGroup,
  HostView,
  ImportResult,
  MetaData,
  UpdateAccessRuleInput,
  UpdateHostInput,
  UpdateRuleInput,
  WslCapability,
  WslDistro,
  WslPort,
} from '@/types'

export const API_BASE = '/api/v1'
const REQUEST_TIMEOUT_MS = 20000
// WSL probes may spawn several sequential Windows commands. | WSL 探测可能串行执行多个 Windows 命令。
const WSL_REQUEST_TIMEOUT_MS = 60000
let lastMessage = ''

// ApiError carries the stable backend error code and HTTP status.
// ApiError 携带稳定后端错误码与 HTTP 状态。
export class ApiError extends Error {
  readonly code: string
  readonly status: number

  constructor(code: string, message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.status = status
  }
}

// localizeServerMessage picks the active language from a bilingual server message.
// Unilingual messages pass through unchanged.
// localizeServerMessage 从双语服务端消息中选出当前语言；单语消息原样返回。
export function localizeServerMessage(message: string): string {
  if (!message.includes(' | ')) return message
  // Nested wraps concatenate bilingual pairs with ": ". Classify every segment
  // by script so English screens do not lose the innermost reason and Chinese
  // screens do not show a mixed-language chain.
  // 嵌套包装用 ": " 连接多个双语对。按文字类型分类每一段，避免英文界面丢失最内层原因、
  // 中文界面显示中英混排。
  const segments = message.split(/(?: \| |: )/)
  const english: string[] = []
  const chinese: string[] = []
  for (const segment of segments) {
    const trimmed = segment.trim()
    if (!trimmed) continue
    if (/[㐀-鿿]/.test(trimmed)) chinese.push(trimmed)
    else english.push(trimmed)
  }
  const selected = i18n.global.locale.value === 'en' ? english : chinese
  if (selected.length === 0) return message
  return selected.join(': ')
}

// statusMessage returns a localized fallback for a non-JSON HTTP error.
// statusMessage 为非 JSON HTTP 错误返回本地化回退文案。
function statusMessage(status: number): string {
  switch (status) {
    case 401:
      return i18n.global.t('errors.unauthorized')
    case 403:
      return i18n.global.t('errors.forbidden')
    case 404:
      return i18n.global.t('errors.notFound')
    case 409:
      return i18n.global.t('errors.conflict')
    case 503:
      return i18n.global.t('errors.unavailable')
    default:
      return i18n.global.t('errors.generic')
  }
}

// request performs a JSON request with timeout, request ID, and envelope parsing.
// request 执行带超时、请求 ID 与信封解析的 JSON 请求。
async function request<T>(method: string, path: string, body?: unknown, timeoutMs = REQUEST_TIMEOUT_MS): Promise<T> {
  const controller = new AbortController()
  const timeout = window.setTimeout(() => controller.abort(), timeoutMs)
  const headers: Record<string, string> = {
    Accept: 'application/json',
    'X-Request-Id': newRequestID(),
  }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  try {
    const response = await fetch(API_BASE + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin',
      cache: 'no-store',
      signal: controller.signal,
    })
    const contentType = response.headers.get('content-type') ?? ''
    const envelope = contentType.includes('application/json')
      ? ((await response.json()) as ApiEnvelope<T>)
      : undefined
    if (!response.ok || !envelope?.success) {
      const code = envelope?.code ?? 'http_error'
      const message = envelope?.message ? localizeServerMessage(envelope.message) : statusMessage(response.status)
      throw new ApiError(code, message, response.status)
    }
    lastMessage = envelope.message ? localizeServerMessage(envelope.message) : ''
    return envelope.data as T
  } catch (error) {
    if (error instanceof ApiError) throw error
    if (error instanceof DOMException && error.name === 'AbortError') {
      throw new ApiError('timeout', i18n.global.t('errors.timeout'), 0)
    }
    throw new ApiError('network_error', i18n.global.t('errors.network'), 0)
  } finally {
    window.clearTimeout(timeout)
  }
}

// newRequestID returns a client correlation id when the browser provides one.
// newRequestID 在浏览器支持时返回客户端关联 ID。
function newRequestID(): string {
  const cryptoApi = globalThis.crypto
  if (cryptoApi?.randomUUID) return cryptoApi.randomUUID()
  return `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

// consumeMessage returns the last success message emitted by the backend.
// consumeMessage 返回后端最近一次成功消息。
export function consumeMessage(): string {
  const message = lastMessage
  lastMessage = ''
  return message
}

// downloadRdpFile fetches a binary .rdp file with timeout and error parsing.
// downloadRdpFile 获取二进制 .rdp 文件，带超时与错误解析。
export async function downloadRdpFile(id: string): Promise<Blob> {
  const controller = new AbortController()
  const timeout = window.setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS)
  try {
    const response = await fetch(`${API_BASE}/hosts/${encodeURIComponent(id)}/rdp`, {
      headers: { Accept: 'application/octet-stream', 'X-Request-Id': newRequestID() },
      credentials: 'same-origin',
      cache: 'no-store',
      signal: controller.signal,
    })
    if (!response.ok) {
      let code = 'http_error'
      let message = statusMessage(response.status)
      const contentType = response.headers.get('content-type') ?? ''
      if (contentType.includes('application/json')) {
        try {
          const envelope = (await response.json()) as { code?: string; message?: string }
          code = envelope.code ?? code
          message = envelope.message ? localizeServerMessage(envelope.message) : message
        } catch {
          // Keep the status fallback when the error body is not valid JSON.
          // 错误正文不是合法 JSON 时保留状态回退文案。
        }
      }
      throw new ApiError(code, message, response.status)
    }
    return await response.blob()
  } catch (error) {
    if (error instanceof ApiError) throw error
    if (error instanceof DOMException && error.name === 'AbortError') {
      throw new ApiError('timeout', i18n.global.t('errors.timeout'), 0)
    }
    throw new ApiError('network_error', i18n.global.t('errors.network'), 0)
  } finally {
    window.clearTimeout(timeout)
  }
}

export const api = {
  dashboard: () => request<DashboardData>('GET', '/dashboard'),
  listRules: () => request<ForwardRule[]>('GET', '/rules'),
  getRule: (id: string) => request<ForwardRule>('GET', `/rules/${encodeURIComponent(id)}`),
  createRule: (input: CreateRuleInput) => request<ForwardRule>('POST', '/rules', input),
  updateRule: (id: string, input: UpdateRuleInput) =>
    request<ForwardRule>('PUT', `/rules/${encodeURIComponent(id)}`, input),
  deleteRule: (id: string) => request<{ id: string; deleted: boolean }>('DELETE', `/rules/${encodeURIComponent(id)}`),
  toggleRule: (id: string, enabled: boolean) =>
    request<ForwardRule>('PUT', `/rules/${encodeURIComponent(id)}/toggle`, { enabled }),
  replaceCertificate: (id: string, certPEM: string, keyPEM: string) =>
    request<ForwardRule>('PUT', `/rules/${encodeURIComponent(id)}/tls`, { cert_pem: certPEM, key_pem: keyPEM }),
  clearCertificate: (id: string) =>
    request<ForwardRule>('DELETE', `/rules/${encodeURIComponent(id)}/tls`),
  diagnostics: () => request<DiagnosticsData>('GET', '/diagnostics'),
  meta: () => request<MetaData>('GET', '/meta'),

  access: {
    list: () => request<AccessRule[]>('GET', '/access/rules'),
    status: () => request<AccessStatus>('GET', '/access/status'),
    create: (input: CreateAccessRuleInput) => request<AccessRule>('POST', '/access/rules', input),
    update: (id: string, input: UpdateAccessRuleInput) =>
      request<AccessRule>('PUT', `/access/rules/${encodeURIComponent(id)}`, input),
    remove: (id: string) =>
      request<{ id: string; deleted: boolean }>('DELETE', `/access/rules/${encodeURIComponent(id)}`),
  },

  wsl: {
    capability: () => request<WslCapability>('GET', '/wsl/capability', undefined, WSL_REQUEST_TIMEOUT_MS),
    distros: () => request<WslDistro[]>('GET', '/wsl/distros', undefined, WSL_REQUEST_TIMEOUT_MS),
    ports: (distro: string) => request<WslPort[]>('GET', `/wsl/ports/${encodeURIComponent(distro)}`, undefined, WSL_REQUEST_TIMEOUT_MS),
    importPorts: (distro: string, targetAddr: string, ports: WslPort[]) =>
      request<ImportResult>('POST', '/wsl/import', { distro, target_addr: targetAddr, ports }, WSL_REQUEST_TIMEOUT_MS),
  },

  hostGroups: {
    list: () => request<HostGroup[]>('GET', '/host-groups'),
    create: (input: { name: string; description: string }) =>
      request<HostGroup>('POST', '/host-groups', input),
    update: (id: string, input: { name: string; description: string }) =>
      request<HostGroup>('PUT', `/host-groups/${encodeURIComponent(id)}`, input),
    remove: (id: string) =>
      request<{ id: string; deleted: boolean }>('DELETE', `/host-groups/${encodeURIComponent(id)}`),
  },

  hosts: {
    list: (query?: { q?: string; group_id?: string }) => {
      const params = new URLSearchParams()
      if (query?.q) params.set('q', query.q)
      if (query?.group_id) params.set('group_id', query.group_id)
      const search = params.toString()
      return request<HostView[]>('GET', search ? `/hosts?${search}` : '/hosts')
    },
    get: (id: string) => request<HostView>('GET', `/hosts/${encodeURIComponent(id)}`),
    create: (input: CreateHostInput) => request<HostView>('POST', '/hosts', input),
    update: (id: string, input: UpdateHostInput) =>
      request<HostView>('PUT', `/hosts/${encodeURIComponent(id)}`, input),
    remove: (id: string) =>
      request<{ id: string; deleted: boolean }>('DELETE', `/hosts/${encodeURIComponent(id)}`),
    resetFingerprint: (id: string) =>
      request<HostView>('DELETE', `/hosts/${encodeURIComponent(id)}/fingerprint`),
    rdpURL: (id: string) => `${API_BASE}/hosts/${encodeURIComponent(id)}/rdp`,
  },
}