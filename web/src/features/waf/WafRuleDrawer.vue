<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppDrawer from '@/components/ui/composites/AppDrawer.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppInput from '@/components/ui/primitives/AppInput.vue'
import AppSelect from '@/components/ui/primitives/AppSelect.vue'
import AppSwitch from '@/components/ui/primitives/AppSwitch.vue'
import AppTextarea from '@/components/ui/primitives/AppTextarea.vue'
import Icon from '@/icons/Icon.vue'
import { useRulesStore } from '@/stores/rules'
import { pushToast } from '@/composables/useToast'
import type { ForwardRule, WafMode } from '@/types'

const props = defineProps<{ open: boolean; rule: ForwardRule | null }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const store = useRulesStore()

interface DirectiveRow {
  key: number
  text: string
}

const form = reactive({
  enabled: false,
  mode: 'block' as WafMode,
  directives: [] as DirectiveRow[],
  ruleFiles: '',
  excludePaths: '',
  bodyLimit: '0',
  responseAccess: false,
})
const errors = reactive<Record<string, string>>({})
const saving = ref(false)
const dragging = ref<number | null>(null)
let nextKey = 1

const modeOptions = computed(() => [
  { value: 'block', label: t('waf.modeBlock') },
  { value: 'detect', label: t('waf.modeDetect') },
])

function flatten(value: string): string[] {
  return value
    .split('\n')
    .map((item) => item.trim())
    .filter(Boolean)
}

function load(rule: ForwardRule | null): void {
  for (const key of Object.keys(errors)) delete errors[key]
  if (!rule) return
  form.enabled = rule.waf_enabled ?? false
  form.mode = rule.waf_mode === 'detect' ? 'detect' : 'block'
  form.directives = (rule.waf_directives ?? []).map((text) => ({ key: nextKey++, text }))
  form.ruleFiles = (rule.waf_rule_files ?? []).join('\n')
  form.excludePaths = (rule.waf_exclude_paths ?? []).join('\n')
  form.bodyLimit = String(rule.waf_request_body_limit ?? 0)
  form.responseAccess = rule.waf_response_body_access ?? false
}

watch(
  () => props.open,
  (open) => {
    if (open) load(props.rule)
  },
  { immediate: true },
)

function addDirective(): void {
  form.directives.push({ key: nextKey++, text: '' })
}

function removeDirective(index: number): void {
  form.directives.splice(index, 1)
}

function moveDirective(index: number, offset: number): void {
  const target = index + offset
  if (target < 0 || target >= form.directives.length) return
  const [item] = form.directives.splice(index, 1)
  if (item) form.directives.splice(target, 0, item)
}

function startDrag(index: number, event: DragEvent): void {
  dragging.value = index
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', String(index))
  }
}

function dropAt(index: number, event: DragEvent): void {
  event.preventDefault()
  const source = dragging.value ?? Number(event.dataTransfer?.getData('text/plain') ?? -1)
  dragging.value = null
  if (!Number.isInteger(source) || source < 0 || source === index || source >= form.directives.length) return
  const [item] = form.directives.splice(source, 1)
  if (!item) return
  form.directives.splice(index, 0, item)
}

function validate(): boolean {
  for (const key of Object.keys(errors)) delete errors[key]
  const bodyLimit = Number(form.bodyLimit)
  if (!Number.isInteger(bodyLimit) || bodyLimit < 0 || bodyLimit > 64 << 20) {
    errors.body = t('waf.validationBodyLimit')
  }
  if (form.enabled && form.mode === 'off') {
    errors.mode = t('waf.validationMode')
  }
  return Object.keys(errors).length === 0
}

async function save(): Promise<void> {
  if (saving.value || !props.rule || !validate()) return
  saving.value = true
  try {
    await store.update(props.rule.id, {
      waf_enabled: form.enabled,
      waf_mode: form.mode,
      waf_directives: form.directives.map((row) => row.text.trim()).filter(Boolean),
      waf_rule_files: flatten(form.ruleFiles),
      waf_exclude_paths: flatten(form.excludePaths),
      waf_request_body_limit: Number(form.bodyLimit) || 0,
      waf_response_body_access: form.responseAccess,
    })
    pushToast('success', t('waf.saved'))
    emit('saved')
    emit('close')
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <AppDrawer :open="props.open" :title="t('waf.drawerTitle')" :subtitle="props.rule?.name ?? ''" width="lg" @close="emit('close')">
    <form class="space-y-6" @submit.prevent="save">
      <section class="space-y-4 rounded-[var(--radius-card)] border border-border bg-surface-2/60 p-4">
        <div class="flex items-center justify-between gap-4">
          <div>
            <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('waf.engine') }}</h3>
            <p class="mt-1 text-xs leading-5 text-muted">{{ t('waf.engineHint') }}</p>
          </div>
          <AppSwitch id="waf-enabled" v-model="form.enabled" :label="t('waf.enable')" />
        </div>
        <div v-if="form.enabled" class="grid gap-4 sm:grid-cols-2">
          <AppSelect id="waf-mode" v-model="form.mode" :label="t('waf.mode')" :options="modeOptions" />
          <AppInput id="waf-body-limit" v-model="form.bodyLimit" :label="t('waf.bodyLimit')" type="number" :min="0" :max="67108864" mono :error="errors.body" />
        </div>
        <AppSwitch v-if="form.enabled" id="waf-response-access" v-model="form.responseAccess" :label="t('waf.responseAccess')" />
      </section>

      <section class="space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 class="text-xs font-bold uppercase tracking-[0.12em] text-subtle">{{ t('waf.directives') }}</h3>
            <p class="mt-1 text-xs leading-5 text-muted">{{ t('waf.directivesHint') }}</p>
          </div>
          <AppButton size="sm" variant="secondary" type="button" @click="addDirective">
            <Icon name="lucide:plus" :size="14" />
            {{ t('waf.addDirective') }}
          </AppButton>
        </div>
        <p v-if="form.directives.length === 0" class="rounded-[var(--radius-control)] border border-dashed border-border px-3 py-4 text-center text-xs text-muted">
          {{ t('waf.directivesEmpty') }}
        </p>
        <ul class="space-y-2">
          <li
            v-for="(row, index) in form.directives"
            :key="row.key"
            draggable="true"
            class="flex items-start gap-2 rounded-[var(--radius-control)] border border-border bg-surface p-2.5"
            @dragstart="startDrag(index, $event)"
            @dragend="dragging = null"
            @dragover.prevent
            @drop="dropAt(index, $event)"
          >
            <span class="mt-2 cursor-grab text-subtle" :title="t('waf.dragHint')" aria-hidden="true">
              <Icon name="lucide:grip-vertical" :size="16" />
            </span>
            <div class="min-w-0 flex-1">
              <AppInput :id="`waf-directive-${row.key}`" v-model="row.text" :label="t('waf.directive', { index: index + 1 })" placeholder="SecRule ..." mono />
            </div>
            <div class="flex items-center gap-1 pt-4">
              <button type="button" class="icon-button" :aria-label="t('waf.moveUp')" :disabled="index === 0" @click="moveDirective(index, -1)">
                <Icon name="lucide:arrow-up" :size="15" />
              </button>
              <button type="button" class="icon-button" :aria-label="t('waf.moveDown')" :disabled="index === form.directives.length - 1" @click="moveDirective(index, 1)">
                <Icon name="lucide:arrow-down" :size="15" />
              </button>
              <button type="button" class="icon-button icon-button--danger" :aria-label="t('common.delete')" @click="removeDirective(index)">
                <Icon name="lucide:trash" :size="15" />
              </button>
            </div>
          </li>
        </ul>
      </section>

      <section class="grid gap-4 sm:grid-cols-2">
        <AppTextarea id="waf-rule-files" v-model="form.ruleFiles" :label="t('waf.ruleFiles')" :rows="3" :placeholder="t('waf.ruleFilesHint')" />
        <AppTextarea id="waf-exclude-paths" v-model="form.excludePaths" :label="t('waf.excludePaths')" :rows="3" :placeholder="t('waf.excludePathsHint')" />
      </section>
    </form>

    <template #footer>
      <div class="flex justify-end gap-2">
        <AppButton variant="secondary" @click="emit('close')">{{ t('common.cancel') }}</AppButton>
        <AppButton variant="primary" :loading="saving" :disabled="saving" @click="save">{{ t('common.save') }}</AppButton>
      </div>
    </template>
  </AppDrawer>
</template>