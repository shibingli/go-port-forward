<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppInput from '@/components/ui/primitives/AppInput.vue'
import AppSelect from '@/components/ui/primitives/AppSelect.vue'
import AppSwitch from '@/components/ui/primitives/AppSwitch.vue'
import Icon from '@/icons/Icon.vue'
import type { Backend, HealthCheck, HealthCheckType, HTTPRoute, HTTPRouteMatchType, LBAlgorithm } from '@/types'

const props = defineProps<{ isL7: boolean }>()
const { t } = useI18n()

const backends = defineModel<Backend[]>('backends', { required: true })
const loadBalance = defineModel<LBAlgorithm>('loadBalance', { required: true })
const healthCheck = defineModel<HealthCheck>('healthCheck', { required: true })
const routes = defineModel<HTTPRoute[]>('httpRoutes', { required: true })

const lbOptions = computed(() => [
  { value: 'round_robin', label: t('form.lbRoundRobin') },
  { value: 'weighted_round_robin', label: t('form.lbWeighted') },
  { value: 'least_conn', label: t('form.lbLeastConn') },
  { value: 'random', label: t('form.lbRandom') },
  { value: 'ip_hash', label: t('form.lbIPHash') },
  { value: 'uri_hash', label: t('form.lbURIHash') },
])

const healthTypeOptions = computed(() => {
  const options = [{ value: 'tcp', label: 'TCP' }]
  if (props.isL7) {
    options.push({ value: 'http', label: 'HTTP' }, { value: 'https', label: 'HTTPS' })
  }
  return options
})

const matchTypeOptions = computed(() => [
  { value: 'header', label: t('form.routeHeader') },
  { value: 'query', label: t('form.routeQuery') },
  { value: 'user_agent', label: t('form.routeUserAgent') },
  { value: 'path', label: t('form.routePath') },
  { value: 'path_query', label: t('form.routePathQuery') },
])

// expectedStatuses keeps a local draft so partial input (e.g. "2") is not
// discarded by the controlled component on every keystroke.
// expectedStatuses 使用本地草稿，避免受控输入在每次按键时丢弃半成品（例如 "2"）。
const statusDraft = ref('')
const statusError = ref('')
watch(
  () => healthCheck.value.expected_status,
  (statuses) => {
    statusDraft.value = (statuses ?? [200]).join(', ')
    statusError.value = ''
  },
  { immediate: true },
)

function commitStatuses(): void {
  const tokens = statusDraft.value.split(/[,，\s]+/).filter(Boolean)
  const statuses = tokens.map((item) => Number(item))
  if (tokens.length === 0 || statuses.some((item) => !Number.isInteger(item) || item < 100 || item > 599)) {
    statusError.value = t('form.validationHealth')
    healthCheck.value = { ...healthCheck.value, expected_status: [] }
    return
  }
  statusError.value = ''
  healthCheck.value = { ...healthCheck.value, expected_status: statuses }
}

function updateBackend(index: number, patch: Partial<Backend>): void {
  backends.value = backends.value.map((backend, current) =>
    current === index ? { ...backend, ...patch } : backend,
  )
}

function addBackend(): void {
  backends.value = [
    ...backends.value,
    { name: '', address: '', port: 0, weight: 1, enabled: true },
  ]
}

function removeBackend(index: number): void {
  backends.value = backends.value.filter((_, current) => current !== index)
  routes.value = routes.value.map((route) => ({
    ...route,
    backend_indexes: (route.backend_indexes ?? []).filter((backendIndex) => backendIndex !== index)
      .map((backendIndex) => (backendIndex > index ? backendIndex - 1 : backendIndex)),
  }))
}

function addRoute(): void {
  routes.value = [
    ...routes.value,
    {
      name: '',
      priority: 100,
      match_type: 'path',
      match_name: '',
      match_pattern: '/',
      backend_indexes: backends.value.map((_, index) => index),
    },
  ]
}

function updateRoute(index: number, patch: Partial<HTTPRoute>): void {
  routes.value = routes.value.map((route, current) =>
    current === index ? { ...route, ...patch } : route,
  )
}

function removeRoute(index: number): void {
  routes.value = routes.value.filter((_, current) => current !== index)
}

function toggleRouteBackend(routeIndex: number, backendIndex: number): void {
  const route = routes.value[routeIndex]
  if (!route) return
  const current = route.backend_indexes ?? []
  const next = current.includes(backendIndex)
    ? current.filter((item) => item !== backendIndex)
    : [...current, backendIndex]
  updateRoute(routeIndex, { backend_indexes: next })
}

function routeBackendLabel(backend: Backend, index: number): string {
  const address = backend.address.trim() || `#${index + 1}`
  return `${backend.name?.trim() || address}:${backend.port || '?'}`
}

function matchNameRequired(type: HTTPRouteMatchType): boolean {
  return type === 'header' || type === 'query'
}
</script>

<template>
  <section class="space-y-5 rounded-[var(--radius-card)] border border-border bg-surface-2/60 p-4">
    <div>
      <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('form.groupTitle') }}</h3>
      <p class="mt-1 text-xs leading-5 text-muted">{{ t('form.groupHint') }}</p>
    </div>

    <div class="space-y-3">
      <div class="flex items-center justify-between gap-3">
        <h4 class="text-xs font-semibold text-foreground">{{ t('form.backends') }}</h4>
        <AppButton size="sm" variant="secondary" :disabled="backends.length >= 64" @click="addBackend">
          <Icon name="lucide:plus" :size="14" />
          {{ t('form.addBackend') }}
        </AppButton>
      </div>
      <p v-if="backends.length === 0" class="rounded-[var(--radius-control)] border border-dashed border-border px-3 py-4 text-center text-xs text-muted">
        {{ t('form.backendsEmpty') }}
      </p>
      <div v-for="(backend, index) in backends" :key="index" class="rounded-[var(--radius-control)] border border-border bg-surface p-3">
        <div class="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_90px_90px_auto]">
          <AppInput :id="`backend-name-${index}`" :model-value="backend.name ?? ''" :label="t('form.backendName')" :placeholder="t('form.backendNamePlaceholder')" @update:model-value="updateBackend(index, { name: $event })" />
          <AppInput :id="`backend-address-${index}`" :model-value="backend.address" :label="t('form.backendAddress')" placeholder="10.0.0.10" mono @update:model-value="updateBackend(index, { address: $event })" />
          <AppInput :id="`backend-port-${index}`" :model-value="String(backend.port || '')" :label="t('form.backendPort')" type="number" :min="1" :max="65535" mono @update:model-value="updateBackend(index, { port: Number($event) || 0 })" />
          <AppInput :id="`backend-weight-${index}`" :model-value="String(backend.weight || 1)" :label="t('form.backendWeight')" type="number" :min="1" :max="1000" mono @update:model-value="updateBackend(index, { weight: Number($event) || 1 })" />
          <div class="flex items-end gap-2">
            <AppSwitch :id="`backend-enabled-${index}`" :model-value="backend.enabled" :label="t('form.backendEnabled')" @update:model-value="updateBackend(index, { enabled: $event })" />
            <button type="button" class="icon-button icon-button--danger" :aria-label="t('common.delete')" :title="t('common.delete')" @click="removeBackend(index)">
              <Icon name="lucide:trash" :size="15" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <div class="grid gap-4 sm:grid-cols-2">
      <AppSelect id="rule-lb" v-model="loadBalance" :label="t('form.loadBalance')" :options="lbOptions" />
    </div>

    <div class="space-y-3 rounded-[var(--radius-control)] border border-border bg-surface p-3">
      <div class="flex items-center justify-between gap-4">
        <div>
          <h4 class="text-xs font-semibold text-foreground">{{ t('form.healthTitle') }}</h4>
          <p class="mt-0.5 text-xs text-muted">{{ t('form.healthHint') }}</p>
        </div>
        <AppSwitch id="rule-health" :model-value="healthCheck.enabled" :label="t('form.healthEnable')" @update:model-value="healthCheck = { ...healthCheck, enabled: $event }" />
      </div>
      <template v-if="healthCheck.enabled">
        <div class="grid gap-4 sm:grid-cols-3">
          <AppSelect id="rule-health-type" :model-value="healthCheck.type" :label="t('form.healthType')" :options="healthTypeOptions" @update:model-value="healthCheck = { ...healthCheck, type: $event as HealthCheckType }" />
          <AppInput id="rule-health-interval" :model-value="String(healthCheck.interval_seconds ?? 10)" :label="t('form.healthInterval')" type="number" :min="1" :max="3600" mono @update:model-value="healthCheck = { ...healthCheck, interval_seconds: Number($event) || 10 }" />
          <AppInput id="rule-health-timeout" :model-value="String(healthCheck.timeout_seconds ?? 3)" :label="t('form.healthTimeout')" type="number" :min="1" :max="60" mono @update:model-value="healthCheck = { ...healthCheck, timeout_seconds: Number($event) || 3 }" />
          <AppInput id="rule-health-fail" :model-value="String(healthCheck.fail_threshold ?? 3)" :label="t('form.healthFail')" type="number" :min="1" :max="100" mono @update:model-value="healthCheck = { ...healthCheck, fail_threshold: Number($event) || 3 }" />
          <AppInput id="rule-health-rise" :model-value="String(healthCheck.rise_threshold ?? 2)" :label="t('form.healthRise')" type="number" :min="1" :max="100" mono @update:model-value="healthCheck = { ...healthCheck, rise_threshold: Number($event) || 2 }" />
        </div>
        <div v-if="healthCheck.type !== 'tcp'" class="grid gap-4 sm:grid-cols-3">
          <AppInput id="rule-health-path" :model-value="healthCheck.path ?? '/'" :label="t('form.healthPath')" placeholder="/healthz" mono @update:model-value="healthCheck = { ...healthCheck, path: $event }" />
          <AppInput id="rule-health-method" :model-value="healthCheck.method ?? 'HEAD'" :label="t('form.healthMethod')" placeholder="HEAD" mono @update:model-value="healthCheck = { ...healthCheck, method: $event.toUpperCase() }" />
          <AppInput id="rule-health-status" :model-value="statusDraft" :label="t('form.healthStatus')" placeholder="200, 204" mono :error="statusError" @update:model-value="statusDraft = $event" @change="commitStatuses" />
          <AppInput id="rule-health-host" :model-value="healthCheck.host ?? ''" :label="t('form.healthHost')" placeholder="health.example.com" mono @update:model-value="healthCheck = { ...healthCheck, host: $event }" />
        </div>
      </template>
    </div>

    <div v-if="props.isL7" class="space-y-3">
      <div class="flex items-center justify-between gap-3">
        <div>
          <h4 class="text-xs font-semibold text-foreground">{{ t('form.routesTitle') }}</h4>
          <p class="mt-0.5 text-xs text-muted">{{ t('form.routesHint') }}</p>
        </div>
        <AppButton size="sm" variant="secondary" :disabled="routes.length >= 64" @click="addRoute">
          <Icon name="lucide:plus" :size="14" />
          {{ t('form.addRoute') }}
        </AppButton>
      </div>
      <div v-for="(route, index) in routes" :key="index" class="space-y-3 rounded-[var(--radius-control)] border border-border bg-surface p-3">
        <div class="grid gap-3 sm:grid-cols-[minmax(0,1fr)_100px_minmax(0,1fr)_minmax(0,1.4fr)_auto]">
          <AppInput :id="`route-name-${index}`" :model-value="route.name ?? ''" :label="t('form.routeName')" :placeholder="t('form.routeNamePlaceholder')" @update:model-value="updateRoute(index, { name: $event })" />
          <AppInput :id="`route-priority-${index}`" :model-value="String(route.priority)" :label="t('form.routePriority')" type="number" :min="0" :max="10000" mono @update:model-value="updateRoute(index, { priority: Number($event) || 0 })" />
          <AppSelect :id="`route-type-${index}`" :model-value="route.match_type" :label="t('form.routeMatch')" :options="matchTypeOptions" @update:model-value="updateRoute(index, { match_type: $event as HTTPRouteMatchType })" />
          <AppInput :id="`route-name-key-${index}`" :model-value="route.match_name ?? ''" :label="t('form.routeNameKey')" :placeholder="t('form.routeNameKeyPlaceholder')" :disabled="!matchNameRequired(route.match_type)" mono @update:model-value="updateRoute(index, { match_name: $event })" />
          <div class="flex items-end">
            <button type="button" class="icon-button icon-button--danger" :aria-label="t('common.delete')" :title="t('common.delete')" @click="removeRoute(index)">
              <Icon name="lucide:trash" :size="15" />
            </button>
          </div>
        </div>
        <AppInput :id="`route-pattern-${index}`" :model-value="route.match_pattern" :label="t('form.routePattern')" :placeholder="t('form.routePatternPlaceholder')" mono @update:model-value="updateRoute(index, { match_pattern: $event })" />
        <div>
          <p class="field-label">{{ t('form.routeBackends') }}</p>
          <div class="mt-1.5 flex flex-wrap gap-2">
            <label v-for="(backend, backendIndex) in backends" :key="backendIndex" class="inline-flex items-center gap-1.5 rounded-full border border-border px-2.5 py-1 text-xs text-muted">
              <input
                type="checkbox"
                class="h-3.5 w-3.5 accent-[var(--color-primary)]"
                :checked="(route.backend_indexes ?? []).includes(backendIndex)"
                @change="toggleRouteBackend(index, backendIndex)"
              />
              {{ routeBackendLabel(backend, backendIndex) }}
            </label>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>