<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useDocumentVisibility, useIntervalFn, useStorage } from '@vueuse/core'
import AppBadge from '@/components/ui/primitives/AppBadge.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppSwitch from '@/components/ui/primitives/AppSwitch.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import { api } from '@/api/client'
import { formatHostPort } from '@/features/hosts/hostUtils'
import { pushToast } from '@/composables/useToast'
import { formatBytes, formatDateTime, formatDurationNs, formatNumber, percentWidth } from '@/composables/useFormat'
import type { BackendDiagnostics, DiagnosticsData, ProtocolTraffic, RuleTrafficSummary } from '@/types'

const { t, locale } = useI18n()
const router = useRouter()
const visibility = useDocumentVisibility()
const locateOnly = useStorage('gpf.locateOnly', false)

const data = ref<DiagnosticsData | null>(null)
const loading = ref(false)
const error = ref('')
const inFlight = ref(false)

const runtimeCards = computed(() => {
  const runtime = data.value?.runtime
  if (!runtime) return []
  return [
    { label: t('diagnostics.goroutines'), value: formatNumber(runtime.goroutines), icon: 'lucide:braces' },
    { label: t('diagnostics.heapAlloc'), value: formatBytes(runtime.heap_alloc_bytes), icon: 'lucide:memory-stick' },
    { label: t('diagnostics.heapInuse'), value: formatBytes(runtime.heap_inuse_bytes), icon: 'lucide:database' },
    { label: t('diagnostics.gcCount'), value: formatNumber(runtime.num_gc), icon: 'lucide:recycle' },
    { label: t('diagnostics.gcPause'), value: formatDurationNs(runtime.pause_total_ns), icon: 'lucide:timer' },
    { label: t('diagnostics.threads'), value: formatNumber(runtime.threads_live), icon: 'lucide:cpu' },
  ]
})

const protocolRows = computed(() => {
  const protocols = data.value?.manager.protocols
  if (!protocols) return []
  const rows: Array<{ key: string; label: string; traffic: ProtocolTraffic; tone: string }> = [
    { key: 'tcp', label: 'TCP', traffic: protocols.tcp, tone: 'fill-primary' },
    { key: 'udp', label: 'UDP', traffic: protocols.udp, tone: 'fill-info' },
    { key: 'http', label: 'HTTP', traffic: protocols.http, tone: 'fill-warning' },
    { key: 'https', label: 'HTTPS', traffic: protocols.https, tone: 'fill-success' },
  ]
  return rows.filter((row) => row.traffic && (row.traffic.configured_rules > 0 || row.traffic.active_forwarders > 0))
})

const health = computed(() => {
  const ruleHealth = data.value?.manager.rule_health ?? { active: 0, inactive: 0, error: 0 }
  const total = ruleHealth.active + ruleHealth.inactive + ruleHealth.error
  return { ...ruleHealth, total }
})

const hotRules = computed<RuleTrafficSummary[]>(() => data.value?.manager.hot_rules ?? [])
const currentErrors = computed(() => data.value?.manager.errors ?? [])
const backends = computed<BackendDiagnostics[]>(() => data.value?.manager.backends ?? [])

interface TopItem {
  id: string
  name: string
  value: string
}

const topLists = computed<Array<{ title: string; items: TopItem[] }>>(() => [
  {
    title: t('diagnostics.topActive'),
    items: (data.value?.manager.top_active_rules ?? []).map((row) => ({
      id: row.id,
      name: row.name,
      value: t('diagnostics.connCount', { count: row.active_conns }),
    })),
  },
  {
    title: t('diagnostics.topTraffic'),
    items: (data.value?.manager.top_traffic_rules ?? []).map((row) => ({
      id: row.id,
      name: row.name,
      value: formatBytes(row.total_bytes),
    })),
  },
  {
    title: t('diagnostics.topErrors'),
    items: (data.value?.manager.top_error_rules ?? []).map((row) => ({
      id: row.id,
      name: row.name,
      value: t('diagnostics.errorCountValue', { count: row.error_count }),
    })),
  },
])

function maxConfigured(): number {
  return Math.max(1, ...protocolRows.value.map((row) => row.traffic.configured_rules))
}

async function load(background = false): Promise<void> {
  if (inFlight.value) return
  inFlight.value = true
  if (!background) loading.value = true
  error.value = ''
  try {
    data.value = await api.diagnostics()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : t('diagnostics.loadFailed')
  } finally {
    loading.value = false
    inFlight.value = false
  }
}

function locate(rule: RuleTrafficSummary | { id: string }): void {
  void router.push({ path: '/', query: { focus: rule.id, locate: locateOnly.value ? '1' : '0' } })
}

async function copyJSON(): Promise<void> {
  if (!data.value) return
  const text = JSON.stringify(data.value, null, 2)
  try {
    await navigator.clipboard.writeText(text)
    pushToast('success', t('toast.copied'))
  } catch {
    pushToast('danger', t('toast.copyFailed'))
  }
}

function downloadJSON(): void {
  if (!data.value) return
  const blob = new Blob([JSON.stringify(data.value, null, 2)], { type: 'application/json;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  const stamp = (data.value.timestamp || new Date().toISOString()).replace(/[.:]/g, '-')
  link.href = url
  link.download = `diagnostics-${stamp}.json`
  document.body.appendChild(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  pushToast('success', t('toast.downloaded'))
}

useIntervalFn(
  () => {
    if (visibility.value === 'visible') void load(true)
  },
  5000,
  { immediate: false },
)

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="mx-auto max-w-[1500px] space-y-6">
    <header class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-foreground">{{ t('diagnostics.title') }}</h1>
        <p class="mt-1 text-sm text-muted">{{ t('diagnostics.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <AppSwitch id="diagnostics-locate" v-model="locateOnly" :label="t('diagnostics.locateOnly')" />
        <AppButton size="sm" variant="secondary" :loading="loading" @click="load()">
          <Icon v-if="!loading" name="lucide:refresh-cw" :size="16" />
          {{ t('common.refresh') }}
        </AppButton>
        <AppButton size="sm" variant="secondary" :disabled="!data" @click="copyJSON">
          <Icon name="lucide:copy" :size="16" />
          {{ t('diagnostics.exportCopy') }}
        </AppButton>
        <AppButton size="sm" variant="secondary" :disabled="!data" @click="downloadJSON">
          <Icon name="lucide:download" :size="16" />
          {{ t('diagnostics.exportDownload') }}
        </AppButton>
      </div>
    </header>

    <div v-if="error" class="flex items-center gap-2 rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft px-4 py-3 text-sm text-danger" role="alert">
      <Icon name="lucide:circle-exclamation-point" :size="16" />
      <span class="flex-1">{{ error }}</span>
      <AppButton size="sm" variant="secondary" @click="load()">{{ t('common.retry') }}</AppButton>
    </div>

    <div v-if="loading && !data" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
      <div v-for="index in 6" :key="index" class="surface-card h-24 animate-pulse bg-surface-2" />
    </div>

    <EmptyState v-else-if="!data" icon="lucide:activity" :title="t('diagnostics.empty')" />

    <template v-else>
      <section class="grid gap-4 xl:grid-cols-[1.4fr_1fr]">
        <div class="surface-card p-5">
          <div class="flex items-center justify-between">
            <h2 class="text-sm font-semibold text-foreground">{{ t('diagnostics.runtime') }}</h2>
            <span class="mono text-[11px] text-subtle">{{ formatDateTime(data.timestamp, locale) }}</span>
          </div>
          <div class="mt-4 grid grid-cols-2 gap-3 md:grid-cols-3">
            <div v-for="card in runtimeCards" :key="card.label" class="rounded-[var(--radius-control)] border border-border bg-surface-2/50 p-3">
              <div class="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wide text-subtle">
                <Icon :name="card.icon" :size="13" />
                {{ card.label }}
              </div>
              <p class="mono mt-2 text-base font-semibold text-foreground">{{ card.value }}</p>
            </div>
          </div>
          <div class="mt-4 flex flex-wrap gap-x-6 gap-y-1 text-[11px] text-subtle">
            <span>{{ t('diagnostics.cpus') }}: <span class="mono">{{ data.runtime.num_cpu }} / {{ data.runtime.gomaxprocs }}</span></span>
            <span>{{ t('diagnostics.memory') }}: <span class="mono">{{ formatBytes(data.runtime.memory_available_bytes) }} / {{ formatBytes(data.runtime.memory_total_bytes) }}</span></span>
            <span>{{ t('diagnostics.poolRejected') }}: <span class="mono">{{ formatNumber(data.manager.rejected_conns) }}</span></span>
            <span>{{ t('diagnostics.dropped') }}: <span class="mono">{{ formatNumber(data.manager.dropped_packets) }}</span></span>
          </div>
        </div>

        <div class="space-y-4">
          <div class="surface-card p-5">
            <h2 class="text-sm font-semibold text-foreground">{{ t('diagnostics.health') }}</h2>
            <div class="mt-4 space-y-3">
              <div
                v-for="item in [
                  { key: 'active', value: health.active, tone: 'fill-success' },
                  { key: 'inactive', value: health.inactive, tone: 'fill-subtle' },
                  { key: 'error', value: health.error, tone: 'fill-danger' },
                ]" :key="item.key"
              >
                <div class="mb-1 flex items-center justify-between text-xs">
                  <span class="text-muted">{{ t(`status.${item.key}`) }}</span>
                  <span class="mono text-foreground">{{ item.value }} <span class="text-subtle">/ {{ health.total }}</span></span>
                </div>
                <svg viewBox="0 0 100 5" preserveAspectRatio="none" class="h-1.5 w-full" aria-hidden="true">
                  <rect width="100" height="5" rx="2.5" class="fill-surface-2" />
                  <rect :width="percentWidth(item.value, health.total)" height="5" rx="2.5" :class="item.tone" />
                </svg>
              </div>
            </div>
          </div>

          <div class="surface-card p-5">
            <div class="flex items-center justify-between">
              <h2 class="text-sm font-semibold text-foreground">{{ t('diagnostics.pool') }}</h2>
              <span class="mono text-[11px] text-subtle">{{ data.pool.running }}/{{ data.pool.cap }}</span>
            </div>
            <div class="mt-3 grid grid-cols-3 gap-2 text-center">
              <div class="rounded-[var(--radius-control)] bg-surface-2/60 p-2">
                <p class="mono text-sm font-semibold text-foreground">{{ data.pool.running }}</p>
                <p class="text-[10px] text-subtle">{{ t('diagnostics.poolRunning') }}</p>
              </div>
              <div class="rounded-[var(--radius-control)] bg-surface-2/60 p-2">
                <p class="mono text-sm font-semibold text-foreground">{{ data.pool.free }}</p>
                <p class="text-[10px] text-subtle">{{ t('diagnostics.poolFree') }}</p>
              </div>
              <div class="rounded-[var(--radius-control)] bg-surface-2/60 p-2">
                <p class="mono text-sm font-semibold text-foreground">{{ data.pool.queued }}</p>
                <p class="text-[10px] text-subtle">{{ t('diagnostics.poolQueued') }}</p>
              </div>
            </div>
          </div>
        </div>
      </section>

      <section class="surface-card p-5">
        <h2 class="text-sm font-semibold text-foreground">{{ t('diagnostics.protocols') }}</h2>
        <div v-if="protocolRows.length === 0" class="mt-4 text-sm text-subtle">{{ t('diagnostics.poolEmpty') }}</div>
        <div v-else class="mt-4 grid gap-4 md:grid-cols-2">
          <article v-for="row in protocolRows" :key="row.key" class="rounded-[var(--radius-control)] border border-border p-4">
            <div class="flex items-center justify-between">
              <AppBadge tone="neutral">{{ row.label }}</AppBadge>
              <span class="mono text-xs text-muted">{{ row.traffic.configured_rules }} / {{ row.traffic.active_forwarders }}</span>
            </div>
            <svg viewBox="0 0 100 6" preserveAspectRatio="none" class="mt-3 h-2 w-full" aria-hidden="true">
              <rect width="100" height="6" rx="3" class="fill-surface-2" />
              <rect :width="percentWidth(row.traffic.configured_rules, maxConfigured())" height="6" rx="3" :class="row.tone" />
            </svg>
            <div class="mt-2 flex justify-between text-[11px] text-subtle">
              <span>{{ t('diagnostics.forwarders') }} <span class="mono text-foreground">{{ row.traffic.active_forwarders }}</span></span>
              <span>{{ formatBytes(row.traffic.bytes_in + row.traffic.bytes_out) }}</span>
            </div>
          </article>
        </div>
      </section>

      <section v-if="backends.length > 0" class="surface-card overflow-hidden">
        <div class="flex items-center justify-between border-b border-border px-5 py-4">
          <h2 class="text-sm font-semibold text-foreground">{{ t('diagnostics.backends') }}</h2>
          <span class="mono text-[11px] text-subtle">{{ backends.length }}</span>
        </div>
        <div class="overflow-x-auto">
          <table class="w-full min-w-[760px] text-sm">
            <thead class="bg-surface-2/60">
              <tr>
                <th class="table-head px-5 py-2.5" scope="col">{{ t('diagnostics.backendRule') }}</th>
                <th class="table-head px-3 py-2.5" scope="col">{{ t('diagnostics.backendAddress') }}</th>
                <th class="table-head px-3 py-2.5" scope="col">{{ t('diagnostics.backendHealth') }}</th>
                <th class="table-head px-3 py-2.5 text-right" scope="col">{{ t('diagnostics.backendInflight') }}</th>
                <th class="table-head px-3 py-2.5 text-right" scope="col">{{ t('diagnostics.backendFailures') }}</th>
                <th class="table-head px-5 py-2.5" scope="col">{{ t('diagnostics.backendLastError') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="backend in backends" :key="backend.backend_id" class="border-t border-border">
                <td class="px-5 py-2.5">
                  <p class="truncate font-medium text-foreground">{{ backend.rule_name || backend.rule_id }}</p>
                  <p class="mono text-[10px] text-subtle">{{ backend.name || backend.backend_id }}</p>
                </td>
                <td class="mono px-3 py-2.5 text-xs text-muted">{{ formatHostPort(backend.address, backend.port) }}</td>
                <td class="px-3 py-2.5">
                  <AppBadge :tone="backend.enabled ? (backend.healthy ? 'success' : 'danger') : 'neutral'">
                    {{ backend.enabled ? (backend.healthy ? t('diagnostics.backendHealthy') : t('diagnostics.backendDown')) : t('diagnostics.backendDisabled') }}
                  </AppBadge>
                </td>
                <td class="mono px-3 py-2.5 text-right text-xs text-muted">{{ backend.inflight }}</td>
                <td class="mono px-3 py-2.5 text-right text-xs text-muted">{{ backend.failures }}</td>
                <td class="max-w-[280px] truncate px-5 py-2.5 text-xs text-danger" :title="backend.last_error">{{ backend.last_error || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="grid gap-4 xl:grid-cols-2">
        <div class="surface-card p-5">
          <h2 class="text-sm font-semibold text-foreground">{{ t('diagnostics.hotRules') }}</h2>
          <EmptyState v-if="hotRules.length === 0" icon="lucide:flame" :title="t('diagnostics.empty')" />
          <ul v-else class="mt-3 divide-y divide-border">
            <li v-for="rule in hotRules" :key="rule.id" class="flex items-center gap-3 py-2.5">
              <button type="button" class="min-w-0 flex-1 text-left" @click="locate(rule)">
                <p class="truncate text-sm font-medium text-foreground hover:text-primary">{{ rule.name }}</p>
                <p class="mono text-[11px] text-subtle">{{ rule.listen_addr }}:{{ rule.listen_port }} · {{ formatBytes(rule.total_bytes) }}</p>
              </button>
              <span class="mono text-xs text-info">{{ rule.active_conns }}</span>
              <button type="button" class="icon-button" :aria-label="t('diagnostics.locate')" :title="t('diagnostics.locate')" @click="locate(rule)">
                <Icon name="lucide:locate-fixed" :size="15" />
              </button>
            </li>
          </ul>
        </div>

        <div class="surface-card p-5">
          <h2 class="text-sm font-semibold text-foreground">{{ t('diagnostics.errors') }}</h2>
          <EmptyState v-if="currentErrors.length === 0" icon="lucide:shield-check" :title="t('diagnostics.empty')" />
          <ul v-else class="mt-3 divide-y divide-border">
            <li v-for="rule in currentErrors" :key="rule.id" class="flex items-start gap-3 py-2.5">
              <Icon name="lucide:triangle-exclamation-point" :size="15" class="mt-0.5 text-danger" />
              <button type="button" class="min-w-0 flex-1 text-left" @click="locate(rule)">
                <p class="truncate text-sm font-medium text-foreground hover:text-primary">{{ rule.name }}</p>
                <p class="mt-0.5 line-clamp-2 text-[11px] text-danger">{{ rule.error }}</p>
                <p class="mt-0.5 text-[10px] text-subtle">{{ t('diagnostics.lastError') }} {{ formatDateTime(rule.last_error_at, locale) }} · {{ t('diagnostics.errorCount') }} {{ rule.error_count }}</p>
              </button>
            </li>
          </ul>
        </div>
      </section>

      <section class="grid gap-4 xl:grid-cols-3">
        <div v-for="group in topLists" :key="group.title" class="surface-card p-5">
          <h2 class="text-sm font-semibold text-foreground">{{ group.title }}</h2>
          <EmptyState v-if="group.items.length === 0" icon="lucide:list" :title="t('diagnostics.empty')" />
          <ol v-else class="mt-3 space-y-2">
            <li v-for="(item, index) in group.items" :key="item.id" class="flex items-center gap-2 text-sm">
              <span class="mono w-4 text-[11px] text-subtle">{{ index + 1 }}</span>
              <button type="button" class="min-w-0 flex-1 truncate text-left text-foreground hover:text-primary" @click="locate(item)">
                {{ item.name }}
              </button>
              <span class="mono text-[11px] text-muted">{{ item.value }}</span>
            </li>
          </ol>
        </div>
      </section>

      <p class="text-center text-[11px] text-subtle">{{ t('diagnostics.autoRefresh') }} · {{ t('diagnostics.timestamp') }} {{ formatDateTime(data.timestamp, locale) }}</p>
    </template>
  </div>
</template>