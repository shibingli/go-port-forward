// Formatting helpers keep Intl usage in one place. | 格式化工具集中使用 Intl。

// formatBytes renders a byte count with binary units.
// formatBytes 以二进制单位渲染字节数。
export function formatBytes(value: number | undefined | null): string {
  if (!value || value <= 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  let amount = value
  let unit = 0
  while (amount >= 1024 && unit < units.length - 1) {
    amount /= 1024
    unit++
  }
  const digits = amount >= 100 ? 0 : amount >= 10 ? 1 : 2
  return `${amount.toFixed(digits)} ${units[unit]}`
}

// formatNumber renders a grouped integer.
// formatNumber 渲染分组整数。
export function formatNumber(value: number | undefined | null): string {
  return new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 }).format(value ?? 0)
}

// formatDateTime renders a localized date-time.
// formatDateTime 渲染本地化日期时间。
export function formatDateTime(value: string | undefined | null, locale?: string): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat(locale, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  }).format(date)
}

// formatDuration renders nanoseconds as milliseconds or seconds.
// formatDuration 把纳秒渲染为毫秒或秒。
export function formatDurationNs(value: number | undefined | null): string {
  const milliseconds = (value ?? 0) / 1e6
  if (!milliseconds) return '0 ms'
  if (milliseconds >= 1000) return `${(milliseconds / 1000).toFixed(2)} s`
  return `${milliseconds.toFixed(2)} ms`
}

// formatPercent renders a ratio as a percentage.
// formatPercent 把比例渲染为百分比。
export function formatPercent(value: number, total: number): string {
  if (!total) return '0%'
  return `${Math.round((value / total) * 100)}%`
}

// percentWidth returns a clamped CSS width class-free numeric percentage.
// percentWidth 返回限制在 0-100 的数值百分比，供 SVG 属性使用。
export function percentWidth(value: number, total: number): number {
  if (!total) return 0
  return Math.max(0, Math.min(100, (value / total) * 100))
}