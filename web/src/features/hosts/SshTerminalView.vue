<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import AppBadge from '@/components/ui/primitives/AppBadge.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import { formatHostPort, hostWebSocketURL } from '@/features/hosts/hostUtils'
import { useHostsStore } from '@/stores/hosts'
import { pushToast } from '@/composables/useToast'
import type { HostView } from '@/types'

type TerminalStatus = 'idle' | 'connecting' | 'connected' | 'disconnected' | 'error'

interface ControlMessage {
  type?: string
  code?: string | number
  protocol?: string
  message?: string
  reason?: string
}

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const store = useHostsStore()

const host = ref<HostView | null>(null)
const hostLoading = ref(true)
const loadError = ref('')
const status = ref<TerminalStatus>('idle')
const statusDetail = ref('')
const terminalEl = ref<HTMLElement | null>(null)
const pageEl = ref<HTMLElement | null>(null)
const fullscreen = ref(false)
const lastErrorCode = ref('')
const showSessionOverlay = computed(
  () => status.value === 'error' || (status.value === 'disconnected' && !loadError.value),
)

let terminal: Terminal | null = null
let fitAddon: FitAddon | null = null
let socket: WebSocket | null = null
let resizeObserver: ResizeObserver | null = null
let resizeTimer: number | null = null
let lastCols = 0
let lastRows = 0
let disposed = false

const hostId = computed(() => {
  const raw = route.params.id
  return Array.isArray(raw) ? raw[0] ?? '' : raw ?? ''
})

const statusLabel = computed(() => {
  switch (status.value) {
    case 'connecting':
      return t('hosts.terminal.statusConnecting')
    case 'connected':
      return t('hosts.terminal.statusConnected')
    case 'disconnected':
      return t('hosts.terminal.statusDisconnected')
    case 'error':
      return t('hosts.terminal.statusError')
    default:
      return t('hosts.terminal.statusIdle')
  }
})

const statusTone = computed<'neutral' | 'warning' | 'success' | 'danger'>(() => {
  if (status.value === 'connected') return 'success'
  if (status.value === 'connecting') return 'warning'
  if (status.value === 'error') return 'danger'
  return 'neutral'
})

const detailText = computed(() => statusDetail.value || statusLabel.value)

async function loadHost(): Promise<void> {
  hostLoading.value = true
  loadError.value = ''
  try {
    host.value = await store.fetchHost(hostId.value)
    if (host.value.protocol !== 'ssh') {
      loadError.value = t('hosts.terminal.wrongProtocolSsh')
      return
    }
  } catch (cause) {
    loadError.value = cause instanceof Error ? cause.message : t('hosts.terminal.hostLoadFailed')
  } finally {
    hostLoading.value = false
  }
}

// maxFrameBytes keeps one paste from exceeding the server's WebSocket message cap.
// maxFrameBytes 避免单次粘贴超过服务端 WebSocket 消息上限。
const maxFrameBytes = 64 << 10

// sendBinary splits binary input into bounded frames.
// sendBinary 把二进制输入切分为有界帧。
function sendBinary(data: Uint8Array): void {
  if (socket?.readyState !== WebSocket.OPEN) return
  for (let offset = 0; offset < data.length; offset += maxFrameBytes) {
    socket.send(data.subarray(offset, Math.min(offset + maxFrameBytes, data.length)))
  }
}

// controlErrorText maps stable terminal error codes to actionable text.
// controlErrorText 把稳定的终端错误码映射为可操作文案。
function controlErrorText(code: string): string {
  const key = `hosts.terminal.errors.${code}`
  if (t(key) !== key) return t(key)
  return code
}

function initTerminal(): void {
  if (!terminalEl.value || terminal) return
  terminal = new Terminal({
    cursorBlink: true,
    fontSize: 14,
    lineHeight: 1.25,
    scrollback: 6000,
    fontFamily: '"Cascadia Code", "JetBrains Mono", "SFMono-Regular", Consolas, "Liberation Mono", monospace',
    theme: {
      background: '#0b1213',
      foreground: '#e7efe9',
      cursor: '#2dd4bf',
      cursorAccent: '#0b1213',
      selectionBackground: '#2dd4bf55',
      black: '#111b1c',
      red: '#ff8a80',
      green: '#7fd08a',
      yellow: '#f0c46a',
      blue: '#8ec7f0',
      magenta: '#d8b4fe',
      cyan: '#5eead4',
      white: '#e7efe9',
      brightBlack: '#70847f',
      brightRed: '#ffb4ab',
      brightGreen: '#a5e3ad',
      brightYellow: '#f7dba7',
      brightBlue: '#b8dcf7',
      brightMagenta: '#ecd1ff',
      brightCyan: '#99f6e4',
      brightWhite: '#ffffff',
    },
  })
  fitAddon = new FitAddon()
  terminal.loadAddon(fitAddon)
  terminal.open(terminalEl.value)
  terminal.onData((data) => {
    sendBinary(new TextEncoder().encode(data))
  })
  terminal.onBinary((data) => {
    const bytes = new Uint8Array(data.length)
    for (let index = 0; index < data.length; index++) {
      bytes[index] = data.charCodeAt(index) & 0xff
    }
    sendBinary(bytes)
  })
  resizeObserver = new ResizeObserver(() => scheduleFit())
  resizeObserver.observe(terminalEl.value)
  scheduleFit()
  terminal.focus()
}

function scheduleFit(): void {
  if (resizeTimer !== null) window.clearTimeout(resizeTimer)
  resizeTimer = window.setTimeout(() => {
    resizeTimer = null
    fitTerminal()
  }, 80)
}

function fitTerminal(): void {
  if (!fitAddon || !terminal || !terminalEl.value) return
  if (!terminalEl.value.clientWidth || !terminalEl.value.clientHeight) return
  try {
    fitAddon.fit()
  } catch {
    return
  }
  sendResize()
}

function sendResize(force = false): void {
  if (!terminal || socket?.readyState !== WebSocket.OPEN) return
  if (!force && terminal.cols === lastCols && terminal.rows === lastRows) return
  lastCols = terminal.cols
  lastRows = terminal.rows
  socket.send(JSON.stringify({ type: 'resize', cols: terminal.cols, rows: terminal.rows }))
}

function closeSocket(): void {
  const current = socket
  socket = null
  if (!current) return
  current.onopen = null
  current.onmessage = null
  current.onerror = null
  current.onclose = null
  try {
    current.close()
  } catch {
    // Ignore close races during page teardown. | 页面销毁时忽略关闭竞态。
  }
}

function handleControl(raw: string): void {
  let message: ControlMessage
  try {
    message = JSON.parse(raw) as ControlMessage
  } catch {
    terminal?.write(raw)
    return
  }
  switch (message.type) {
    case 'ready':
      lastErrorCode.value = ''
      status.value = 'connected'
      statusDetail.value = message.message || t('hosts.terminal.sessionReady')
      sendResize(true)
      break
    case 'exit': {
      status.value = 'disconnected'
      const code = typeof message.code === 'number' ? message.code : null
      statusDetail.value = code === null
        ? message.message || t('hosts.terminal.sessionClosed')
        : t('hosts.terminal.sessionClosedWithCode', { code })
      break
    }
    case 'error': {
      const code = typeof message.code === 'string' ? message.code : ''
      lastErrorCode.value = code
      status.value = 'error'
      statusDetail.value = code ? controlErrorText(code) : message.message || t('hosts.terminal.sessionError')
      break
    }
    default:
      if (message.message) statusDetail.value = message.message
  }
}

function connect(): void {
  if (disposed || !hostId.value || loadError.value) return
  closeSocket()
  terminal?.reset()
  lastCols = 0
  lastRows = 0
  lastErrorCode.value = ''
  status.value = 'connecting'
  statusDetail.value = ''
  const cols = terminal?.cols ?? 120
  const rows = terminal?.rows ?? 40
  const url = hostWebSocketURL(hostId.value, 'ssh', { cols: String(cols), rows: String(rows) })
  const current = new WebSocket(url)
  socket = current
  current.binaryType = 'arraybuffer'
  current.onopen = () => {
    if (socket !== current) return
    sendResize(true)
    terminal?.focus()
  }
  current.onmessage = (event: MessageEvent) => {
    if (socket !== current) return
    const data: unknown = event.data
    if (typeof data === 'string') {
      handleControl(data)
      return
    }
    if (data instanceof ArrayBuffer) {
      if (status.value === 'connecting') status.value = 'connected'
      terminal?.write(new Uint8Array(data))
      return
    }
    if (data instanceof Blob) {
      void data.arrayBuffer().then((buffer) => {
        if (disposed || socket !== current) return
        if (status.value === 'connecting') status.value = 'connected'
        terminal?.write(new Uint8Array(buffer))
      })
    }
  }
  current.onerror = () => {
    if (socket !== current) return
    status.value = 'error'
    statusDetail.value = t('hosts.terminal.connectionError')
  }
  current.onclose = () => {
    if (socket !== current) return
    socket = null
    if (status.value === 'error') return
    status.value = 'disconnected'
    if (!statusDetail.value) statusDetail.value = t('hosts.terminal.connectionClosed')
  }
}

async function toggleFullscreen(): Promise<void> {
  if (!pageEl.value) return
  try {
    if (document.fullscreenElement) await document.exitFullscreen()
    else await pageEl.value.requestFullscreen()
  } catch {
    // Fullscreen can be denied by browser policy. | 浏览器策略可能拒绝全屏。
  }
  await nextTick()
  terminal?.focus()
}

// fitAndFocus restores keyboard input after the toolbar button is used.
// fitAndFocus 在工具栏按钮操作后恢复键盘输入。
function fitAndFocus(): void {
  fitTerminal()
  terminal?.focus()
}

async function resetFingerprint(): Promise<void> {
  if (!host.value) return
  try {
    host.value = await store.resetFingerprint(host.value.id)
    pushToast('success', t('hosts.form.fingerprintReset'))
    connect()
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.saveFailed'))
  }
}

function onFullscreenChange(): void {
  fullscreen.value = Boolean(pageEl.value && document.fullscreenElement === pageEl.value)
  scheduleFit()
}

function goBack(): void {
  void router.push({ name: 'hosts' })
}

async function retryLoad(): Promise<void> {
  await loadHost()
  if (!loadError.value) connect()
}

onMounted(async () => {
  window.addEventListener('fullscreenchange', onFullscreenChange)
  window.addEventListener('resize', scheduleFit)
  await nextTick()
  initTerminal()
  await loadHost()
  if (disposed) return
  if (!loadError.value) {
    fitTerminal()
    connect()
  }
})

// Route parameter changes may reuse this component; reconnect to the new host.
// 路由参数变化可能复用本组件，需要重新连接新主机。
watch(hostId, async (next) => {
  if (disposed || !next) return
  closeSocket()
  status.value = 'idle'
  statusDetail.value = ''
  await loadHost()
  if (disposed || loadError.value) return
  connect()
})

onBeforeUnmount(() => {
  disposed = true
  if (resizeTimer !== null) window.clearTimeout(resizeTimer)
  resizeObserver?.disconnect()
  window.removeEventListener('fullscreenchange', onFullscreenChange)
  window.removeEventListener('resize', scheduleFit)
  closeSocket()
  terminal?.dispose()
  terminal = null
})
</script>

<template>
  <section
    ref="pageEl"
    class="flex min-h-[420px] flex-col overflow-hidden border border-[#1d2b2c] bg-[#0b1213] text-[#e7efe9]"
    :class="fullscreen ? 'h-screen' : 'h-[calc(100vh-11rem)]'"
  >
    <header class="flex flex-wrap items-center gap-2 border-b border-white/10 px-3 py-2.5 sm:gap-3 sm:px-5">
      <button
        type="button"
        class="inline-flex h-8 items-center gap-1.5 rounded-[var(--radius-control)] border border-white/15 px-2.5 text-xs font-semibold text-white/80 transition hover:border-white/30 hover:bg-white/10 hover:text-white"
        :aria-label="t('hosts.terminal.back')"
        @click="goBack"
      >
        <Icon name="lucide:arrow-left" :size="15" />
        <span class="hidden sm:inline">{{ t('hosts.terminal.back') }}</span>
      </button>

      <div class="min-w-0 flex-1">
        <h1 class="truncate text-sm font-semibold text-white">
          {{ host?.name ?? (hostLoading ? t('hosts.terminal.loadingHost') : t('hosts.terminal.sshTitle')) }}
        </h1>
        <p class="mono truncate text-[11px] text-white/50">
          {{ host ? formatHostPort(host.address, host.port) : '—' }}
        </p>
      </div>

      <span class="inline-flex">
        <AppBadge :tone="statusTone" dot>{{ statusLabel }}</AppBadge>
      </span>

      <div class="flex items-center gap-1.5">
        <AppButton size="sm" variant="secondary" :disabled="hostLoading || Boolean(loadError)" @click="connect">
          <Icon name="lucide:rotate-cw" :size="15" />
          <span class="hidden sm:inline">{{ t('hosts.terminal.reconnect') }}</span>
          <span class="sr-only sm:hidden">{{ t('hosts.terminal.reconnect') }}</span>
        </AppButton>
        <button
          type="button"
          class="inline-flex h-8 w-8 items-center justify-center rounded-[var(--radius-control)] border border-white/10 text-white/60 transition hover:border-white/25 hover:bg-white/10 hover:text-white"
          :aria-label="t('hosts.terminal.fit')"
          :title="t('hosts.terminal.fit')"
          @click="fitAndFocus"
        >
          <Icon name="lucide:scan" :size="16" />
        </button>
        <button
          type="button"
          class="inline-flex h-8 w-8 items-center justify-center rounded-[var(--radius-control)] border border-white/10 text-white/60 transition hover:border-white/25 hover:bg-white/10 hover:text-white"
          :aria-label="fullscreen ? t('hosts.terminal.exitFullscreen') : t('hosts.terminal.fullscreen')"
          :title="fullscreen ? t('hosts.terminal.exitFullscreen') : t('hosts.terminal.fullscreen')"
          @click="toggleFullscreen"
        >
          <Icon :name="fullscreen ? 'lucide:minimize' : 'lucide:maximize'" :size="16" />
        </button>
      </div>
    </header>

    <div class="relative min-h-0 flex-1 px-2 pb-2 pt-2 sm:px-3">
      <div ref="terminalEl" class="h-full w-full" role="region" :aria-label="t('hosts.terminal.terminalAria')" />
      <div v-if="showSessionOverlay && !loadError" class="absolute inset-0 flex items-center justify-center bg-[#0b1213]/95 p-6">
        <div class="surface-card w-full max-w-md p-4 text-center">
          <p class="text-sm font-semibold text-foreground">{{ statusDetail }}</p>
          <div class="mt-3 flex flex-wrap justify-center gap-2">
            <AppButton size="sm" variant="primary" @click="connect">{{ t('hosts.terminal.reconnect') }}</AppButton>
            <AppButton v-if="lastErrorCode === 'host_key_mismatch'" size="sm" variant="danger" @click="resetFingerprint">
              {{ t('hosts.form.resetFingerprint') }}
            </AppButton>
            <AppButton size="sm" variant="ghost" @click="goBack">{{ t('hosts.terminal.back') }}</AppButton>
          </div>
        </div>
      </div>
      <div v-if="loadError" class="absolute inset-0 flex items-center justify-center bg-[#0b1213]/95 p-6">
        <div class="surface-card w-full max-w-md p-4">
          <EmptyState
            icon="lucide:circle-exclamation-point"
            :title="t('hosts.terminal.hostLoadFailed')"
            :description="loadError"
          >
            <div class="flex gap-2">
              <AppButton size="sm" variant="secondary" @click="retryLoad">{{ t('common.retry') }}</AppButton>
              <AppButton size="sm" variant="ghost" @click="goBack">{{ t('hosts.terminal.back') }}</AppButton>
            </div>
          </EmptyState>
        </div>
      </div>
    </div>

    <footer class="flex flex-wrap items-center justify-between gap-2 border-t border-white/10 px-3 py-2 text-[11px] text-white/50 sm:px-5">
      <span role="status" aria-live="polite" class="min-w-0 truncate">{{ detailText }}</span>
      <span class="mono hidden text-white/50 sm:inline">{{ t('hosts.terminal.websocketLabel') }} · {{ t('hosts.terminal.terminalHint') }}</span>
    </footer>
  </section>
</template>