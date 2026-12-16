<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core'
import AppBadge from '@/components/ui/primitives/AppBadge.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import RuleFormDrawer from '@/features/rules/RuleFormDrawer.vue'
import WslImportModal from '@/features/wsl/WslImportModal.vue'
import { useRulesStore } from '@/stores/rules'
import { api, consumeMessage } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'
import { pushToast } from '@/composables/useToast'
import { formatBytes, formatDateTime, formatNumber } from '@/composables/useFormat'
import type { ForwardRule, RuleStatus } from '@/types'

const { t } = useI18n()
const route = useRoute()
const store = useRulesStore()
const { confirmAction } = useConfirm()
const visibility = useDocumentVisibility()

const search = ref('')
const formOpen = ref(false)
const editing = ref<ForwardRule | null>(null)
const wslOpen = ref(false)
const showWsl = ref(false)
const focusedRuleID = ref('')

const filteredRules = computed(() => {
  const query = search.value.trim().toLowerCase()
  if (!query) return store.rules
  return store.rules.filter((rule) =>
    [rule.name, rule.comment, rule.target_addr, String(rule.listen_port), String(rule.target_port)]
      .join(' ')
      .toLowerCase()
      .includes(query),
  )
})

const cards = computed(() => [
  { label: t('dashboard.rules'), value: formatNumber(store.stats.total_rules), icon: 'lucide:route', tone: 'text-primary' },
  { label: t('dashboard.active'), value: formatNumber(store.stats.active_rules), icon: 'lucide:play', tone: 'text-success' },
  { label: t('dashboard.errors'), value: formatNumber(store.stats.error_rules), icon: 'lucide:triangle-exclamation-point', tone: 'text-danger' },
  { label: t('dashboard.connections'), value: formatNumber(store.stats.active_conns), icon: 'lucide:cable', tone: 'text-info' },
  { label: t('dashboard.trafficIn'), value: formatBytes(store.stats.total_bytes_in), icon: 'lucide:arrow-down-to-line', tone: 'text-success' },
  { label: t('dashboard.trafficOut'), value: formatBytes(store.stats.total_bytes_out), icon: 'lucide:arrow-up-from-line', tone: 'text-warning' },
])

function statusTone(status: RuleStatus): 'success' | 'neutral' | 'danger' {
  if (status === 'active') return 'success'
  if (status === 'error') return 'danger'
  return 'neutral'
}

function statusLabel(status: RuleStatus): string {
  return t(`status.${status}`)
}

const tlsStateKeys: Record<string, string> = {
  static: 'tls.static',
  acme: 'tls.acme',
  'self-signed': 'tls.selfSigned',
  temporary: 'tls.temporary',
}

function tlsStateLabel(state: string | undefined): string {
  return state ? t(tlsStateKeys[state] ?? 'tls.static') : ''
}

function protocolTone(protocol: string): 'primary' | 'info' | 'warning' | 'neutral' {
  if (protocol === 'tcp') return 'primary'
  if (protocol === 'udp') return 'info'
  if (protocol === 'http' || protocol === 'https') return 'warning'
  return 'neutral'
}

function openCreate(): void {
  editing.value = null
  formOpen.value = true
}

function openEdit(rule: ForwardRule): void {
  editing.value = rule
  formOpen.value = true
}

async function refresh(): Promise<void> {
  try {
    await store.refresh()
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.loadFailed'))
  }
}

async function toggleRule(rule: ForwardRule): Promise<void> {
  try {
    const updated = await store.toggle(rule)
    const message = consumeMessage()
    pushToast('success', t('toast.ruleToggled'))
    if (message) pushToast('warning', message)
    if (updated.status === 'error' && updated.error_msg) pushToast('danger', updated.error_msg)
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.toggleFailed'))
  }
}

async function deleteRule(rule: ForwardRule): Promise<void> {
  const confirmed = await confirmAction({
    title: t('dashboard.deleteTitle'),
    message: t('dashboard.deleteBody', { name: rule.name }),
    confirmLabel: t('common.delete'),
    danger: true,
  })
  if (!confirmed) return
  try {
    await store.remove(rule.id)
    const message = consumeMessage()
    pushToast('success', t('toast.ruleDeleted'))
    if (message) pushToast('warning', message)
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.deleteFailed'))
  }
}

async function applyFocus(): Promise<void> {
  const focus = typeof route.query.focus === 'string' ? route.query.focus : ''
  if (!focus) return
  if (!store.rules.some((rule) => rule.id === focus)) await store.refresh(true)
  const rule = store.rules.find((item) => item.id === focus)
  if (!rule) {
    pushToast('warning', t('errors.notFound'))
    return
  }
  if (route.query.locate === '1') {
    focusedRuleID.value = focus
    await nextTick()
    document.getElementById(`rule-${focus}`)?.scrollIntoView({ behavior: 'smooth', block: 'center' })
    window.setTimeout(() => {
      if (focusedRuleID.value === focus) focusedRuleID.value = ''
    }, 3200)
    return
  }
  openEdit(rule)
}

async function loadWslCapability(): Promise<void> {
  try {
    const capability = await api.wsl.capability()
    // Hide the entry entirely on non-Windows hosts or when WSL/its distros are absent.
    // 在非 Windows 或未安装 WSL/没有发行版时完全隐藏入口。
    showWsl.value = capability.supported && capability.show_import
  } catch {
    showWsl.value = false
  }
}

useIntervalFn(
  () => {
    if (visibility.value === 'visible') void store.refresh(true)
  },
  8000,
  { immediate: false },
)

onMounted(async () => {
  await refresh()
  await applyFocus()
  void loadWslCapability()
})

watch(
  () => route.query.focus,
  () => {
    void applyFocus()
  },
)
</script>

<template>
  <div class="mx-auto max-w-[1500px] space-y-6">
    <header class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-foreground">{{ t('dashboard.title') }}</h1>
        <p class="mt-1 text-sm text-muted">{{ t('dashboard.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <AppButton v-if="showWsl" size="sm" variant="secondary" @click="wslOpen = true">
          <Icon name="lucide:terminal" :size="16" />
          {{ t('dashboard.wslImport') }}
        </AppButton>
        <AppButton size="sm" variant="secondary" :loading="store.refreshing" @click="refresh">
          <Icon v-if="!store.refreshing" name="lucide:refresh-cw" :size="16" />
          {{ t('common.refresh') }}
        </AppButton>
        <AppButton size="sm" variant="primary" @click="openCreate">
          <Icon name="lucide:plus" :size="16" />
          {{ t('dashboard.addRule') }}
        </AppButton>
      </div>
    </header>

    <section class="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6" :aria-label="t('dashboard.summaryAria')">
      <article v-for="card in cards" :key="card.label" class="surface-card p-4">
        <div class="flex items-center justify-between gap-2">
          <span class="text-[11px] font-semibold uppercase tracking-[0.08em] text-subtle">{{ card.label }}</span>
          <Icon :name="card.icon" :size="16" :class="card.tone" />
        </div>
        <p class="mono mt-3 text-xl font-semibold text-foreground">{{ card.value }}</p>
      </article>
    </section>

    <div v-if="store.error" class="flex items-center gap-2 rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft px-4 py-3 text-sm text-danger" role="alert">
      <Icon name="lucide:circle-exclamation-point" :size="16" />
      <span class="flex-1">{{ store.error }}</span>
      <button type="button" class="icon-button" :aria-label="t('common.retry')" @click="refresh">
        <Icon name="lucide:refresh-cw" :size="16" />
      </button>
    </div>

    <section class="surface-card overflow-hidden">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-4">
        <div>
          <h2 class="text-sm font-semibold text-foreground">{{ t('dashboard.rulesTitle') }}</h2>
          <p class="mt-0.5 text-xs text-muted">{{ t('dashboard.rulesSubtitle') }}</p>
        </div>
        <label class="relative block w-full sm:w-72">
          <span class="sr-only">{{ t('common.search') }}</span>
          <Icon name="lucide:search" :size="16" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-subtle" />
          <input
            v-model="search"
            type="search"
            class="field-control pl-9"
            :placeholder="t('dashboard.searchPlaceholder')"
          />
        </label>
      </div>

      <div v-if="store.loading && store.rules.length === 0" class="space-y-2 p-5">
        <div v-for="index in 5" :key="index" class="h-12 animate-pulse rounded bg-surface-2" />
      </div>

      <EmptyState
        v-else-if="filteredRules.length === 0 && !store.error"
        icon="lucide:waypoints"
        :title="search ? t('dashboard.noMatch') : t('dashboard.emptyTitle')"
        :description="search ? '' : showWsl ? t('dashboard.emptyBody') : t('dashboard.emptyBodyNoWsl')"
      >
        <AppButton v-if="!search" size="sm" variant="primary" @click="openCreate">
          <Icon name="lucide:plus" :size="16" />
          {{ t('dashboard.addRule') }}
        </AppButton>
      </EmptyState>

      <div v-else class="overflow-x-auto">
        <table class="w-full min-w-[860px] text-sm">
          <thead class="bg-surface-2/60">
            <tr>
              <th class="table-head px-5 py-2.5" scope="col">{{ t('form.name') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('dashboard.listen') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('form.protocol') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('dashboard.target') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('dashboard.status') }}</th>
              <th class="table-head px-3 py-2.5 text-right" scope="col">{{ t('dashboard.traffic') }}</th>
              <th class="table-head px-3 py-2.5 text-right" scope="col">{{ t('dashboard.conns') }}</th>
              <th class="table-head px-5 py-2.5 text-right" scope="col">{{ t('common.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="rule in filteredRules"
              :id="`rule-${rule.id}`"
              :key="rule.id"
              class="border-t border-border transition hover:bg-surface-2/60"
              :class="focusedRuleID === rule.id ? 'bg-primary-soft/50 ring-2 ring-inset ring-primary/40' : ''"
            >
              <td class="px-5 py-3">
                <p class="font-medium text-foreground">{{ rule.name }}</p>
                <p v-if="rule.comment" class="mt-0.5 max-w-[240px] truncate text-xs text-subtle">{{ rule.comment }}</p>
              </td>
              <td class="mono px-3 py-3 text-xs text-muted">{{ rule.listen_addr }}:{{ rule.listen_port }}</td>
              <td class="px-3 py-3">
                <AppBadge :tone="protocolTone(rule.protocol)">{{ t(`protocol.${rule.protocol}`) }}</AppBadge>
                <span v-if="rule.waf_enabled" class="ml-1 inline-flex align-middle">
                  <AppBadge tone="warning">
                    <Icon name="lucide:shield" :size="11" />
                    WAF
                  </AppBadge>
                </span>
                <span v-if="rule.protocol === 'https' && rule.tls_state" class="ml-1 inline-flex align-middle">
                  <span :title="rule.tls_expires_at ? `${t('tls.expires')} ${formatDateTime(rule.tls_expires_at)}` : undefined">
                    <AppBadge tone="info">{{ tlsStateLabel(rule.tls_state) }}</AppBadge>
                  </span>
                </span>
              </td>
              <td class="mono px-3 py-3 text-xs text-muted">
                <span v-if="(rule.backends?.length ?? 0) > 0" class="inline-flex items-center gap-1.5 rounded-full border border-border bg-surface-2 px-2 py-0.5 text-[11px] font-medium text-muted">
                  <Icon name="lucide:layers" :size="12" />
                  {{ t('dashboard.groupBackends', { count: rule.backends?.length ?? 0 }) }}
                </span>
                <template v-else>
                  <span v-if="rule.target_scheme && (rule.protocol === 'http' || rule.protocol === 'https')" class="text-subtle">{{ rule.target_scheme }}://</span>{{ rule.target_addr }}:{{ rule.target_port }}
                </template>
              </td>
              <td class="px-3 py-3">
                <span :title="rule.error_msg || undefined" class="inline-flex">
                  <AppBadge :tone="statusTone(rule.status)" dot>{{ statusLabel(rule.status) }}</AppBadge>
                </span>
              </td>
              <td class="mono px-3 py-3 text-right text-xs text-muted">
                <span class="text-success">↓ {{ formatBytes(rule.bytes_in) }}</span>
                <span class="mx-1 text-subtle">/</span>
                <span class="text-warning">↑ {{ formatBytes(rule.bytes_out) }}</span>
              </td>
              <td class="mono px-3 py-3 text-right text-xs text-muted">
                {{ formatNumber(rule.active_conns) }}<span class="text-subtle"> / {{ formatNumber(rule.total_conns) }}</span>
              </td>
              <td class="px-5 py-3">
                <div class="flex items-center justify-end gap-1">
                  <button type="button" class="icon-button" :aria-label="t('common.edit')" :title="t('common.edit')" @click="openEdit(rule)">
                    <Icon name="lucide:pencil" :size="16" />
                  </button>
                  <button
                    type="button"
                    class="icon-button"
                    :aria-label="rule.enabled ? t('dashboard.toggleOff') : t('dashboard.toggleOn')"
                    :title="rule.enabled ? t('dashboard.toggleOff') : t('dashboard.toggleOn')"
                    :disabled="store.busy.has(rule.id)"
                    @click="toggleRule(rule)"
                  >
                    <Icon :name="rule.enabled ? 'lucide:pause' : 'lucide:play'" :size="16" />
                  </button>
                  <button
                    type="button"
                    class="icon-button icon-button--danger"
                    :aria-label="t('common.delete')"
                    :title="t('common.delete')"
                    :disabled="store.busy.has(rule.id)"
                    @click="deleteRule(rule)"
                  >
                    <Icon name="lucide:trash" :size="16" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="flex items-center justify-between border-t border-border px-5 py-2.5 text-[11px] text-subtle">
        <span>{{ t('dashboard.autoRefresh') }}</span>
        <span class="mono">{{ store.stats.total_conns ? `${t('dashboard.totalConnections')} ${formatNumber(store.stats.total_conns)}` : '' }}</span>
      </div>
    </section>

    <RuleFormDrawer :open="formOpen" :rule="editing" @close="formOpen = false" @saved="refresh" />
    <WslImportModal :open="wslOpen" @close="wslOpen = false" @imported="refresh" />
  </div>
</template>