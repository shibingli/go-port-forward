<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppBadge from '@/components/ui/primitives/AppBadge.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import HostFormDrawer from '@/features/hosts/HostFormDrawer.vue'
import HostGroupsModal from '@/features/hosts/HostGroupsModal.vue'
import { formatHostPort } from '@/features/hosts/hostUtils'
import { useHostsStore } from '@/stores/hosts'
import { useConfirm } from '@/composables/useConfirm'
import { pushToast } from '@/composables/useToast'
import { formatDateTime } from '@/composables/useFormat'
import type { HostProtocol, HostView } from '@/types'

const { t, locale } = useI18n()
const router = useRouter()
const store = useHostsStore()
const { confirmAction } = useConfirm()

const search = ref('')
const groupFilter = ref('')
const formOpen = ref(false)
const groupsOpen = ref(false)
const editing = ref<HostView | null>(null)

const groupMap = computed(() => {
  const map = new Map<string, string>()
  for (const group of store.groups) map.set(group.id, group.name)
  return map
})

const groupCounts = computed(() => {
  const counts = new Map<string, number>()
  for (const host of store.hosts) {
    counts.set(host.group_id, (counts.get(host.group_id) ?? 0) + 1)
  }
  return counts
})

const filteredHosts = computed(() => {
  const query = search.value.trim().toLowerCase()
  return store.hosts.filter((host) => {
    if (groupFilter.value && host.group_id !== groupFilter.value) return false
    if (!query) return true
    return [host.name, host.address, host.description, host.username, ...host.tags]
      .join(' ')
      .toLowerCase()
      .includes(query)
  })
})

const hasFilters = computed(() => Boolean(search.value.trim()) || Boolean(groupFilter.value))
const activeGroupName = computed(() =>
  groupFilter.value ? groupMap.value.get(groupFilter.value) ?? t('hosts.ungrouped') : t('hosts.allHosts'),
)
const showingLabel = computed(() =>
  t('hosts.showingCount', { shown: filteredHosts.value.length, total: store.hosts.length }),
)
const emptyTitle = computed(() =>
  store.groups.length === 0 ? t('hosts.emptyNoGroupsTitle') : t('hosts.emptyTitle'),
)
const emptyBody = computed(() =>
  store.groups.length === 0 ? t('hosts.emptyNoGroupsBody') : t('hosts.emptyBody'),
)

watch(
  () => store.groups,
  (groups) => {
    if (groupFilter.value && !groups.some((group) => group.id === groupFilter.value)) {
      groupFilter.value = ''
    }
  },
)

function protocolTone(protocol: HostProtocol): 'primary' | 'info' | 'warning' {
  if (protocol === 'ssh') return 'primary'
  if (protocol === 'rdp') return 'info'
  return 'warning'
}

function protocolLabel(protocol: HostProtocol): string {
  return t(`hosts.protocol.${protocol}`)
}

function groupName(id: string): string {
  return groupMap.value.get(id) ?? t('hosts.ungrouped')
}

function hostCount(id: string): number {
  return groupCounts.value.get(id) ?? 0
}

function connectIcon(protocol: HostProtocol): string {
  if (protocol === 'ssh') return 'lucide:terminal'
  if (protocol === 'rdp') return 'lucide:download'
  return 'lucide:monitor'
}

function connectLabel(protocol: HostProtocol): string {
  if (protocol === 'ssh') return t('hosts.openTerminal')
  if (protocol === 'rdp') return t('hosts.openRdp')
  return t('hosts.openConsole')
}

async function connect(host: HostView): Promise<void> {
  const routeName = host.protocol === 'ssh' ? 'host-ssh' : host.protocol === 'rdp' ? 'host-rdp' : 'host-vnc'
  await router.push({ name: routeName, params: { id: host.id } })
}

function lastConnected(host: HostView): string {
  return host.last_connected_at ? formatDateTime(host.last_connected_at, locale.value) : t('common.never')
}

function openCreate(): void {
  editing.value = null
  formOpen.value = true
}

function openEdit(host: HostView): void {
  editing.value = host
  formOpen.value = true
}

async function refresh(): Promise<void> {
  try {
    await store.refresh()
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.loadFailed'))
  }
}

async function remove(host: HostView): Promise<void> {
  const confirmed = await confirmAction({
    title: t('hosts.deleteTitle'),
    message: t('hosts.deleteBody', { name: host.name }),
    confirmLabel: t('common.delete'),
    danger: true,
  })
  if (!confirmed) return
  try {
    await store.removeHost(host.id)
    pushToast('success', t('hosts.deleted'))
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.deleteFailed'))
  }
}

function clearFilters(): void {
  search.value = ''
  groupFilter.value = ''
}

function handleSaved(updated?: HostView): void {
  if (updated && editing.value?.id === updated.id) editing.value = updated
  void refresh()
}

onMounted(() => {
  void refresh()
})
</script>

<template>
  <div class="mx-auto max-w-[1500px] space-y-6">
    <header class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-foreground">{{ t('hosts.title') }}</h1>
        <p class="mt-1 text-sm text-muted">{{ t('hosts.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <AppButton size="sm" variant="secondary" @click="groupsOpen = true">
          <Icon name="lucide:folder-cog" :size="16" />
          {{ t('hosts.manageGroups') }}
        </AppButton>
        <AppButton size="sm" variant="secondary" :loading="store.refreshing" @click="refresh">
          <Icon v-if="!store.refreshing" name="lucide:refresh-cw" :size="16" />
          {{ t('common.refresh') }}
        </AppButton>
        <AppButton size="sm" variant="primary" @click="openCreate">
          <Icon name="lucide:plus" :size="16" />
          {{ t('hosts.addHost') }}
        </AppButton>
      </div>
    </header>

    <div v-if="store.error" class="flex items-center gap-2 rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft px-4 py-3 text-sm text-danger" role="alert">
      <Icon name="lucide:circle-exclamation-point" :size="16" />
      <span class="flex-1">{{ store.error }}</span>
      <button type="button" class="icon-button" :aria-label="t('common.retry')" @click="refresh">
        <Icon name="lucide:refresh-cw" :size="16" />
      </button>
    </div>

    <div class="grid items-start gap-4 lg:grid-cols-[220px_minmax(0,1fr)]">
      <aside class="surface-card hidden p-2 lg:block">
        <p class="px-3 pb-2 pt-2 text-[11px] font-semibold uppercase tracking-[0.08em] text-subtle">{{ t('hosts.groups') }}</p>
        <nav class="space-y-1" :aria-label="t('hosts.groupsAria')">
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-[var(--radius-control)] px-3 py-2 text-left text-sm transition"
            :class="groupFilter === '' ? 'bg-primary-soft font-semibold text-primary' : 'text-muted hover:bg-surface-2 hover:text-foreground'"
            :aria-pressed="groupFilter === ''"
            @click="groupFilter = ''"
          >
            <Icon name="lucide:server" :size="16" class="shrink-0" />
            <span class="min-w-0 flex-1 truncate">{{ t('hosts.allHosts') }}</span>
            <span class="mono text-[11px] text-subtle">{{ store.hosts.length }}</span>
          </button>
          <button
            v-for="group in store.groups"
            :key="group.id"
            type="button"
            class="flex w-full items-center gap-2 rounded-[var(--radius-control)] px-3 py-2 text-left text-sm transition"
            :class="groupFilter === group.id ? 'bg-primary-soft font-semibold text-primary' : 'text-muted hover:bg-surface-2 hover:text-foreground'"
            :aria-pressed="groupFilter === group.id"
            @click="groupFilter = group.id"
          >
            <Icon name="lucide:folder" :size="16" class="shrink-0" />
            <span class="min-w-0 flex-1 truncate">{{ group.name }}</span>
            <span class="mono text-[11px] text-subtle">{{ hostCount(group.id) }}</span>
          </button>
          <p v-if="store.groups.length === 0" class="px-3 py-2 text-xs leading-5 text-subtle">
            {{ t('hosts.noGroupsHint') }}
          </p>
        </nav>
        <button
          type="button"
          class="mt-2 flex w-full items-center gap-2 rounded-[var(--radius-control)] border-t border-border px-3 py-2.5 text-left text-xs font-semibold text-muted transition hover:bg-surface-2 hover:text-foreground"
          @click="groupsOpen = true"
        >
          <Icon name="lucide:folder-cog" :size="15" />
          {{ t('hosts.manageGroups') }}
        </button>
      </aside>

      <section class="min-w-0 space-y-3">
        <div class="flex gap-2 overflow-x-auto pb-1 lg:hidden" role="group" :aria-label="t('hosts.groupFilterAria')">
          <button
            type="button"
            class="shrink-0 rounded-full border px-3 py-1.5 text-xs font-semibold transition"
            :class="groupFilter === '' ? 'border-primary/30 bg-primary-soft text-primary' : 'border-border bg-surface text-muted'"
            :aria-pressed="groupFilter === ''"
            @click="groupFilter = ''"
          >
            {{ t('hosts.allHosts') }} · {{ store.hosts.length }}
          </button>
          <button
            v-for="group in store.groups"
            :key="group.id"
            type="button"
            class="shrink-0 rounded-full border px-3 py-1.5 text-xs font-semibold transition"
            :class="groupFilter === group.id ? 'border-primary/30 bg-primary-soft text-primary' : 'border-border bg-surface text-muted'"
            :aria-pressed="groupFilter === group.id"
            @click="groupFilter = group.id"
          >
            {{ group.name }} · {{ hostCount(group.id) }}
          </button>
          <button
            type="button"
            class="shrink-0 rounded-full border border-dashed border-border px-3 py-1.5 text-xs font-semibold text-muted"
            @click="groupsOpen = true"
          >
            {{ t('hosts.manageGroups') }}
          </button>
        </div>

        <div class="surface-card overflow-hidden">
          <div class="flex flex-wrap items-center gap-3 border-b border-border px-5 py-4">
            <div class="min-w-0">
              <h2 class="truncate text-sm font-semibold text-foreground">{{ activeGroupName }}</h2>
              <p class="mt-0.5 text-xs text-muted">{{ showingLabel }}</p>
            </div>
            <label class="relative ml-auto block w-full sm:w-80">
              <span class="sr-only">{{ t('common.search') }}</span>
              <Icon name="lucide:search" :size="16" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-subtle" />
              <input
                v-model="search"
                type="search"
                class="field-control pl-9"
                :placeholder="t('hosts.searchPlaceholder')"
              />
            </label>
          </div>

          <div v-if="store.loading && store.hosts.length === 0" class="space-y-2 p-5">
            <div v-for="index in 5" :key="index" class="h-12 animate-pulse rounded bg-surface-2" />
          </div>

          <template v-else>
            <EmptyState
              v-if="store.hosts.length === 0 && !store.error"
              icon="lucide:server"
              :title="emptyTitle"
              :description="emptyBody"
            >
              <div class="flex flex-wrap items-center justify-center gap-2">
                <AppButton size="sm" variant="primary" @click="openCreate">
                  <Icon name="lucide:plus" :size="16" />
                  {{ t('hosts.addHost') }}
                </AppButton>
                <AppButton v-if="store.groups.length === 0" size="sm" variant="secondary" @click="groupsOpen = true">
                  <Icon name="lucide:folder-plus" :size="16" />
                  {{ t('hosts.noGroupsAction') }}
                </AppButton>
              </div>
            </EmptyState>

            <EmptyState
              v-else-if="filteredHosts.length === 0 && !store.error"
              icon="lucide:search"
              :title="t('hosts.noMatchTitle')"
              :description="t('hosts.noMatchBody')"
            >
              <AppButton v-if="hasFilters" size="sm" variant="secondary" @click="clearFilters">
                {{ t('hosts.clearFilters') }}
              </AppButton>
            </EmptyState>

            <template v-else>
              <ul class="divide-y divide-border md:hidden">
                <li v-for="host in filteredHosts" :key="host.id" class="space-y-3 p-4">
                  <div class="flex items-start justify-between gap-3">
                    <div class="min-w-0">
                      <p class="truncate text-sm font-semibold text-foreground">{{ host.name }}</p>
                      <p class="mono mt-0.5 truncate text-xs text-muted">{{ formatHostPort(host.address, host.port) }}</p>
                    </div>
                    <AppBadge :tone="protocolTone(host.protocol)">{{ protocolLabel(host.protocol) }}</AppBadge>
                  </div>
                  <dl class="grid grid-cols-2 gap-x-4 gap-y-2 text-xs">
                    <div>
                      <dt class="text-subtle">{{ t('hosts.tableGroup') }}</dt>
                      <dd class="mt-0.5 truncate text-foreground">{{ groupName(host.group_id) }}</dd>
                    </div>
                    <div>
                      <dt class="text-subtle">{{ t('hosts.tableUser') }}</dt>
                      <dd class="mono mt-0.5 truncate text-foreground">{{ host.username || '—' }}</dd>
                    </div>
                    <div>
                      <dt class="text-subtle">{{ t('hosts.tableTags') }}</dt>
                      <dd class="mt-0.5 flex flex-wrap gap-1">
                        <AppBadge v-for="tag in host.tags.slice(0, 3)" :key="tag" tone="neutral">{{ tag }}</AppBadge>
                        <span v-if="host.tags.length === 0" class="text-muted">{{ t('hosts.untagged') }}</span>
                      </dd>
                    </div>
                    <div>
                      <dt class="text-subtle">{{ t('hosts.tableLastConnected') }}</dt>
                      <dd class="mono mt-0.5 truncate text-foreground">{{ lastConnected(host) }}</dd>
                    </div>
                  </dl>
                  <div class="flex items-center gap-2">
                    <button
                      type="button"
                      class="inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-[var(--radius-control)] border border-border bg-surface px-3 text-xs font-semibold text-foreground transition hover:border-border-strong hover:bg-surface-2 disabled:opacity-60"
                      @click="connect(host)"
                    >
                      <Icon :name="connectIcon(host.protocol)" :size="15" />
                      {{ connectLabel(host.protocol) }}
                    </button>
                    <button type="button" class="icon-button" :aria-label="t('common.edit')" :title="t('common.edit')" @click="openEdit(host)">
                      <Icon name="lucide:pencil" :size="16" />
                    </button>
                    <button
                      type="button"
                      class="icon-button icon-button--danger"
                      :aria-label="t('common.delete')"
                      :title="t('common.delete')"
                      :disabled="store.busy.has(host.id)"
                      @click="remove(host)"
                    >
                      <Icon name="lucide:trash" :size="16" />
                    </button>
                  </div>
                </li>
              </ul>

              <div class="hidden overflow-x-auto md:block">
                <table class="w-full min-w-[980px] text-sm">
                  <thead class="bg-surface-2/60">
                    <tr>
                      <th class="table-head px-5 py-2.5" scope="col">{{ t('hosts.tableName') }}</th>
                      <th class="table-head px-3 py-2.5" scope="col">{{ t('hosts.tableProtocol') }}</th>
                      <th class="table-head px-3 py-2.5" scope="col">{{ t('hosts.tableAddress') }}</th>
                      <th class="table-head px-3 py-2.5" scope="col">{{ t('hosts.tableGroup') }}</th>
                      <th class="table-head px-3 py-2.5" scope="col">{{ t('hosts.tableUser') }}</th>
                      <th class="table-head px-3 py-2.5" scope="col">{{ t('hosts.tableTags') }}</th>
                      <th class="table-head px-3 py-2.5" scope="col">{{ t('hosts.tableLastConnected') }}</th>
                      <th class="table-head px-5 py-2.5 text-right" scope="col">{{ t('hosts.tableActions') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="host in filteredHosts" :key="host.id" class="border-t border-border transition hover:bg-surface-2/60">
                      <td class="px-5 py-3">
                        <p class="whitespace-nowrap font-medium text-foreground">{{ host.name }}</p>
                        <p v-if="host.description" class="mt-0.5 max-w-[220px] truncate text-xs text-subtle" :title="host.description">{{ host.description }}</p>
                      </td>
                      <td class="px-3 py-3">
                        <AppBadge :tone="protocolTone(host.protocol)">{{ protocolLabel(host.protocol) }}</AppBadge>
                      </td>
                      <td class="mono px-3 py-3 text-xs text-muted">{{ formatHostPort(host.address, host.port) }}</td>
                      <td class="px-3 py-3">
                        <span class="inline-flex items-center gap-1.5 whitespace-nowrap text-xs text-muted">
                          <Icon :name="host.group_id ? 'lucide:folder' : 'lucide:minus'" :size="13" />
                          {{ groupName(host.group_id) }}
                        </span>
                      </td>
                      <td class="mono px-3 py-3 text-xs text-muted">{{ host.username || '—' }}</td>
                      <td class="px-3 py-3">
                        <div class="flex max-w-[220px] flex-wrap gap-1">
                          <AppBadge v-for="tag in host.tags.slice(0, 3)" :key="tag" tone="neutral">{{ tag }}</AppBadge>
                          <AppBadge v-if="host.tags.length > 3" tone="neutral">+{{ host.tags.length - 3 }}</AppBadge>
                          <span v-if="host.tags.length === 0" class="text-xs text-subtle">{{ t('hosts.untagged') }}</span>
                        </div>
                      </td>
                      <td class="mono whitespace-nowrap px-3 py-3 text-xs text-muted">{{ lastConnected(host) }}</td>
                      <td class="px-5 py-3">
                        <div class="flex items-center justify-end gap-1">
                          <button
                            type="button"
                            class="inline-flex h-8 items-center gap-1.5 whitespace-nowrap rounded-[var(--radius-control)] border border-border bg-surface px-2.5 text-xs font-semibold text-foreground transition hover:border-border-strong hover:bg-surface-2 disabled:opacity-60"
                            @click="connect(host)"
                          >
                            <Icon :name="connectIcon(host.protocol)" :size="14" />
                            {{ connectLabel(host.protocol) }}
                          </button>
                          <button type="button" class="icon-button" :aria-label="t('common.edit')" :title="t('common.edit')" @click="openEdit(host)">
                            <Icon name="lucide:pencil" :size="16" />
                          </button>
                          <button
                            type="button"
                            class="icon-button icon-button--danger"
                            :aria-label="t('common.delete')"
                            :title="t('common.delete')"
                            :disabled="store.busy.has(host.id)"
                            @click="remove(host)"
                          >
                            <Icon name="lucide:trash" :size="16" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </template>
          </template>

          <div class="flex items-center justify-between gap-3 border-t border-border px-5 py-2.5 text-[11px] text-subtle">
            <span>{{ t('hosts.showingCount', { shown: filteredHosts.length, total: store.hosts.length }) }}</span>
            <span class="mono">{{ store.lastUpdated ? t('hosts.lastUpdated', { time: formatDateTime(store.lastUpdated, locale) }) : '' }}</span>
          </div>
        </div>
      </section>
    </div>

    <HostFormDrawer :open="formOpen" :host="editing" @close="formOpen = false" @saved="handleSaved" />
    <HostGroupsModal :open="groupsOpen" @close="groupsOpen = false" />
  </div>
</template>