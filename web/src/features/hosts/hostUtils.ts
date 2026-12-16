import { API_BASE, downloadRdpFile } from '@/api/client'
import type { HostProtocol, HostView } from '@/types'

// Default ports follow the standard SSH/RDP/VNC assignments.
// 默认端口遵循 SSH / RDP / VNC 的标准分配。
export const HOST_PROTOCOL_PORTS: Record<HostProtocol, number> = {
  ssh: 22,
  rdp: 3389,
  vnc: 5900,
}

// hostWebSocketURL builds a same-origin WebSocket URL for a host endpoint.
// hostWebSocketURL 为宿主端点构造同源 WebSocket 地址。
export function hostWebSocketURL(
  id: string,
  endpoint: 'ssh' | 'vnc' | 'rdp',
  params?: Record<string, string>,
): string {
  const scheme = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const query = new URLSearchParams(params ?? {}).toString()
  const path = endpoint === 'rdp' ? 'rdp-ws' : endpoint
  return `${scheme}//${window.location.host}${API_BASE}/hosts/${encodeURIComponent(id)}/${path}${query ? `?${query}` : ''}`
}

// formatHostPort renders IPv6 addresses with brackets for readability.
// formatHostPort 为 IPv6 地址添加方括号以便阅读。
export function formatHostPort(address: string, port: number): string {
  const host = address.trim()
  if (host.includes(':') && !host.startsWith('[')) return `[${host}]:${port}`
  return `${host}:${port}`
}

// parseTags splits a comma separated tag field and removes duplicates.
// parseTags 拆分逗号分隔的标签并去重。
export function parseTags(value: string): string[] {
  const seen = new Set<string>()
  const tags: string[] = []
  for (const raw of value.split(/[,，]/)) {
    const tag = raw.trim()
    if (!tag) continue
    const key = tag.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    tags.push(tag)
  }
  return tags
}

// downloadRdp fetches an .rdp file with error status handling, then saves it.
// A plain link download would silently save an error envelope as a .rdp file.
// downloadRdp 获取 .rdp 文件并处理错误状态后再保存。
// 直接使用链接下载会把错误信封静默保存为 .rdp 文件。
export async function downloadRdp(host: HostView): Promise<void> {
  const blob = await downloadRdpFile(host.id)
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${host.name.trim() || 'host'}.rdp`
  link.rel = 'noopener'
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 0)
}