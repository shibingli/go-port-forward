import { computed, watchEffect } from 'vue'
import { usePreferredDark, useStorage } from '@vueuse/core'

export type ThemeMode = 'system' | 'light' | 'dark'
export type ResolvedTheme = 'light' | 'dark'

const storageKey = 'gpf.theme'

// useTheme applies the persisted theme mode to the document root.
// useTheme 把持久化主题模式应用到文档根节点。
export function useTheme() {
  const mode = useStorage<ThemeMode>(storageKey, 'system')
  const prefersDark = usePreferredDark()
  const resolved = computed<ResolvedTheme>(() =>
    mode.value === 'system' ? (prefersDark.value ? 'dark' : 'light') : mode.value,
  )

  watchEffect(() => {
    document.documentElement.dataset.theme = resolved.value
    document.documentElement.dataset.themeMode = mode.value
  })

  function setMode(next: ThemeMode): void {
    mode.value = next
  }

  return { mode, resolved, setMode }
}