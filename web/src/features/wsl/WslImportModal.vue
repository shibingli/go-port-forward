<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppModal from '@/components/ui/composites/AppModal.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppInput from '@/components/ui/primitives/AppInput.vue'
import AppSelect from '@/components/ui/primitives/AppSelect.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import { api, consumeMessage } from '@/api/client'
import { pushToast } from '@/composables/useToast'
import type { WslCapability, WslPort } from '@/types'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: []; imported: [] }>()
const { t } = useI18n()

const capability = ref<WslCapability | null>(null)
const distro = ref('')
const targetAddr = ref('')
const ports = ref<WslPort[]>([])
const selected = ref<Set<string>>(new Set())
const loadingCapability = ref(false)
const loadingPorts = ref(false)
const importing = ref(false)
const portsError = ref('')
// portsSeq discards responses for a distribution the user already switched away from.
// portsSeq 丢弃用户已切换发行版后返回的过期响应。
let portsSeq = 0

const distroOptions = computed(() =>
  (capability.value?.distros ?? []).map((item) => ({
    value: item.name,
    label: `${item.name}${item.default ? ` (${t('wsl.defaultLabel')})` : ''} [${item.state}]`,
  })),
)

const canImport = computed(() => selected.value.size > 0 && !importing.value)

function portKey(port: WslPort): string {
  return `${port.protocol}:${port.port}`
}

function isSelected(port: WslPort): boolean {
  return selected.value.has(portKey(port))
}

function toggle(port: WslPort): void {
  const next = new Set(selected.value)
  const key = portKey(port)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  selected.value = next
}

function selectAll(): void {
  selected.value = new Set(ports.value.map(portKey))
}

function clearAll(): void {
  selected.value = new Set()
}

async function loadCapability(): Promise<void> {
  loadingCapability.value = true
  try {
    capability.value = await api.wsl.capability()
    if (capability.value.show_import && distroOptions.value.length > 0 && !distro.value) {
      distro.value = capability.value.distros?.[0]?.name ?? ''
      await loadPorts()
    }
  } catch (cause) {
    capability.value = { supported: false, installed: false, enabled: false, has_distros: false, show_import: false, reason: cause instanceof Error ? cause.message : '' }
  } finally {
    loadingCapability.value = false
  }
}

async function loadPorts(): Promise<void> {
  const seq = ++portsSeq
  portsError.value = ''
  if (!distro.value) {
    ports.value = []
    return
  }
  loadingPorts.value = true
  selected.value = new Set()
  try {
    const list = await api.wsl.ports(distro.value)
    if (seq !== portsSeq) return
    ports.value = list
  } catch (cause) {
    if (seq !== portsSeq) return
    ports.value = []
    portsError.value = cause instanceof Error ? cause.message : t('wsl.failed')
  } finally {
    if (seq === portsSeq) loadingPorts.value = false
  }
}

async function importPorts(): Promise<void> {
  if (!canImport.value) return
  importing.value = true
  try {
    const chosen = ports.value.filter(isSelected)
    const result = await api.wsl.importPorts(distro.value, targetAddr.value.trim(), chosen)
    const message = consumeMessage()
    pushToast('success', t('wsl.success', { count: result.created.length }))
    if (result.failed?.length) {
      pushToast('warning', t('wsl.partialCount', { count: result.failed.length }))
    }
    if (message) pushToast('warning', message)
    emit('imported')
    emit('close')
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('wsl.failed'))
  } finally {
    importing.value = false
  }
}

watch(
  () => props.open,
  (open) => {
    if (!open) return
    distro.value = ''
    targetAddr.value = ''
    ports.value = []
    selected.value = new Set()
    portsError.value = ''
    void loadCapability()
  },
  { immediate: true },
)
</script>

<template>
  <AppModal :open="props.open" :title="t('wsl.title')" :subtitle="t('wsl.subtitle')" width="lg" @close="emit('close')">
    <div v-if="loadingCapability" class="flex items-center gap-2 py-8 text-sm text-muted">
      <Icon name="lucide:loader-circle" :size="18" class="animate-spin" />
      {{ t('common.loading') }}
    </div>
    <EmptyState
      v-else-if="!capability?.show_import"
      icon="lucide:terminal"
      :title="t('wsl.unavailable')"
      :description="capability?.reason ?? ''"
    />
    <div v-else class="space-y-5">
      <div class="grid gap-4 sm:grid-cols-2">
        <AppSelect
          id="wsl-distro"
          v-model="distro"
          :label="t('wsl.distro')"
          :options="distroOptions"
          :required="true"
          @update:model-value="loadPorts"
        />
        <AppInput id="wsl-target" v-model="targetAddr" :label="t('wsl.targetAddr')" :hint="t('wsl.targetHint')" mono />
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <AppButton size="sm" variant="secondary" :disabled="ports.length === 0" @click="selectAll">
          {{ t('wsl.selectAll') }}
        </AppButton>
        <AppButton size="sm" variant="ghost" :disabled="selected.size === 0" @click="clearAll">
          {{ t('wsl.clear') }}
        </AppButton>
        <span class="text-xs text-muted">{{ t('wsl.selected') }} {{ selected.size }} {{ t('common.items') }}</span>
      </div>

      <p v-if="portsError" class="rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft px-3 py-2 text-xs text-danger" role="alert">
        {{ portsError }}
      </p>
      <div class="max-h-[42vh] overflow-y-auto rounded-[var(--radius-control)] border border-border">
        <div v-if="loadingPorts" class="flex items-center gap-2 px-4 py-8 text-sm text-muted">
          <Icon name="lucide:loader-circle" :size="18" class="animate-spin" />
          {{ t('wsl.loading') }}
        </div>
        <EmptyState v-else-if="ports.length === 0 && !portsError" icon="lucide:inbox" :title="t('wsl.empty')" />
        <table v-else class="w-full text-sm">
          <thead class="sticky top-0 z-10 bg-surface-2">
            <tr>
              <th class="table-head px-3 py-2" scope="col"><span class="sr-only">{{ t('common.select') }}</span></th>
              <th class="table-head px-3 py-2" scope="col">{{ t('form.protocol') }}</th>
              <th class="table-head px-3 py-2" scope="col">{{ t('wsl.port') }}</th>
              <th class="table-head px-3 py-2" scope="col">{{ t('wsl.process') }}</th>
              <th class="table-head px-3 py-2" scope="col">{{ t('wsl.localAddr') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="port in ports"
              :key="portKey(port)"
              class="cursor-pointer border-t border-border hover:bg-surface-2"
              @click="toggle(port)"
            >
              <td class="px-3 py-2">
                <input
                  type="checkbox"
                  class="h-4 w-4 accent-[var(--color-primary)]"
                  :checked="isSelected(port)"
                  :aria-label="`${port.protocol} ${port.port}`"
                  @click.stop
                  @change="toggle(port)"
                />
              </td>
              <td class="px-3 py-2">
                <span class="mono text-xs uppercase text-muted">{{ port.protocol }}</span>
              </td>
              <td class="mono px-3 py-2 text-xs">{{ port.port }}</td>
              <td class="px-3 py-2 text-xs text-muted">{{ port.process || '—' }}</td>
              <td class="mono px-3 py-2 text-xs text-subtle">{{ port.local_addr }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end gap-2">
        <AppButton variant="secondary" @click="emit('close')">{{ t('common.cancel') }}</AppButton>
        <AppButton variant="primary" :disabled="!canImport" :loading="importing" @click="importPorts">
          {{ importing ? t('wsl.importing') : `${t('wsl.import')} (${selected.size})` }}
        </AppButton>
      </div>
    </template>
  </AppModal>
</template>