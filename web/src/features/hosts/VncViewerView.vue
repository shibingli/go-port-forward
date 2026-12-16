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
import { loadVncWasm, vncKeysym, type VncHandle, type VncModule } from '@/features/hosts/remoteWasm'
import { useHostsStore } from '@/stores/hosts'
import type { HostView } from '@/types'

type VncStatus = 'idle' | 'connecting' | 'connected' | 'disconnected' | 'error'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const store = useHostsStore()

const host = ref<HostView | null>(null)
const hostLoading = ref(true)
const loadError = ref('')
const status = ref<VncStatus>('idle')
const statusDetail = ref('')
const password = ref('')
const screenEl = ref<HTMLCanvasElement | null>(null)
const pageEl = ref<HTMLElement | null>(null)
const fullscreen = ref(false)
let vnc: VncHandle | null = null
let disposed = false
let buttons = 0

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
  if (status.value === 'idle') return t('hosts.terminal.vncIdle')
  return statusDetail.value
})

async function loadHost(): Promise<void> {
  hostLoading.value = true
  loadError.value = ''
  try {
    host.value = await store.fetchHost(hostId.value)
    if (host.value.protocol !== 'vnc') {
      loadError.value = t('hosts.terminal.wrongProtocolVnc')
      return
    }
  } catch (cause) {
    loadError.value = cause instanceof Error ? cause.message : t('hosts.terminal.hostLoadFailed')
  } finally {
    hostLoading.value = false
  }
}

function detach(): void {
  const current = vnc
  vnc = null
  buttons = 0
  if (!current) return
  try {
    current.disconnect()
  } catch {
    // Ignore teardown races. | 忽略销毁时的竞态。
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

function drawRaw(context: CanvasRenderingContext2D, x: number, y: number, width: number, height: number, data: Uint8Array): void {
  if (data.length !== width * height * 4) return
  const pixels = new Uint8ClampedArray(data)
  // Some RFB servers ignore SetPixelFormat and return alpha=0 with 32bpp BGRX.
  // Desktops are opaque, so force alpha to avoid an all-black canvas.
  // 部分 RFB 服务端忽略 SetPixelFormat，返回 alpha=0 的 32bpp BGRX；
  // 桌面本身不透明，强制 alpha 可避免整屏黑。
  for (let index = 3; index < pixels.length; index += 4) {
    pixels[index] = 255
  }
  context.putImageData(new ImageData(pixels, width, height), x, y)
}

function setupInput(canvas: HTMLCanvasElement, client: VncHandle): void {
  canvas.tabIndex = 0
  const pointer = (event: MouseEvent): void => {
    const rect = canvas.getBoundingClientRect()
    if (!rect.width || !rect.height) return
    const x = Math.round(((event.clientX - rect.left) * canvas.width) / rect.width)
    const y = Math.round(((event.clientY - rect.top) * canvas.height) / rect.height)
    void client.send_pointer(x, y, buttons)
  }
  canvas.onkeydown = (event) => {
    const code = vncKeysym(event)
    if (code === null) return
    event.preventDefault()
    void client.send_key(code, true)
  }
  canvas.onkeyup = (event) => {
    const code = vncKeysym(event)
    if (code === null) return
    event.preventDefault()
    void client.send_key(code, false)
  }
  canvas.onmousemove = pointer
  canvas.onmousedown = (event) => {
    event.preventDefault()
    canvas.focus()
    buttons |= 1 << event.button
    pointer(event)
  }
  canvas.onmouseup = (event) => {
    buttons &= ~(1 << event.button)
    pointer(event)
  }
  canvas.onwheel = (event) => {
    event.preventDefault()
    const button = event.deltaY > 0 ? 16 : 8
    void client.send_pointer(Math.round(canvas.width / 2), Math.round(canvas.height / 2), buttons | button)
    void client.send_pointer(Math.round(canvas.width / 2), Math.round(canvas.height / 2), buttons)
  }
  canvas.oncontextmenu = (event) => event.preventDefault()
  canvas.onpaste = (event) => {
    const text = event.clipboardData?.getData('text')
    if (!text) return
    event.preventDefault()
    void client.send_text(text)
  }
}

async function connect(): Promise<void> {
  if (disposed || !hostId.value || !screenEl.value || loadError.value) return
  detach()
  status.value = 'connecting'
  statusDetail.value = t('hosts.terminal.vncConnecting')
  const canvas = screenEl.value
  try {
    const module: VncModule = await loadVncWasm()
    await module.default()
    if (disposed) return
    const context = canvas.getContext('2d')
    if (!context) throw new Error(t('hosts.terminal.vncConnectionFailed'))
    const client = await module.start(
      hostWebSocketURL(hostId.value, 'vnc'),
      'gpf',
      password.value,
      (width, height) => {
        canvas.width = width
        canvas.height = height
        const next = canvas.getContext('2d')
        if (next) {
          next.fillStyle = '#000'
          next.fillRect(0, 0, width, height)
        }
      },
      (x, y, width, height, data) => drawRaw(context, x, y, width, height, data),
      (dx, dy, dw, dh, sx, sy) => {
        try {
          context.drawImage(canvas, sx, sy, dw, dh, dx, dy, dw, dh)
        } catch {
          // Ignore copy-rect races. | 忽略 CopyRect 竞态。
        }
      },
      (x, y, width, height, data) => {
        const blob = new Blob([new Uint8Array(data).buffer as ArrayBuffer], { type: 'image/jpeg' })
        createImageBitmap(blob)
          .then((bitmap) => context.drawImage(bitmap, x, y, width, height))
          .catch(() => {})
      },
      (text) => {
        if (text) void navigator.clipboard.writeText(text).catch(() => {})
      },
      (message) => {
        if (disposed) return
        status.value = 'error'
        statusDetail.value = message || t('hosts.terminal.vncUnexpected')
      },
    )
    if (disposed) {
      client.disconnect()
      return
    }
    vnc = client
    password.value = ''
    setupInput(canvas, client)
    status.value = 'connected'
    statusDetail.value = t('hosts.terminal.vncConnected')
    canvas.focus()
  } catch (cause) {
    status.value = 'error'
    statusDetail.value = cause instanceof Error ? cause.message : t('hosts.terminal.vncConnectionFailed')
  }
}

function disconnect(): void {
  detach()
  status.value = 'disconnected'
  statusDetail.value = t('hosts.terminal.vncDisconnected')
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
          {{ host?.name ?? (hostLoading ? t('hosts.terminal.loadingHost') : t('hosts.terminal.vncTitle')) }}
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
          <span class="hidden sm:inline">{{ t('hosts.terminal.vncDisconnect') }}</span>
          <span class="sr-only sm:hidden">{{ t('hosts.terminal.vncDisconnect') }}</span>
        </AppButton>
        <AppButton v-else size="sm" variant="secondary" :disabled="hostLoading || Boolean(loadError) || status === 'connecting'" @click="connect">
          <Icon name="lucide:plug-zap" :size="15" />
          <span class="hidden sm:inline">{{ t('hosts.terminal.vncConnect') }}</span>
          <span class="sr-only sm:hidden">{{ t('hosts.terminal.vncConnect') }}</span>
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
      <canvas ref="screenEl" class="h-full w-full object-contain" role="region" :aria-label="t('hosts.terminal.vncAria')" tabindex="0" />

      <div v-if="!active" class="absolute inset-0 z-10 flex items-center justify-center overflow-y-auto bg-[#0b1213]/95 p-4 sm:p-6">
        <form class="surface-card w-full max-w-sm space-y-4 p-5" @submit.prevent="connect">
          <div class="flex items-center gap-3">
            <span class="flex h-10 w-10 items-center justify-center rounded-[10px] bg-surface-2 text-primary">
              <Icon name="lucide:monitor" :size="19" />
            </span>
            <div class="min-w-0">
              <p class="text-sm font-semibold text-foreground">{{ t('hosts.terminal.vncTitle') }}</p>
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
            <p class="text-xs leading-5 text-muted">{{ t('hosts.terminal.vncHint') }}</p>
            <input
              type="text"
              class="sr-only"
              name="username"
              autocomplete="username"
              tabindex="-1"
              aria-hidden="true"
              :value="host?.username ?? ''"
            />
            <AppInput
              id="vnc-password"
              v-model="password"
              :label="t('hosts.terminal.vncPassword')"
              :placeholder="t('hosts.terminal.vncPasswordPlaceholder')"
              :hint="t('hosts.terminal.vncPasswordHint')"
              type="password"
              autocomplete="current-password"
            />
            <p v-if="overlayMessage" class="text-xs leading-5" :class="status === 'error' ? 'text-danger' : 'text-muted'" role="status">
              {{ overlayMessage }}
            </p>
            <div class="flex gap-2">
              <AppButton type="submit" variant="primary" :disabled="hostLoading || status === 'connecting'">
                <Icon name="lucide:play" :size="15" />
                {{ status === 'connecting' ? t('hosts.terminal.statusConnecting') : t('hosts.terminal.vncConnect') }}
              </AppButton>
              <AppButton variant="ghost" @click="goBack">{{ t('hosts.terminal.back') }}</AppButton>
            </div>
          </template>
        </form>
      </div>
    </div>

    <footer class="flex flex-wrap items-center justify-between gap-2 border-t border-white/10 px-3 py-2 text-[11px] text-white/50 sm:px-5">
      <span role="status" aria-live="polite" class="min-w-0 truncate">{{ statusDetail || statusLabel }}</span>
      <span class="mono text-white/50">{{ t('hosts.terminal.rfbLabel') }}</span>
    </footer>
  </section>
</template>