import { computed, ref } from 'vue'

export interface ConfirmState {
  open: boolean
  title: string
  message: string
  confirmLabel: string
  danger: boolean
}

const state = ref<ConfirmState>({
  open: false,
  title: '',
  message: '',
  confirmLabel: '',
  danger: true,
})
let resolver: ((confirmed: boolean) => void) | null = null

// confirm asks the user to confirm a destructive or important action.
// confirm 请求用户确认破坏性或重要操作。
export function confirmAction(options: {
  title: string
  message: string
  confirmLabel: string
  danger?: boolean
}): Promise<boolean> {
  resolver?.(false)
  state.value = {
    open: true,
    title: options.title,
    message: options.message,
    confirmLabel: options.confirmLabel,
    danger: options.danger ?? true,
  }
  return new Promise<boolean>((resolve) => {
    resolver = resolve
  })
}

// answerConfirm resolves the pending confirmation dialog.
// answerConfirm 结束待处理的确认对话框。
export function answerConfirm(confirmed: boolean): void {
  state.value = { ...state.value, open: false }
  resolver?.(confirmed)
  resolver = null
}

// useConfirm exposes the shared confirmation state.
// useConfirm 暴露共享确认状态。
export function useConfirm() {
  return { state: computed(() => state.value), answerConfirm, confirmAction }
}