import { describe, expect, it } from 'vitest'
import { formatBytes, formatDurationNs, formatPercent, percentWidth } from './useFormat'

describe('useFormat', () => {
  it('formats byte counts with binary units', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(1024)).toBe('1.00 KiB')
    expect(formatBytes(1536)).toBe('1.50 KiB')
    expect(formatBytes(1024 * 1024 * 10)).toBe('10.0 MiB')
  })

  it('formats durations from nanoseconds', () => {
    expect(formatDurationNs(0)).toBe('0 ms')
    expect(formatDurationNs(2_500_000)).toBe('2.50 ms')
    expect(formatDurationNs(2_500_000_000)).toBe('2.50 s')
  })

  it('clamps percentages', () => {
    expect(formatPercent(1, 4)).toBe('25%')
    expect(percentWidth(5, 4)).toBe(100)
    expect(percentWidth(-1, 4)).toBe(0)
    expect(percentWidth(1, 0)).toBe(0)
  })
})