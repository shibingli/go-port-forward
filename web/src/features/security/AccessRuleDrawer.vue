<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppDrawer from '@/components/ui/composites/AppDrawer.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppInput from '@/components/ui/primitives/AppInput.vue'
import AppSelect from '@/components/ui/primitives/AppSelect.vue'
import AppSwitch from '@/components/ui/primitives/AppSwitch.vue'
import { useAccessStore } from '@/stores/access'
import { pushToast } from '@/composables/useToast'
import type { AccessAction, AccessField, AccessRule, AccessRuleType } from '@/types'

const props = defineProps<{ open: boolean; rule: AccessRule | null }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const store = useAccessStore()

interface FormState {
  id: string
  name: string
  action: AccessAction
  type: AccessRuleType
  field: AccessField
  value: string
  priority: string
  enabled: boolean
}

const form = reactive<FormState>(emptyForm())
const errors = reactive<Record<string, string>>({})
const saving = computed(() => (form.id ? store.busy.has(form.id) : false))
const submitting = ref(false)
const busy = computed(() => submitting.value || saving.value)
const isRegex = computed(() => form.type === 'regex')

const actionOptions = computed(() => [
  { value: 'allow', label: t('security.allow') },
  { value: 'deny', label: t('security.deny') },
])

const typeOptions = computed(() => [
  { value: 'ip', label: t('security.typeIp') },
  { value: 'subnet', label: t('security.typeSubnet') },
  { value: 'domain', label: t('security.typeDomain') },
  { value: 'geo', label: t('security.typeGeo') },
  { value: 'regex', label: t('security.typeRegex') },
])

const fieldOptions = computed(() => [
  { value: 'host', label: t('security.fieldHost') },
  { value: 'path', label: t('security.fieldPath') },
  { value: 'ip', label: t('security.fieldIp') },
  { value: 'user_agent', label: t('security.fieldUserAgent') },
  { value: 'method', label: t('security.fieldMethod') },
])

const valuePlaceholder = computed(() => {
  switch (form.type) {
    case 'ip':
      return '203.0.113.7'
    case 'subnet':
      return '10.0.0.0/8'
    case 'domain':
      return 'example.com'
    case 'geo':
      return 'CN'
    default:
      return '^/admin'
  }
})

const valueHint = computed(() => {
  switch (form.type) {
    case 'domain':
      return t('security.domainHint')
    case 'geo':
      return t('security.geoHint')
    case 'regex':
      return t('security.regexHint')
    default:
      return ''
  }
})

function emptyForm(): FormState {
  return {
    id: '',
    name: '',
    action: 'allow',
    type: 'ip',
    field: 'host',
    value: '',
    priority: '100',
    enabled: true,
  }
}

function fromRule(rule: AccessRule): FormState {
  return {
    id: rule.id,
    name: rule.name,
    action: rule.action,
    type: rule.type,
    field: rule.field ?? 'host',
    value: rule.value,
    priority: String(rule.priority),
    enabled: rule.enabled,
  }
}

watch(
  () => props.open,
  (open) => {
    if (!open) return
    Object.assign(form, props.rule ? fromRule(props.rule) : emptyForm())
    for (const key of Object.keys(errors)) delete errors[key]
  },
  { immediate: true },
)

function validate(): boolean {
  for (const key of Object.keys(errors)) delete errors[key]
  if (!form.name.trim()) errors.name = t('security.validation')
  if (!form.value.trim()) errors.value = t('security.validation')
  const priority = Number(form.priority)
  if (!Number.isInteger(priority) || priority < 0 || priority > 10000) {
    errors.priority = t('security.validation')
  }
  return Object.keys(errors).length === 0
}

async function save(): Promise<void> {
  if (busy.value) return
  if (!validate()) return
  submitting.value = true
  const payload = {
    name: form.name.trim(),
    action: form.action,
    type: form.type,
    field: form.field,
    value: form.value.trim(),
    priority: Number(form.priority),
    enabled: form.enabled,
  }
  try {
    if (form.id) await store.update(form.id, payload)
    else await store.create(payload)
    pushToast('success', t('security.saved'))
    emit('saved')
    emit('close')
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.saveFailed'))
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <AppDrawer
    :open="props.open"
    :title="form.id ? t('common.edit') : t('security.addRule')"
    :subtitle="t('security.applyNote')"
    width="md"
    @close="emit('close')"
  >
    <form class="space-y-4" @submit.prevent="save">
      <AppInput id="acl-name" v-model="form.name" :label="t('security.name')" :placeholder="t('security.namePlaceholder')" required :error="errors.name" />
      <div class="grid gap-4 sm:grid-cols-2">
        <AppSelect id="acl-action" v-model="form.action" :label="t('security.action')" :options="actionOptions" />
        <AppSelect id="acl-type" v-model="form.type" :label="t('security.type')" :options="typeOptions" />
      </div>
      <AppSelect v-if="isRegex" id="acl-field" v-model="form.field" :label="t('security.regexField')" :options="fieldOptions" />
      <AppInput
        id="acl-value"
        v-model="form.value"
        :label="t('security.value')"
        :placeholder="valuePlaceholder"
        :hint="valueHint"
        mono
        required
        :error="errors.value"
      />
      <div class="grid gap-4 sm:grid-cols-2">
        <AppInput id="acl-priority" v-model="form.priority" :label="t('security.priority')" type="number" :min="0" :max="10000" mono :error="errors.priority" />
        <div class="pt-6">
          <AppSwitch id="acl-enabled" v-model="form.enabled" :label="t('common.enabled')" />
        </div>
      </div>
    </form>

    <template #footer>
      <div class="flex justify-end gap-2">
        <AppButton variant="secondary" @click="emit('close')">{{ t('common.cancel') }}</AppButton>
        <AppButton variant="primary" :loading="busy" :disabled="busy" @click="save">{{ t('common.save') }}</AppButton>
      </div>
    </template>
  </AppDrawer>
</template>