import { readonly, ref } from 'vue'

export type ToastLevel = 'success' | 'danger' | 'warning' | 'info'

export interface ToastItem {
  id: number
  level: ToastLevel
  message: string
}

const items = ref<ToastItem[]>([])
let nextID = 1

// pushToast appends a transient notification and removes it after a delay.
// pushToast 追加临时通知并在延迟后移除。
export function pushToast(level: ToastLevel, message: string, duration = 4200): void {
  const id = nextID++
  items.value = [...items.value, { id, level, message }]
  window.setTimeout(() => dismissToast(id), duration)
}

// dismissToast removes one notification.
// dismissToast 移除单条通知。
export function dismissToast(id: number): void {
  items.value = items.value.filter((item) => item.id !== id)
}

// useToasts exposes the read-only notification list.
// useToasts 暴露只读通知列表。
export function useToasts() {
  return { toasts: readonly(items), dismissToast, pushToast }
}