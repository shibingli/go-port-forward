import { createI18n } from 'vue-i18n'
import zhCN from './locales/zh-CN'
import enUS from './locales/en-US'

// Supported UI locales. | 支持的界面语言。
export type Locale = 'zh-CN' | 'en'

const storageKey = 'gpf.lang'

// initialLocale restores a persisted locale or falls back to Chinese. | initialLocale 恢复持久化语言或回退中文。
function initialLocale(): Locale {
  try {
    const stored = localStorage.getItem(storageKey)
    if (stored === 'en' || stored === 'zh-CN') return stored
  } catch {
    // Private browsing may block storage; fall through. | 隐私模式可能禁用存储；继续使用默认值。
  }
  return 'zh-CN'
}

export const i18n = createI18n({
  legacy: false,
  locale: initialLocale(),
  fallbackLocale: 'zh-CN',
  messages: {
    'zh-CN': zhCN,
    en: enUS,
  },
})

// setLocale switches the UI language and persists the preference.
// setLocale 切换界面语言并持久化偏好。
export function setLocale(locale: Locale): void {
  i18n.global.locale.value = locale
  document.documentElement.lang = locale
  try {
    localStorage.setItem(storageKey, locale)
  } catch {
    // Ignore storage failures. | 忽略存储失败。
  }
}

document.documentElement.lang = i18n.global.locale.value