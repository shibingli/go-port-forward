<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppDrawer from '@/components/ui/composites/AppDrawer.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppInput from '@/components/ui/primitives/AppInput.vue'
import AppSelect from '@/components/ui/primitives/AppSelect.vue'
import AppTextarea from '@/components/ui/primitives/AppTextarea.vue'
import Icon from '@/icons/Icon.vue'
import { useHostsStore } from '@/stores/hosts'
import { pushToast } from '@/composables/useToast'
import { HOST_PROTOCOL_PORTS, parseTags } from '@/features/hosts/hostUtils'
import type { CreateHostInput, HostAuthType, HostProtocol, HostView, UpdateHostInput } from '@/types'

const props = defineProps<{ open: boolean; host: HostView | null }>()
const emit = defineEmits<{ close: []; saved: [host?: HostView] }>()
const { t } = useI18n()
const store = useHostsStore()

interface FormState {
  id: string
  group_id: string
  name: string
  address: string
  protocol: HostProtocol
  port: string
  username: string
  auth_type: HostAuthType
  password: string
  private_key: string
  passphrase: string
  description: string
  tags: string
  fingerprint: string
}

const form = reactive<FormState>(emptyForm())
const errors = reactive<Record<string, string>>({})
const saving = ref(false)
const resettingFingerprint = ref(false)
const confirmingFingerprint = ref(false)
const originalAuthType = ref<HostAuthType>('none')

const isEditing = computed(() => Boolean(form.id))
const title = computed(() => (isEditing.value ? t('hosts.form.editTitle') : t('hosts.form.addTitle')))
const isSSH = computed(() => form.protocol === 'ssh')
const authTypeChanged = computed(() => isEditing.value && form.auth_type !== originalAuthType.value)
const requiresNewSecret = computed(() => !isEditing.value || authTypeChanged.value)
const fingerprintLabel = computed(() =>
  form.protocol === 'rdp' ? t('hosts.form.rdpFingerprint') : t('hosts.form.fingerprint'),
)
const fingerprintHint = computed(() =>
  form.protocol === 'rdp' ? t('hosts.form.rdpFingerprintHint') : t('hosts.form.fingerprintHint'),
)
const storedSecretHint = computed(() =>
  isEditing.value && isSSH.value && !authTypeChanged.value && form.auth_type !== 'none'
    ? t('hosts.form.clearSecretHint')
    : '',
)
const passwordHint = computed(() => {
  if (!isEditing.value || authTypeChanged.value) return ''
  return props.host?.has_password ? t('hosts.form.passwordKeepHint') : ''
})
const privateKeyHint = computed(() => {
  if (!isEditing.value || authTypeChanged.value) return ''
  if (form.private_key) return t('hosts.form.privateKeyReplaceHint')
  return props.host?.has_private_key ? t('hosts.form.privateKeyKeepHint') : ''
})
const passphraseHint = computed(() => {
  if (!isEditing.value || authTypeChanged.value) return ''
  if (form.private_key) return ''
  return props.host?.has_private_key ? t('hosts.form.passphraseKeepHint') : ''
})

const protocolOptions = computed(() => [
  { value: 'ssh', label: t('hosts.protocol.ssh') },
  { value: 'rdp', label: t('hosts.protocol.rdp') },
  { value: 'vnc', label: t('hosts.protocol.vnc') },
])

const authOptions = computed(() => [
  { value: 'none', label: t('hosts.form.authNone') },
  { value: 'password', label: t('hosts.form.authPassword') },
  { value: 'key', label: t('hosts.form.authKey') },
])

const groupOptions = computed(() => [
  { value: '', label: t('hosts.ungrouped') },
  ...store.groups.map((group) => ({ value: group.id, label: group.name })),
])

function emptyForm(): FormState {
  return {
    id: '',
    group_id: '',
    name: '',
    address: '',
    protocol: 'ssh',
    port: String(HOST_PROTOCOL_PORTS.ssh),
    username: '',
    auth_type: 'password',
    password: '',
    private_key: '',
    passphrase: '',
    description: '',
    tags: '',
    fingerprint: '',
  }
}

function fromHost(host: HostView): FormState {
  return {
    id: host.id,
    group_id: host.group_id,
    name: host.name,
    address: host.address,
    protocol: host.protocol,
    port: String(host.port),
    username: host.username,
    auth_type: host.auth_type,
    password: '',
    private_key: '',
    passphrase: '',
    description: host.description,
    tags: host.tags.join(', '),
    fingerprint: host.fingerprint ?? '',
  }
}

watch(
  () => props.open,
  (open) => {
    if (!open) {
      // Never retain typed secrets in the component after the drawer closes. |
      // 抽屉关闭后不得在组件中保留已输入的机密。
      form.password = ''
      form.private_key = ''
      form.passphrase = ''
      return
    }
    Object.assign(form, props.host ? fromHost(props.host) : emptyForm())
    originalAuthType.value = form.auth_type
    resettingFingerprint.value = false
    confirmingFingerprint.value = false
    for (const key of Object.keys(errors)) delete errors[key]
  },
  { immediate: true },
)

// Only SSH consumes stored credentials; VNC prompts per session and RDP files
// never contain passwords, so clear the auth form for those protocols.
// 仅 SSH 使用已存凭证；VNC 每次会话提示输入，RDP 文件不含密码，因此这些协议清空认证表单。
watch(
  () => form.protocol,
  (next) => {
    if (next === 'ssh') {
      if (!isEditing.value && form.auth_type === 'none') {
        form.auth_type = 'password'
      }
      return
    }
    form.auth_type = 'none'
    form.password = ''
    form.private_key = ''
    form.passphrase = ''
  },
  { flush: 'sync' },
)

// Protocol changes move an untouched port field to the protocol default.
// 切换协议时，仅在端口未被手动修改时应用该协议的默认端口。
watch(
  () => form.protocol,
  (next, previous) => {
    if (!previous) return
    const current = form.port.trim()
    if (current === '' || current === String(HOST_PROTOCOL_PORTS[previous])) {
      form.port = String(HOST_PROTOCOL_PORTS[next])
    }
  },
  { flush: 'sync' },
)

function validate(): boolean {
  for (const key of Object.keys(errors)) delete errors[key]
  if (!form.name.trim()) errors.name = t('hosts.form.validationName')
  if (!form.address.trim()) errors.address = t('hosts.form.validationAddress')
  const port = Number(form.port)
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    errors.port = t('hosts.form.validationPort')
  }
  // Credentials are required for new hosts and whenever the auth method changes.
  // 新建主机以及切换认证方式时必须提供凭证。
  if (isSSH.value && requiresNewSecret.value && form.auth_type === 'password' && !form.password) {
    errors.password = t('hosts.form.validationPassword')
  }
  if (isSSH.value && requiresNewSecret.value && form.auth_type === 'key' && !form.private_key.trim()) {
    errors.private_key = t('hosts.form.validationKey')
  }
  const tags = parseTags(form.tags)
  if (tags.length > 16) {
    errors.tags = t('hosts.form.validationTagsCount')
  } else if (tags.some((tag) => !/^[A-Za-z0-9._-]{1,32}$/.test(tag))) {
    errors.tags = t('hosts.form.validationTagsFormat')
  }
  return Object.keys(errors).length === 0
}

async function resetFingerprint(): Promise<void> {
  if (!form.id || resettingFingerprint.value) return
  resettingFingerprint.value = true
  try {
    const updated = await store.resetFingerprint(form.id)
    form.fingerprint = updated.fingerprint ?? ''
    confirmingFingerprint.value = false
    pushToast('success', t('hosts.form.fingerprintReset'))
    emit('saved', updated)
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.saveFailed'))
  } finally {
    resettingFingerprint.value = false
  }
}

async function save(): Promise<void> {
  if (!validate() || saving.value) return
  saving.value = true
  const effectiveAuth: HostAuthType = isSSH.value ? form.auth_type : 'none'
  const base = {
    group_id: form.group_id,
    name: form.name.trim(),
    address: form.address.trim(),
    port: Number(form.port),
    protocol: form.protocol,
    username: form.username.trim(),
    auth_type: effectiveAuth,
    description: form.description.trim(),
    tags: parseTags(form.tags),
  }
  try {
    let saved: HostView
    if (form.id) {
      const update: UpdateHostInput = { ...base }
      if (isSSH.value && effectiveAuth === 'password' && form.password) update.password = form.password
      if (isSSH.value && effectiveAuth === 'key' && form.private_key) update.private_key = form.private_key
      if (isSSH.value && effectiveAuth === 'key' && form.passphrase) update.passphrase = form.passphrase
      saved = await store.updateHost(form.id, update)
    } else {
      const input: CreateHostInput = {
        ...base,
        password: isSSH.value && effectiveAuth === 'password' ? form.password : '',
        private_key: isSSH.value && effectiveAuth === 'key' ? form.private_key : '',
        passphrase: isSSH.value && effectiveAuth === 'key' ? form.passphrase : '',
      }
      saved = await store.createHost(input)
    }
    pushToast('success', isEditing.value ? t('hosts.updated') : t('hosts.created'))
    emit('saved', saved)
    emit('close')
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <AppDrawer
    :open="props.open"
    :title="title"
    :subtitle="t('hosts.form.secretNotice')"
    width="lg"
    @close="emit('close')"
  >
    <form class="space-y-6" @submit.prevent="save">
      <section class="space-y-4">
        <h3 class="text-xs font-semibold uppercase tracking-[0.08em] text-subtle">{{ t('hosts.form.basic') }}</h3>
        <AppInput
          id="host-name"
          v-model="form.name"
          :label="t('hosts.form.name')"
          :placeholder="t('hosts.form.namePlaceholder')"
          required
          :error="errors.name"
        />
        <div class="grid gap-4 sm:grid-cols-2">
          <AppSelect id="host-group" v-model="form.group_id" :label="t('hosts.form.group')" :options="groupOptions" />
          <AppSelect id="host-protocol" v-model="form.protocol" :label="t('hosts.form.protocol')" :options="protocolOptions" />
        </div>
        <div class="grid gap-4 sm:grid-cols-[1fr_120px]">
          <AppInput
            id="host-address"
            v-model="form.address"
            :label="t('hosts.form.address')"
            :placeholder="t('hosts.form.addressPlaceholder')"
            mono
            required
            :error="errors.address"
          />
          <AppInput
            id="host-port"
            v-model="form.port"
            :label="t('hosts.form.port')"
            type="number"
            :min="1"
            :max="65535"
            mono
            required
            :error="errors.port"
          />
        </div>
        <p class="-mt-2 text-xs text-subtle">{{ t('hosts.form.portHint') }}</p>
      </section>

      <section class="space-y-4 border-t border-border pt-5">
        <h3 class="text-xs font-semibold uppercase tracking-[0.08em] text-subtle">{{ t('hosts.form.authSection') }}</h3>
        <div class="grid gap-4 sm:grid-cols-2">
          <AppInput id="host-username" v-model="form.username" :label="t('hosts.form.username')" :placeholder="t('hosts.form.usernamePlaceholder')" mono />
          <AppSelect v-if="isSSH" id="host-auth" v-model="form.auth_type" :label="t('hosts.form.auth')" :options="authOptions" />
        </div>
        <p v-if="!isSSH" class="-mt-2 text-xs leading-5 text-subtle">{{ t('hosts.form.nonSshAuthHint') }}</p>
        <p v-if="storedSecretHint" class="-mt-2 text-xs leading-5 text-subtle">{{ storedSecretHint }}</p>
        <p v-if="authTypeChanged && isSSH" class="-mt-2 text-xs leading-5 text-warning" role="status">
          {{ t('hosts.form.authChangedHint') }}
        </p>
        <AppInput
          v-if="isSSH && form.auth_type === 'password'"
          id="host-password"
          v-model="form.password"
          :label="t('hosts.form.password')"
          :placeholder="t('hosts.form.passwordPlaceholder')"
          :hint="passwordHint"
          type="password"
          autocomplete="new-password"
          :error="errors.password"
        />
        <template v-if="isSSH && form.auth_type === 'key'">
          <AppTextarea
            id="host-private-key"
            v-model="form.private_key"
            :label="t('hosts.form.privateKey')"
            :placeholder="t('hosts.form.privateKeyPlaceholder')"
            :hint="privateKeyHint"
            :rows="5"
          />
          <p v-if="errors.private_key" class="-mt-2 text-xs text-danger" role="alert">{{ errors.private_key }}</p>
          <AppInput
            id="host-passphrase"
            v-model="form.passphrase"
            :label="t('hosts.form.passphrase')"
            :placeholder="t('hosts.form.passphrasePlaceholder')"
            :hint="passphraseHint"
            type="password"
            autocomplete="new-password"
          />
        </template>
      </section>

      <section v-if="isEditing && form.fingerprint" class="space-y-3 border-t border-border pt-5">
        <h3 class="text-xs font-semibold uppercase tracking-[0.08em] text-subtle">{{ t('hosts.form.security') }}</h3>
        <div class="rounded-[var(--radius-control)] border border-border bg-surface-2 px-3.5 py-3">
          <p class="field-label">{{ fingerprintLabel }}</p>
          <p class="mono break-all text-xs leading-5 text-foreground">{{ form.fingerprint }}</p>
          <p class="mt-1.5 text-xs leading-5 text-subtle">{{ fingerprintHint }}</p>
        </div>
        <AppButton v-if="!confirmingFingerprint" size="sm" variant="secondary" :loading="resettingFingerprint" @click="confirmingFingerprint = true">
          <Icon v-if="!resettingFingerprint" name="lucide:fingerprint-pattern" :size="15" />
          {{ t('hosts.form.resetFingerprint') }}
        </AppButton>
        <div
          v-else
          class="rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft p-3"
          role="alertdialog"
          :aria-label="t('hosts.form.fingerprintResetTitle')"
        >
          <p class="text-sm font-semibold text-danger">{{ t('hosts.form.fingerprintResetTitle') }}</p>
          <p class="mt-1 text-xs leading-5 text-danger/85">{{ t('hosts.form.fingerprintResetBody', { name: form.name.trim() || '—' }) }}</p>
          <div class="mt-2.5 flex justify-end gap-2">
            <AppButton size="sm" variant="ghost" :disabled="resettingFingerprint" @click="confirmingFingerprint = false">
              {{ t('common.cancel') }}
            </AppButton>
            <AppButton size="sm" variant="danger" :loading="resettingFingerprint" @click="resetFingerprint">
              {{ t('hosts.form.resetFingerprint') }}
            </AppButton>
          </div>
        </div>
      </section>

      <section class="space-y-4 border-t border-border pt-5">
        <h3 class="text-xs font-semibold uppercase tracking-[0.08em] text-subtle">{{ t('hosts.form.meta') }}</h3>
        <AppTextarea
          id="host-description"
          v-model="form.description"
          :label="t('hosts.form.description')"
          :placeholder="t('hosts.form.descriptionPlaceholder')"
          :rows="2"
          :mono="false"
        />
        <AppInput
          id="host-tags"
          v-model="form.tags"
          :label="t('hosts.form.tags')"
          :placeholder="t('hosts.form.tagsPlaceholder')"
          :hint="t('hosts.form.tagsHint')"
          :error="errors.tags"
        />
      </section>
    </form>

    <template #footer>
      <div class="flex justify-end gap-2">
        <AppButton variant="secondary" @click="emit('close')">{{ t('common.cancel') }}</AppButton>
        <AppButton variant="primary" :loading="saving" @click="save">{{ t('common.save') }}</AppButton>
      </div>
    </template>
  </AppDrawer>
</template>