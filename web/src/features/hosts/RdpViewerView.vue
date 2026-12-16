<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AppBadge from '@/components/ui/primitives/AppBadge.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppInput from '@/components/ui/primitives/AppInput.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import { formatHostPort, hostWebSocketURL } from '@/features/hosts/hostUtils'
import { loadRdpWasm, rdpScancodes, type RdpModule, type RdpSession } from '@/features/hosts/remoteWasm'
import { useHostsStore } from '@/stores/hosts'
import type { HostView } from '@/types'

type RdpStatus = 'idle' | 'connecting' | 'connected' | 'disconnected' | 'error'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const store = useHostsStore()

const host = ref<HostView | null>(null)
const hostLoading = ref(true)
const loadError = ref('')
const status = ref<RdpStatus>('idle')
const statusDetail = ref('')
const username = ref('')
const password = ref('')
const screenEl = ref<HTMLCanvasElement | null>(null)
const pageEl = ref<HTMLElement | null>(null)
const fullscreen = ref(false)
let session: RdpSession | null = null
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

const active = computed(() => status.value === 'connected')
const overlayMessage = computed(() => {
  if (loadError.value) return loadError.value
  if (status.value === 'idle') return t('hosts.terminal.rdpIdle')
  return statusDetail.value
})

async function loadHost(): Promise<void> {
  hostLoading.value = true
  loadError.value = ''
  try {
    host.value = await store.fetchHost(hostId.value)
    if (host.value.protocol !== 'rdp') {
      loadError.value = t('hosts.terminal.wrongProtocolRdp')
      return
    }
    username.value = host.value.username
  } catch (cause) {
    loadError.value = cause instanceof Error ? cause.message : t('hosts.terminal.hostLoadFailed')
  } finally {
    hostLoading.value = false
  }
}

function desiredSize(): { width: number; height: number } {
  const canvas = screenEl.value
  const width = Math.max(800, Math.min(1920, Math.round(canvas?.clientWidth || 1280)))
  const height = Math.max(600, Math.min(1080, Math.round(canvas?.clientHeight || 800)))
  return { width, height }
}

function detach(): void {
  const current = session
  session = null
  if (current) {
    try {
      current.shutdown()
    } catch {
      // Ignore teardown races. | 忽略销毁时的竞态。
    }
  }
  const canvas = screenEl.value
  if (canvas) {
    canvas.onkeydown = null
    canvas.onkeyup = null
    canvas.onmousemove = null
    canvas.onmousedown = null
    canvas.onmouseup = null
    canvas.onwheel = null
    canvas.oncontextmenu = null
    canvas.onpaste = null
  }
}

function setupInput(canvas: HTMLCanvasElement, current: RdpSession, module: RdpModule): void {
  canvas.tabIndex = 0
  const send = (event: unknown): void => {
    const transaction = new module.InputTransaction()
    transaction.addEvent(event)
    current.applyInputs(transaction)
  }
  canvas.onkeydown = (event) => {
    const code = rdpScancodes[event.code]
    if (code === undefined) return
    event.preventDefault()
    send(module.DeviceEvent.keyPressed(code))
  }
  canvas.onkeyup = (event) => {
    const code = rdpScancodes[event.code]
    if (code === undefined) return
    event.preventDefault()
    send(module.DeviceEvent.keyReleased(code))
  }
  canvas.onmousemove = (event) => {
    const rect = canvas.getBoundingClientRect()
    if (!rect.width || !rect.height) return
    const x = Math.round(((event.clientX - rect.left) * canvas.width) / rect.width)
    const y = Math.round(((event.clientY - rect.top) * canvas.height) / rect.height)
    send(module.DeviceEvent.mouseMove(x, y))
  }
  canvas.onmousedown = (event) => {
    event.preventDefault()
    canvas.focus()
    send(module.DeviceEvent.mouseButtonPressed(event.button))
  }
  canvas.onmouseup = (event) => send(module.DeviceEvent.mouseButtonReleased(event.button))
  canvas.onwheel = (event) => {
    event.preventDefault()
    const amount = event.deltaY > 0 ? -1 : 1
    send(module.DeviceEvent.wheelRotations(true, amount, module.RotationUnit.Pixel))
  }
  canvas.oncontextmenu = (event) => event.preventDefault()
  canvas.onpaste = (event) => {
    const text = event.clipboardData?.getData('text')
    if (!text) return
    event.preventDefault()
    const data = new module.ClipboardData()
    data.addText('text/plain', text)
    void current.onClipboardPaste(data)
  }
}

async function connect(): Promise<void> {
  if (disposed || !hostId.value || !host.value || !screenEl.value || loadError.value) return
  detach()
  status.value = 'connecting'
  statusDetail.value = t('hosts.terminal.rdpConnecting')
  const canvas = screenEl.value
  try {
    const module = await loadRdpWasm()
    await module.default()
    module.setup('warn')
    const builder = new module.SessionBuilder()
    builder.username(username.value.trim())
    builder.password(password.value)
    builder.destination(formatHostPort(host.value.address, host.value.port))
    builder.proxyAddress(hostWebSocketURL(hostId.value, 'rdp'))
    // GPF authenticates the WebSocket at the management layer; the token is a
    // non-empty protocol placeholder and never a stored secret.
    // GPF 在管理面认证 WebSocket；该令牌只是非空协议占位，绝不是持久化机密。
    builder.authToken('gpf')
    const size = desiredSize()
    builder.desktopSize(new module.DesktopSize(size.width, size.height))
    builder.renderCanvas(canvas)
    builder.setCursorStyleCallbackContext(canvas)
    builder.setCursorStyleCallback((kind, data, hotspotX, hotspotY) => {
      try {
        if (kind === 'hidden') {
          canvas.style.cursor = 'none'
        } else if (kind === 'url' && data) {
          canvas.style.cursor = `url("${data}") ${hotspotX || 0} ${hotspotY || 0}, default`
        } else {
          canvas.style.cursor = 'default'
        }
      } catch {
        canvas.style.cursor = 'default'
      }
    })
    builder.extension(new module.Extension('enable_credssp', true))
    builder.remoteClipboardChangedCallback((data) => {
      try {
        if (data.isEmpty()) return
        for (const item of data.items()) {
          if (item.mimeType().startsWith('text/plain')) {
            const value = item.value()
            if (typeof value === 'string') void navigator.clipboard.writeText(value).catch(() => {})
          }
        }
      } catch {
        // Clipboard is optional. | 剪贴板为可选项。
      }
    })
    builder.forceClipboardUpdateCallback(async () => {
      try {
        const text = await navigator.clipboard.readText()
        if (session) {
          const data = new module.ClipboardData()
          data.addText('text/plain', text || '')
          await session.onClipboardPaste(data)
        }
      } catch {
        // Clipboard is optional. | 剪贴板为可选项。
      }
    })
    builder.canvasResizedCallback((next) => {
      canvas.width = next.width
      canvas.height = next.height
    })
    const current = await builder.connect()
    if (disposed) {
      current.shutdown()
      return
    }
    session = current
    password.value = ''
    setupInput(canvas, current, module)
    status.value = 'connected'
    statusDetail.value = t('hosts.terminal.rdpConnected')
    canvas.focus()
    void current
      .run()
      .then(() => {
        if (session !== current) return
        status.value = 'disconnected'
        statusDetail.value = t('hosts.terminal.rdpDisconnected')
      })
      .catch((cause: unknown) => {
        if (session !== current) return
        status.value = 'error'
        statusDetail.value = cause instanceof Error ? cause.message : t('hosts.terminal.rdpFailed')
      })
  } catch (cause) {
    status.value = 'error'
    statusDetail.value = cause instanceof Error ? cause.message : t('hosts.terminal.rdpFailed')
  }
}

function disconnect(): void {
  detach()
  status.value = 'disconnected'
  statusDetail.value = t('hosts.terminal.rdpDisconnected')
}

async function toggleFullscreen(): Promise<void> {
  if (!pageEl.value) return
  try {
    if (document.fullscreenElement) await document.exitFullscreen()
    else await pageEl.value.requestFullscreen()
  } catch {
    // Fullscreen can be denied by browser policy. | 浏览器策略可能拒绝全屏。
  }
  screenEl.value?.focus()
}

function onFullscreenChange(): void {
  fullscreen.value = Boolean(pageEl.value && document.fullscreenElement === pageEl.value)
}

function goBack(): void {
  void router.push({ name: 'hosts' })
}

async function retryLoad(): Promise<void> {
  await loadHost()
}

onMounted(async () => {
  window.addEventListener('fullscreenchange', onFullscreenChange)
  await loadHost()
})

watch(hostId, async (next) => {
  if (disposed || !next) return
  detach()
  password.value = ''
  username.value = ''
  status.value = 'idle'
  statusDetail.value = ''
  await loadHost()
})

onBeforeUnmount(() => {
  disposed = true
  window.removeEventListener('fullscreenchange', onFullscreenChange)
  detach()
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
          {{ host?.name ?? (hostLoading ? t('hosts.terminal.loadingHost') : t('hosts.terminal.rdpTitle')) }}
        </h1>
        <p class="mono truncate text-[11px] text-white/50">
          {{ host ? formatHostPort(host.address, host.port) : '—' }}
        </p>
      </div>

      <span class="inline-flex">
        <AppBadge :tone="statusTone" dot>{{ statusLabel }}</AppBadge>
      </span>

      <div class="flex items-center gap-1.5">
        <AppButton v-if="active" size="sm" variant="secondary" @click="disconnect">
          <Icon name="lucide:unplug" :size="15" />
          <span class="hidden sm:inline">{{ t('hosts.terminal.rdpDisconnect') }}</span>
          <span class="sr-only sm:hidden">{{ t('hosts.terminal.rdpDisconnect') }}</span>
        </AppButton>
        <AppButton v-else size="sm" variant="secondary" :disabled="hostLoading || Boolean(loadError) || status === 'connecting'" @click="connect">
          <Icon name="lucide:plug-zap" :size="15" />
          <span class="hidden sm:inline">{{ t('hosts.terminal.rdpConnect') }}</span>
          <span class="sr-only sm:hidden">{{ t('hosts.terminal.rdpConnect') }}</span>
        </AppButton>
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

    <div class="relative min-h-0 flex-1 bg-black">
      <canvas ref="screenEl" class="h-full w-full object-contain" role="region" :aria-label="t('hosts.terminal.rdpAria')" tabindex="0" />

      <div v-if="!active" class="absolute inset-0 z-10 flex items-center justify-center overflow-y-auto bg-[#0b1213]/95 p-4 sm:p-6">
        <form class="surface-card w-full max-w-sm space-y-4 p-5" @submit.prevent="connect">
          <div class="flex items-center gap-3">
            <span class="flex h-10 w-10 items-center justify-center rounded-[10px] bg-surface-2 text-primary">
              <Icon name="lucide:monitor" :size="19" />
            </span>
            <div class="min-w-0">
              <p class="text-sm font-semibold text-foreground">{{ t('hosts.terminal.rdpTitle') }}</p>
              <p class="mono truncate text-[11px] text-subtle">{{ host ? formatHostPort(host.address, host.port) : '—' }}</p>
            </div>
          </div>

          <template v-if="loadError">
            <EmptyState icon="lucide:circle-exclamation-point" :title="t('hosts.terminal.hostLoadFailed')" :description="loadError">
              <div class="flex gap-2">
                <AppButton size="sm" variant="secondary" @click="retryLoad">{{ t('common.retry') }}</AppButton>
                <AppButton size="sm" variant="ghost" @click="goBack">{{ t('hosts.terminal.back') }}</AppButton>
              </div>
            </EmptyState>
          </template>

          <template v-else>
            <p class="text-xs leading-5 text-muted">{{ t('hosts.terminal.rdpHint') }}</p>
            <AppInput id="rdp-username" v-model="username" :label="t('hosts.terminal.rdpUsername')" autocomplete="username" mono />
            <AppInput
              id="rdp-password"
              v-model="password"
              :label="t('hosts.terminal.rdpPassword')"
              :placeholder="t('hosts.terminal.rdpPasswordPlaceholder')"
              :hint="t('hosts.terminal.rdpPasswordHint')"
              type="password"
              autocomplete="current-password"
            />
            <p v-if="overlayMessage" class="text-xs leading-5" :class="status === 'error' ? 'text-danger' : 'text-muted'" role="status">
              {{ overlayMessage }}
            </p>
            <div class="flex gap-2">
              <AppButton type="submit" variant="primary" :disabled="hostLoading || status === 'connecting'">
                <Icon name="lucide:play" :size="15" />
                {{ status === 'connecting' ? t('hosts.terminal.statusConnecting') : t('hosts.terminal.rdpConnect') }}
              </AppButton>
              <AppButton variant="ghost" @click="goBack">{{ t('hosts.terminal.back') }}</AppButton>
            </div>
          </template>
        </form>
      </div>
    </div>

    <footer class="flex flex-wrap items-center justify-between gap-2 border-t border-white/10 px-3 py-2 text-[11px] text-white/50 sm:px-5">
      <span role="status" aria-live="polite" class="min-w-0 truncate">{{ statusDetail || statusLabel }}</span>
      <span class="mono text-white/50">RDP · IronRDP WASM</span>
    </footer>
  </section>
</template>