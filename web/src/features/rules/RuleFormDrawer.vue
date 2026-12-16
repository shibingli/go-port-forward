<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppDrawer from '@/components/ui/composites/AppDrawer.vue'
import AppBadge from '@/components/ui/primitives/AppBadge.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppInput from '@/components/ui/primitives/AppInput.vue'
import AppSelect from '@/components/ui/primitives/AppSelect.vue'
import AppSwitch from '@/components/ui/primitives/AppSwitch.vue'
import AppTextarea from '@/components/ui/primitives/AppTextarea.vue'
import BackendGroupEditor from '@/features/rules/BackendGroupEditor.vue'
import { useRulesStore } from '@/stores/rules'
import { api, consumeMessage } from '@/api/client'
import { pushToast } from '@/composables/useToast'
import type {
  Backend,
  CreateRuleInput,
  ForwardRule,
  HealthCheck,
  HTTPRoute,
  LBAlgorithm,
  Protocol,
  WafMode,
} from '@/types'

const props = defineProps<{ open: boolean; rule: ForwardRule | null }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const store = useRulesStore()

interface RuleFormState {
  id: string
  name: string
  listen_addr: string
  listen_port: string
  protocol: Protocol
  target_addr: string
  target_port: string
  comment: string
  enabled: boolean
  add_firewall: boolean
  target_scheme: 'http' | 'https'
  tls_cert_file: string
  tls_key_file: string
  acme_enabled: boolean
  acme_domains: string
  acme_email: string
  acme_directory: string
  acme_cache_dir: string
  upstream_root_ca_file: string
  upstream_server_name: string
  preserve_host: boolean
  websocket_enabled: boolean
  sse_enabled: boolean
  header_forwarding: boolean
  waf_enabled: boolean
  waf_mode: WafMode
  waf_rule_files: string
  waf_directives: string
  waf_exclude_paths: string
  waf_request_body_limit: string
  waf_response_body_access: boolean
  group_enabled: boolean
  backends: Backend[]
  load_balance: LBAlgorithm
  health_check: HealthCheck
  http_routes: HTTPRoute[]
}

const form = reactive<RuleFormState>(emptyForm())
const errors = reactive<Record<string, string>>({})
const saving = computed(() => (form.id ? store.busy.has(form.id) : false))
const submitting = ref(false)
const busy = computed(() => submitting.value || saving.value)
const temporaryCert = ref('')
const temporaryKey = ref('')
const replacingCertificate = ref(false)
const formEl = ref<HTMLFormElement | null>(null)
const customAcmeDirectory = ref('')
const isEditing = computed(() => Boolean(form.id))

const protocolOptions = computed(() => [
  { value: 'tcp', label: 'TCP' },
  { value: 'udp', label: 'UDP' },
  { value: 'both', label: 'TCP + UDP' },
  { value: 'http', label: 'HTTP' },
  { value: 'https', label: 'HTTPS' },
])

const schemeOptions = [
  { value: 'http', label: 'HTTP' },
  { value: 'https', label: 'HTTPS' },
]

const acmeDirectoryOptions = computed(() => [
  { value: 'production', label: t('form.acmeProduction') },
  { value: 'staging', label: t('form.acmeStaging') },
  { value: 'custom', label: t('form.acmeCustom') },
])

const acmeDirectoryChoice = computed({
  get: () => {
    const value = form.acme_directory
    return value === 'production' || value === 'staging' ? value : 'custom'
  },
  set: (value: string) => {
    if (value === 'custom') {
      // Keep the current URL while switching to custom input. | 切到自定义输入时保留当前 URL。
      if (form.acme_directory === 'production' || form.acme_directory === 'staging') {
        form.acme_directory = customAcmeDirectory.value
      }
      return
    }
    form.acme_directory = value
    customAcmeDirectory.value = ''
  },
})

const wafModeOptions = computed(() => [
  { value: 'block', label: t('form.wafModeBlock') },
  { value: 'detect', label: t('form.wafModeDetect') },
])

const tlsStateKeys: Record<string, string> = {
  static: 'tls.static',
  acme: 'tls.acme',
  'self-signed': 'tls.selfSigned',
  temporary: 'tls.temporary',
}

function tlsStateLabel(state: string | undefined): string {
  return state ? t(tlsStateKeys[state] ?? 'tls.static') : ''
}

const isL7 = computed(() => form.protocol === 'http' || form.protocol === 'https')
const isHTTPS = computed(() => form.protocol === 'https')

function emptyForm(): RuleFormState {
  return {
    id: '',
    name: '',
    listen_addr: '0.0.0.0',
    listen_port: '',
    protocol: 'tcp',
    target_addr: '',
    target_port: '',
    comment: '',
    enabled: true,
    add_firewall: false,
    target_scheme: 'http',
    tls_cert_file: '',
    tls_key_file: '',
    acme_enabled: false,
    acme_domains: '',
    acme_email: '',
    acme_directory: 'production',
    acme_cache_dir: '',
    upstream_root_ca_file: '',
    upstream_server_name: '',
    preserve_host: false,
    websocket_enabled: true,
    sse_enabled: true,
    header_forwarding: true,
    waf_enabled: false,
    waf_mode: 'block',
    waf_rule_files: '',
    waf_directives: '',
    waf_exclude_paths: '',
    waf_request_body_limit: '0',
    waf_response_body_access: false,
    group_enabled: false,
    backends: [],
    load_balance: 'round_robin',
    health_check: {
      enabled: false,
      type: 'tcp',
      path: '/',
      method: 'HEAD',
      expected_status: [200],
      interval_seconds: 10,
      timeout_seconds: 3,
      fail_threshold: 3,
      rise_threshold: 2,
    },
    http_routes: [],
  }
}

function fromRule(rule: ForwardRule): RuleFormState {
  const backends = (rule.backends ?? []).map((backend) => ({ ...backend }))
  const backendIndex = new Map<string, number>()
  backends.forEach((backend, index) => {
    if (backend.id) backendIndex.set(backend.id, index)
  })
  const healthCheck: HealthCheck = {
    ...emptyForm().health_check,
    ...(rule.health_check ?? {}),
    expected_status: [...(rule.health_check?.expected_status ?? [200])],
  }
  healthCheck.type = healthCheck.type ?? 'tcp'
  if (rule.protocol !== 'http' && rule.protocol !== 'https' && healthCheck.type !== 'tcp') {
    healthCheck.type = 'tcp'
  }
  return {
    id: rule.id,
    name: rule.name,
    listen_addr: rule.listen_addr || '0.0.0.0',
    listen_port: String(rule.listen_port),
    protocol: rule.protocol,
    target_addr: rule.target_addr,
    target_port: String(rule.target_port),
    comment: rule.comment ?? '',
    enabled: rule.enabled,
    add_firewall: rule.add_firewall,
    target_scheme: rule.target_scheme === 'https' ? 'https' : 'http',
    tls_cert_file: rule.tls_cert_file ?? '',
    tls_key_file: rule.tls_key_file ?? '',
    acme_enabled: rule.acme_enabled ?? false,
    acme_domains: (rule.acme_domains ?? []).join('\n'),
    acme_email: rule.acme_email ?? '',
    acme_directory: rule.acme_directory || 'production',
    acme_cache_dir: rule.acme_cache_dir ?? '',
    upstream_root_ca_file: rule.upstream_root_ca_file ?? '',
    upstream_server_name: rule.upstream_server_name ?? '',
    preserve_host: rule.preserve_host ?? false,
    websocket_enabled: rule.websocket_enabled !== false,
    sse_enabled: rule.sse_enabled !== false,
    header_forwarding: rule.header_forwarding !== false,
    waf_enabled: rule.waf_enabled ?? false,
    waf_mode: rule.waf_mode ?? 'block',
    waf_rule_files: (rule.waf_rule_files ?? []).join('\n'),
    waf_directives: (rule.waf_directives ?? []).join('\n'),
    waf_exclude_paths: (rule.waf_exclude_paths ?? []).join('\n'),
    waf_request_body_limit: String(rule.waf_request_body_limit ?? 0),
    waf_response_body_access: rule.waf_response_body_access ?? false,
    group_enabled: backends.length > 0,
    backends,
    load_balance: rule.load_balance ?? 'round_robin',
    health_check: healthCheck,
    http_routes: (rule.http_routes ?? []).map((route) => ({
      ...route,
      backend_ids: undefined,
      backend_indexes: (route.backend_ids ?? [])
        .map((id) => backendIndex.get(id))
        .filter((index): index is number => index !== undefined),
    })),
  }
}

watch(
  () => props.open,
  (open) => {
    // Sensitive PEM material must never survive a close or a rule switch. |
    // 敏感 PEM 材料不得在关闭或切换规则后残留。
    temporaryCert.value = ''
    temporaryKey.value = ''
    if (!open) return
    Object.assign(form, props.rule ? fromRule(props.rule) : emptyForm())
    customAcmeDirectory.value =
      form.acme_directory && form.acme_directory !== 'production' && form.acme_directory !== 'staging'
        ? form.acme_directory
        : ''
    for (const key of Object.keys(errors)) delete errors[key]
  },
  { immediate: true },
)

// Switching to another rule or away from HTTPS clears transient certificate input.
// 切换到另一规则或离开 HTTPS 时清空临时证书输入。
watch(
  () => props.rule?.id,
  () => {
    temporaryCert.value = ''
    temporaryKey.value = ''
  },
)

watch(
  () => form.protocol,
  (protocol) => {
    if (protocol !== 'https') {
      temporaryCert.value = ''
      temporaryKey.value = ''
    }
  },
)

// Switching to L4 drops HTTP-only health probing. |
// 切换到四层时移除仅 HTTP 可用的健康探测类型。
watch(isL7, (l7) => {
  if (!l7 && form.health_check.type !== 'tcp') {
    form.health_check = { ...form.health_check, type: 'tcp' }
  }
})

// Enabling WAF never keeps the invalid "off" mode. |
// 启用 WAF 时不得保留非法的 off 模式。
watch(
  () => form.waf_enabled,
  (enabled) => {
    if (enabled && form.waf_mode !== 'block' && form.waf_mode !== 'detect') {
      form.waf_mode = 'block'
    }
  },
)

function lines(value: string): string[] {
  return value
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
}

function validate(): boolean {
  for (const key of Object.keys(errors)) delete errors[key]
  if (!form.name.trim()) errors.name = t('form.validationRequired')
  const listenPort = Number(form.listen_port)
  const targetPort = Number(form.target_port)
  if (form.group_enabled) {
    if (form.backends.length === 0) {
      errors.group = t('form.validationBackends')
    } else {
      const invalid = form.backends.some(
        (backend) =>
          !backend.address.trim() ||
          !Number.isInteger(backend.port) ||
          backend.port < 1 ||
          backend.port > 65535 ||
          (backend.name?.trim().length ?? 0) > 64 ||
          !Number.isInteger(backend.weight) ||
          backend.weight < 1 ||
          backend.weight > 1000,
      )
      if (invalid) errors.group = t('form.validationBackends')
      const addresses = new Set<string>()
      for (const backend of form.backends) {
        const key = `${backend.address.trim().toLowerCase()}:${backend.port}`
        if (addresses.has(key)) {
          errors.group = t('form.validationBackendDuplicate')
          break
        }
        addresses.add(key)
      }
      if (!form.backends.some((backend) => backend.enabled)) {
        errors.group = t('form.validationBackendsEnabled')
      }
    }
    if (listenPort === 0 && isEditing.value) {
      errors.listen_port = t('form.validationPort')
    } else if (listenPort !== 0 && (!Number.isInteger(listenPort) || listenPort < 1 || listenPort > 65535)) {
      errors.listen_port = t('form.validationPort')
    }
    const health = form.health_check
    if (
      health.enabled &&
      (!Number.isInteger(health.interval_seconds ?? 0) ||
        (health.interval_seconds ?? 0) < 1 ||
        (health.interval_seconds ?? 0) > 3600 ||
        !Number.isInteger(health.timeout_seconds ?? 0) ||
        (health.timeout_seconds ?? 0) < 1 ||
        (health.timeout_seconds ?? 0) > 60 ||
        !Number.isInteger(health.fail_threshold ?? 0) ||
        (health.fail_threshold ?? 0) < 1 ||
        (health.fail_threshold ?? 0) > 100 ||
        !Number.isInteger(health.rise_threshold ?? 0) ||
        (health.rise_threshold ?? 0) < 1 ||
        (health.rise_threshold ?? 0) > 100 ||
        (health.type !== 'tcp' && (!health.path || !health.path.startsWith('/'))))
    ) {
      errors.group = t('form.validationHealth')
    }
    if (isL7.value && form.http_routes.length > 0) {
      for (const route of form.http_routes) {
        if (!route.match_pattern.trim() || route.match_pattern.length > 2048) {
          errors.group = t('form.validationRoutePattern')
          break
        }
        try {
          new RegExp(route.match_pattern)
        } catch {
          errors.group = t('form.validationRouteRegex')
          break
        }
        if (!Number.isInteger(route.priority) || route.priority < 0 || route.priority > 10000) {
          errors.group = t('form.validationRoutePriority')
          break
        }
        if ((route.match_type === 'header' || route.match_type === 'query') && !route.match_name?.trim()) {
          errors.group = t('form.validationRouteName')
          break
        }
        if (!route.backend_indexes?.length) {
          errors.group = t('form.validationRouteBackends')
          break
        }
      }
    }
  } else {
    if (!form.target_addr.trim()) errors.target_addr = t('form.validationRequired')
    if (!Number.isInteger(listenPort) || listenPort < 1 || listenPort > 65535) {
      errors.listen_port = t('form.validationPort')
    }
    if (!Number.isInteger(targetPort) || targetPort < 1 || targetPort > 65535) {
      errors.target_port = t('form.validationPort')
    }
  }
  if (isHTTPS.value && form.acme_enabled && lines(form.acme_domains).length === 0) {
    errors.acme_domains = t('form.validationDomain')
  }
  if (
    isHTTPS.value &&
    form.acme_enabled &&
    acmeDirectoryChoice.value === 'custom' &&
    !/^https:\/\/\S+$/i.test(customAcmeDirectory.value.trim())
  ) {
    errors.acme_directory = t('form.validationAcmeDirectory')
  }
  if (isHTTPS.value && !form.acme_enabled && (!form.tls_cert_file.trim() || !form.tls_key_file.trim())) {
    errors.tls_cert_file = t('form.validationCert')
  }
  return Object.keys(errors).length === 0
}

async function installTemporaryCertificate(): Promise<void> {
  if (!form.id || !temporaryCert.value.trim() || !temporaryKey.value.trim()) return
  replacingCertificate.value = true
  try {
    await api.replaceCertificate(form.id, temporaryCert.value.trim(), temporaryKey.value.trim())
    temporaryCert.value = ''
    temporaryKey.value = ''
    pushToast('success', t('form.certInstalled'))
    emit('saved')
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.saveFailed'))
  } finally {
    replacingCertificate.value = false
  }
}

async function clearTemporaryCertificate(): Promise<void> {
  if (!form.id) return
  replacingCertificate.value = true
  try {
    await api.clearCertificate(form.id)
    temporaryCert.value = ''
    temporaryKey.value = ''
    pushToast('success', t('form.certCleared'))
    emit('saved')
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.saveFailed'))
  } finally {
    replacingCertificate.value = false
  }
}

function submitForm(): void {
  formEl.value?.requestSubmit()
}

async function save(): Promise<void> {
  if (busy.value) return
  if (!validate()) return
  submitting.value = true
  const acmeDirectory =
    acmeDirectoryChoice.value === 'custom'
      ? customAcmeDirectory.value.trim()
      : form.acme_directory
  const grouped = form.group_enabled
  const backends = grouped
    ? form.backends.map((backend) => ({
        ...backend,
        name: backend.name?.trim() ?? '',
        address: backend.address.trim(),
      }))
    : []
  const healthCheck = grouped
    ? { ...form.health_check, expected_status: [...(form.health_check.expected_status ?? [200])] }
    : { ...emptyForm().health_check, enabled: false }
  const routes = grouped && isL7.value
    ? form.http_routes.map((route) => ({
        ...route,
        match_name: route.match_name?.trim() ?? '',
        name: route.name?.trim() ?? '',
        backend_ids: undefined,
        backend_indexes: [...(route.backend_indexes ?? [])],
      }))
    : []
  const payload: CreateRuleInput = {
    name: form.name.trim(),
    listen_addr: form.listen_addr.trim() || '0.0.0.0',
    listen_port: Number(form.listen_port) || 0,
    protocol: form.protocol,
    target_addr: grouped ? '' : form.target_addr.trim(),
    target_port: grouped ? 0 : Number(form.target_port),
    comment: form.comment.trim(),
    enabled: form.enabled,
    add_firewall: form.add_firewall,
    target_scheme: form.target_scheme,
    tls_cert_file: form.tls_cert_file.trim(),
    tls_key_file: form.tls_key_file.trim(),
    acme_enabled: form.acme_enabled,
    acme_domains: lines(form.acme_domains),
    acme_email: form.acme_email.trim(),
    acme_directory: acmeDirectory,
    acme_cache_dir: form.acme_cache_dir.trim(),
    upstream_root_ca_file: form.upstream_root_ca_file.trim(),
    upstream_server_name: form.upstream_server_name.trim(),
    preserve_host: form.preserve_host,
    websocket_enabled: isL7.value ? form.websocket_enabled : undefined,
    sse_enabled: isL7.value ? form.sse_enabled : undefined,
    header_forwarding: isL7.value ? form.header_forwarding : undefined,
    waf_enabled: form.waf_enabled,
    waf_mode: form.waf_mode,
    waf_rule_files: lines(form.waf_rule_files),
    waf_directives: lines(form.waf_directives),
    waf_exclude_paths: lines(form.waf_exclude_paths),
    waf_request_body_limit: Number(form.waf_request_body_limit) || 0,
    waf_response_body_access: form.waf_response_body_access,
    backends,
    load_balance: form.load_balance,
    health_check: healthCheck,
    http_routes: routes,
  }
  try {
    if (form.id) await store.update(form.id, payload)
    else await store.create(payload)
    const message = consumeMessage()
    pushToast('success', form.id ? t('toast.ruleUpdated') : t('toast.ruleCreated'))
    if (message) pushToast('warning', message)
    emit('saved')
    emit('close')
  } catch (cause) {
    const message = cause instanceof Error ? cause.message : t('errors.generic')
    pushToast('danger', message)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <AppDrawer
    :open="props.open"
    :title="form.id ? t('form.editTitle') : t('form.addTitle')"
    :subtitle="t('form.sectionHint')"
    width="lg"
    @close="emit('close')"
  >
    <form ref="formEl" class="space-y-7" @submit.prevent="save">
      <section class="space-y-4">
        <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('form.basic') }}</h3>
        <AppInput id="rule-name" v-model="form.name" :label="t('form.name')" :placeholder="t('form.namePlaceholder')" required :error="errors.name" />
        <AppInput id="rule-comment" v-model="form.comment" :label="t('form.comment')" :placeholder="t('form.commentPlaceholder')" />
      </section>

      <section class="space-y-4">
        <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('form.listen') }}</h3>
        <div class="grid gap-4 sm:grid-cols-3">
          <div class="sm:col-span-2">
            <AppInput id="rule-listen-addr" v-model="form.listen_addr" :label="t('form.listenAddr')" :hint="t('form.listenAddrHint')" mono />
          </div>
          <AppInput id="rule-listen-port" v-model="form.listen_port" :label="t('form.listenPort')" type="number" :min="form.group_enabled && !isEditing ? 0 : 1" :max="65535" :required="!form.group_enabled || isEditing" :hint="form.group_enabled && !isEditing ? t('form.autoPortHint') : ''" mono :error="errors.listen_port" />
        </div>
        <AppSelect id="rule-protocol" v-model="form.protocol" :label="t('form.protocol')" :options="protocolOptions" />
      </section>

      <section class="space-y-4">
        <div class="flex items-center justify-between gap-4">
          <div>
            <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('form.target') }}</h3>
            <p class="mt-1 text-xs text-muted">{{ t('form.groupEnableHint') }}</p>
          </div>
          <AppSwitch id="rule-group" v-model="form.group_enabled" :label="t('form.groupEnable')" />
        </div>
        <div v-if="!form.group_enabled" class="grid gap-4 sm:grid-cols-3">
          <div class="sm:col-span-2">
            <AppInput id="rule-target-addr" v-model="form.target_addr" :label="t('form.targetAddr')" required mono :error="errors.target_addr" />
          </div>
          <AppInput id="rule-target-port" v-model="form.target_port" :label="t('form.targetPort')" type="number" :min="1" :max="65535" required mono :error="errors.target_port" />
        </div>
        <AppSelect v-if="isL7" id="rule-target-scheme" v-model="form.target_scheme" :label="t('form.targetScheme')" :options="schemeOptions" />
        <div v-if="isHTTPS" class="grid gap-4 sm:grid-cols-2">
          <AppInput
            id="rule-tls-cert"
            v-model="form.tls_cert_file"
            :label="t('form.tlsCert')"
            mono
            :required="!form.acme_enabled"
            :error="errors.tls_cert_file"
          />
          <AppInput id="rule-tls-key" v-model="form.tls_key_file" :label="t('form.tlsKey')" mono :required="!form.acme_enabled" />
        </div>
        <div v-if="isL7" class="grid gap-4 sm:grid-cols-2">
          <AppInput id="rule-upstream-ca" v-model="form.upstream_root_ca_file" :label="t('form.upstreamCA')" mono />
          <AppInput id="rule-upstream-server-name" v-model="form.upstream_server_name" :label="t('form.upstreamServerName')" mono />
        </div>
      </section>

      <section v-if="form.group_enabled" class="space-y-3">
        <BackendGroupEditor
          v-model:backends="form.backends"
          v-model:load-balance="form.load_balance"
          v-model:health-check="form.health_check"
          v-model:http-routes="form.http_routes"
          :is-l7="isL7"
        />
        <p v-if="errors.group" class="text-xs text-danger" role="alert">{{ errors.group }}</p>
      </section>

      <section class="space-y-4">
        <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('form.behavior') }}</h3>
        <AppSwitch id="rule-enabled" v-model="form.enabled" :label="t('form.enableNow')" />
        <AppSwitch id="rule-firewall" v-model="form.add_firewall" :label="t('form.addFirewall')" />
        <AppSwitch v-if="isL7" id="rule-preserve-host" v-model="form.preserve_host" :label="t('form.preserveHost')" />
        <AppSwitch v-if="isL7" id="rule-websocket" v-model="form.websocket_enabled" :label="t('form.websocketEnabled')" />
        <AppSwitch v-if="isL7" id="rule-sse" v-model="form.sse_enabled" :label="t('form.sseEnabled')" />
        <AppSwitch v-if="isL7" id="rule-forward-headers" v-model="form.header_forwarding" :label="t('form.headerForwarding')" />
      </section>

      <section v-if="isHTTPS" class="space-y-4 rounded-[var(--radius-card)] border border-border bg-surface-2/60 p-4">
        <div class="flex items-center justify-between gap-4">
          <div>
            <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('form.acme') }}</h3>
            <p class="mt-1 text-xs text-muted">{{ t('form.acmeHint') }}</p>
          </div>
          <AppSwitch id="rule-acme" v-model="form.acme_enabled" :label="t('form.acmeEnable')" />
        </div>
        <template v-if="form.acme_enabled">
          <AppTextarea
            id="rule-acme-domains"
            v-model="form.acme_domains"
            :label="t('form.acmeDomains')"
            :placeholder="t('form.acmeDomainsPlaceholder')"
            :rows="2"
          />
          <p v-if="errors.acme_domains" class="text-xs text-danger" role="alert">{{ errors.acme_domains }}</p>
          <div class="grid gap-4 sm:grid-cols-2">
            <AppInput id="rule-acme-email" v-model="form.acme_email" :label="t('form.acmeEmail')" type="email" />
            <AppSelect id="rule-acme-directory" v-model="acmeDirectoryChoice" :label="t('form.acmeDirectory')" :options="acmeDirectoryOptions" />
          </div>
          <AppInput v-if="acmeDirectoryChoice === 'custom'" id="rule-acme-directory-custom" v-model="customAcmeDirectory" :label="t('form.acmeCustomUrl')" placeholder="https://acme.example/directory" mono :error="errors.acme_directory" />
          <AppInput id="rule-acme-cache" v-model="form.acme_cache_dir" :label="t('form.acmeCacheDir')" mono />
        </template>
      </section>

      <section v-if="isHTTPS && form.id" class="space-y-3 rounded-[var(--radius-card)] border border-border bg-surface-2/60 p-4">
        <div class="flex items-center justify-between gap-3">
          <div>
            <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('form.temporaryCert') }}</h3>
            <p class="mt-1 text-xs text-muted">{{ t('form.temporaryCertHint') }}</p>
          </div>
          <AppBadge v-if="props.rule?.tls_state" tone="info">{{ tlsStateLabel(props.rule.tls_state) }}</AppBadge>
        </div>
        <AppTextarea id="rule-temp-cert" v-model="temporaryCert" :label="t('form.temporaryCertPEM')" :rows="3" />
        <AppTextarea id="rule-temp-key" v-model="temporaryKey" :label="t('form.temporaryKeyPEM')" :rows="3" />
        <div class="flex flex-wrap gap-2">
          <AppButton size="sm" variant="secondary" :loading="replacingCertificate" :disabled="!temporaryCert.trim() || !temporaryKey.trim()" @click="installTemporaryCertificate">
            {{ t('form.replaceCert') }}
          </AppButton>
          <AppButton size="sm" variant="ghost" :disabled="replacingCertificate" @click="clearTemporaryCertificate">
            {{ t('form.clearCert') }}
          </AppButton>
        </div>
      </section>

      <section v-if="isL7" class="space-y-4 rounded-[var(--radius-card)] border border-border bg-surface-2/60 p-4">
        <div class="flex items-center justify-between gap-4">
          <div>
            <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('form.waf') }}</h3>
            <p class="mt-1 text-xs text-muted">{{ t('form.sectionHint') }}</p>
          </div>
          <AppSwitch id="rule-waf" v-model="form.waf_enabled" :label="t('form.wafEnable')" />
        </div>
        <template v-if="form.waf_enabled">
          <div class="grid gap-4 sm:grid-cols-2">
            <AppSelect id="rule-waf-mode" v-model="form.waf_mode" :label="t('form.wafMode')" :options="wafModeOptions" />
            <AppInput
              id="rule-waf-body-limit"
              v-model="form.waf_request_body_limit"
              :label="t('form.wafBodyLimit')"
              type="number"
              :min="0"
              :hint="t('form.wafBodyLimitHint')"
              mono
            />
          </div>
          <AppTextarea id="rule-waf-directives" v-model="form.waf_directives" :label="t('form.wafDirectives')" :placeholder="t('form.wafDirectivesPlaceholder')" :rows="5" />
          <AppTextarea id="rule-waf-files" v-model="form.waf_rule_files" :label="t('form.wafRuleFiles')" :placeholder="t('form.wafRuleFilesPlaceholder')" :rows="2" />
          <AppTextarea id="rule-waf-exclude" v-model="form.waf_exclude_paths" :label="t('form.wafExcludePaths')" :placeholder="t('form.wafExcludePathsPlaceholder')" :rows="2" />
          <AppSwitch id="rule-waf-response" v-model="form.waf_response_body_access" :label="t('form.wafResponseAccess')" />
        </template>
      </section>
    </form>

    <template #footer>
      <div class="flex justify-end gap-2">
        <AppButton variant="secondary" @click="emit('close')">{{ t('common.cancel') }}</AppButton>
        <AppButton variant="primary" :loading="busy" :disabled="busy" @click="submitForm">{{ busy ? t('common.loading') : t('common.save') }}</AppButton>
      </div>
    </template>
  </AppDrawer>
</template>