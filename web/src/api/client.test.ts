import { beforeEach, describe, expect, it } from 'vitest'
import { localizeServerMessage } from '@/api/client'
import { i18n } from '@/i18n'

beforeEach(() => {
  i18n.global.locale.value = 'en'
})

describe('localizeServerMessage', () => {
  it('keeps the innermost English reason in nested wraps', () => {
    const message =
      'invalid forwarding rule | 无效的转发规则: invalid forwarding group | 转发群组配置无效: duplicate backend address a:1 | 重复后端地址 a:1'
    expect(localizeServerMessage(message)).toBe(
      'invalid forwarding rule: invalid forwarding group: duplicate backend address a:1',
    )
  })

  it('keeps only Chinese segments for the Chinese locale', () => {
    i18n.global.locale.value = 'zh-CN'
    const message = 'invalid forwarding rule | 无效的转发规则: invalid group | 群组配置无效'
    expect(localizeServerMessage(message)).toBe('无效的转发规则: 群组配置无效')
  })

  it('passes unilingual messages through unchanged', () => {
    expect(localizeServerMessage('network error')).toBe('network error')
  })
})