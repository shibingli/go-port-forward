import { nextTick, onBeforeUnmount, watch, type Ref } from 'vue'

const focusableSelector = [
  'a[href]',
  'button:not([disabled])',
  'textarea:not([disabled])',
  'input:not([disabled])',
  'select:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(',')

// Module-level state keeps nested dialogs correct: only the top trap handles
// Escape, and the scroll lock is released when the last dialog closes.
// 模块级状态保证嵌套弹窗正确：仅栈顶处理 Escape，最后一个弹窗关闭时才解除滚动锁定。
let scrollLocks = 0
const trapStack: symbol[] = []

function lockScroll(): void {
  scrollLocks += 1
  if (scrollLocks === 1) document.body.classList.add('no-scroll')
}

function unlockScroll(): void {
  scrollLocks = Math.max(0, scrollLocks - 1)
  if (scrollLocks === 0) document.body.classList.remove('no-scroll')
}

// useFocusTrap traps Tab focus inside a dialog, closes on Escape, restores focus
// to the opener, and locks page scrolling while open.
// useFocusTrap 把 Tab 焦点限制在弹窗内，Escape 关闭，关闭后恢复触发元素焦点，并在打开期间锁定页面滚动。
export function useFocusTrap(
  isOpen: () => boolean,
  panel: Ref<HTMLElement | null>,
  onClose: () => void,
): void {
  const trapID = Symbol('focus-trap')
  let active = false
  let opener: HTMLElement | null = null

  function focusableElements(): HTMLElement[] {
    const root = panel.value
    if (!root) return []
    return Array.from(root.querySelectorAll<HTMLElement>(focusableSelector)).filter(
      (element) => element.offsetParent !== null || element === document.activeElement,
    )
  }

  function onKeydown(event: KeyboardEvent): void {
    if (!active || trapStack[trapStack.length - 1] !== trapID) return
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      onClose()
      return
    }
    if (event.key !== 'Tab') return
    const items = focusableElements()
    if (items.length === 0) {
      event.preventDefault()
      panel.value?.focus()
      return
    }
    const first = items[0]!
    const last = items[items.length - 1]!
    const current = document.activeElement as HTMLElement | null
    const inside = Boolean(current && panel.value?.contains(current))
    if (event.shiftKey) {
      if (!inside || current === first) {
        event.preventDefault()
        last.focus()
      }
    } else if (!inside || current === last) {
      event.preventDefault()
      first.focus()
    }
  }

  async function activate(): Promise<void> {
    if (active) return
    active = true
    opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    trapStack.push(trapID)
    lockScroll()
    document.addEventListener('keydown', onKeydown, true)
    await nextTick()
    if (!active) return
    const items = focusableElements()
    ;(items[0] ?? panel.value)?.focus()
  }

  function deactivate(): void {
    if (!active) return
    active = false
    const index = trapStack.lastIndexOf(trapID)
    if (index >= 0) trapStack.splice(index, 1)
    document.removeEventListener('keydown', onKeydown, true)
    unlockScroll()
    opener?.focus()
    opener = null
  }

  watch(isOpen, (open) => (open ? void activate() : deactivate()), { immediate: true })
  onBeforeUnmount(deactivate)
}