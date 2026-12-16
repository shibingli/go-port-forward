<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppModal from '@/components/ui/composites/AppModal.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import AppInput from '@/components/ui/primitives/AppInput.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import { ApiError } from '@/api/client'
import { useHostsStore } from '@/stores/hosts'
import { pushToast } from '@/composables/useToast'
import type { HostGroup } from '@/types'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const store = useHostsStore()

const form = reactive({ id: '', name: '', description: '' })
const errors = reactive<Record<string, string>>({})
const formError = ref('')
const saving = ref(false)
const deleting = ref(false)
const pendingDelete = ref<HostGroup | null>(null)

const countByGroup = computed(() => {
  const counts = new Map<string, number>()
  for (const host of store.hosts) {
    counts.set(host.group_id, (counts.get(host.group_id) ?? 0) + 1)
  }
  return counts
})

watch(
  () => props.open,
  (open) => {
    if (open) resetForm()
  },
  { immediate: true },
)

function resetForm(): void {
  form.id = ''
  form.name = ''
  form.description = ''
  formError.value = ''
  pendingDelete.value = null
  for (const key of Object.keys(errors)) delete errors[key]
}

function startEdit(group: HostGroup): void {
  form.id = group.id
  form.name = group.name
  form.description = group.description
  formError.value = ''
  pendingDelete.value = null
  for (const key of Object.keys(errors)) delete errors[key]
}

function hostCount(groupId: string): number {
  return countByGroup.value.get(groupId) ?? 0
}

async function save(): Promise<void> {
  // Guard synchronously: the disabled attribute only updates after a render tick.
  // 同步防重：disabled 属性要到下一次渲染才生效。
  if (saving.value) return
  for (const key of Object.keys(errors)) delete errors[key]
  formError.value = ''
  if (!form.name.trim()) {
    errors.name = t('hosts.groupsModal.validationName')
    return
  }
  saving.value = true
  try {
    const input = { name: form.name.trim(), description: form.description.trim() }
    if (form.id) {
      await store.updateGroup(form.id, input)
      pushToast('success', t('hosts.groupsModal.updated'))
    } else {
      await store.createGroup(input)
      pushToast('success', t('hosts.groupsModal.created'))
    }
    resetForm()
  } catch (cause) {
    formError.value = cause instanceof Error ? cause.message : t('errors.saveFailed')
    pushToast('danger', formError.value)
  } finally {
    saving.value = false
  }
}

async function remove(group: HostGroup): Promise<void> {
  if (deleting.value) return
  deleting.value = true
  formError.value = ''
  try {
    await store.removeGroup(group.id)
    pushToast('success', t('hosts.groupsModal.deleted'))
    if (form.id === group.id) resetForm()
    pendingDelete.value = null
  } catch (cause) {
    pendingDelete.value = null
    if (cause instanceof ApiError && cause.status === 409) {
      formError.value = t('hosts.groupsModal.notEmpty')
      pushToast('danger', formError.value)
      return
    }
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.deleteFailed'))
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <AppModal
    :open="props.open"
    :title="t('hosts.groupsModal.title')"
    :subtitle="t('hosts.groupsModal.subtitle')"
    width="md"
    @close="emit('close')"
  >
    <form class="space-y-4" @submit.prevent="save">
      <div class="grid gap-4 sm:grid-cols-2">
        <AppInput
          id="group-name"
          v-model="form.name"
          :label="t('hosts.groupsModal.name')"
          :placeholder="t('hosts.groupsModal.namePlaceholder')"
          required
          :error="errors.name"
        />
        <AppInput
          id="group-description"
          v-model="form.description"
          :label="t('hosts.groupsModal.description')"
          :placeholder="t('hosts.groupsModal.descriptionPlaceholder')"
        />
      </div>
      <p v-if="formError" class="rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft px-3 py-2 text-xs text-danger" role="alert">
        {{ formError }}
      </p>
      <div class="flex items-center gap-2">
        <AppButton variant="primary" size="sm" :loading="saving" @click="save">
          <Icon :name="form.id ? 'lucide:check' : 'lucide:folder-plus'" :size="15" />
          {{ form.id ? t('hosts.groupsModal.save') : t('hosts.groupsModal.create') }}
        </AppButton>
        <AppButton v-if="form.id" variant="ghost" size="sm" @click="resetForm">
          {{ t('hosts.groupsModal.cancelEdit') }}
        </AppButton>
      </div>
    </form>

    <div class="mt-6 border-t border-border pt-4">
      <EmptyState
        v-if="store.groups.length === 0"
        icon="lucide:folder-plus"
        :title="t('hosts.groupsModal.emptyTitle')"
        :description="t('hosts.groupsModal.emptyBody')"
      />
      <ul v-else class="divide-y divide-border" :aria-label="t('hosts.groupsModal.listAria')">
        <li v-for="group in store.groups" :key="group.id" class="flex flex-wrap items-start gap-3 py-3">
          <span class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--radius-control)] bg-surface-2 text-primary">
            <Icon name="lucide:folder" :size="16" />
          </span>
          <div class="min-w-0 flex-1">
            <p class="truncate text-sm font-semibold text-foreground">{{ group.name }}</p>
            <p v-if="group.description" class="truncate text-xs text-muted">{{ group.description }}</p>
            <p class="mono mt-0.5 text-[11px] text-subtle">{{ t('hosts.groupsModal.hostCount', { count: hostCount(group.id) }) }}</p>
          </div>
          <div v-if="pendingDelete?.id === group.id" class="w-full basis-full rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft p-3" role="alertdialog" :aria-label="t('hosts.groupsModal.deleteTitle')">
            <p class="text-sm font-semibold text-danger">{{ t('hosts.groupsModal.deleteTitle') }}</p>
            <p class="mt-1 text-xs leading-5 text-danger/85">{{ t('hosts.groupsModal.deleteBody', { name: group.name }) }}</p>
            <div class="mt-2.5 flex justify-end gap-2">
              <AppButton size="sm" variant="ghost" :disabled="deleting" @click="pendingDelete = null">
                {{ t('common.cancel') }}
              </AppButton>
              <AppButton size="sm" variant="danger" :loading="deleting" @click="remove(group)">
                {{ t('common.delete') }}
              </AppButton>
            </div>
          </div>
          <div v-else class="flex items-center gap-1">
            <button
              type="button"
              class="icon-button"
              :aria-label="t('hosts.groupsModal.edit')"
              :title="t('hosts.groupsModal.edit')"
              :disabled="store.groupBusy.has(group.id)"
              @click="startEdit(group)"
            >
              <Icon name="lucide:pencil" :size="15" />
            </button>
            <button
              type="button"
              class="icon-button icon-button--danger"
              :aria-label="t('common.delete')"
              :title="t('common.delete')"
              :disabled="store.groupBusy.has(group.id)"
              @click="pendingDelete = group"
            >
              <Icon name="lucide:trash" :size="15" />
            </button>
          </div>
        </li>
      </ul>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <AppButton variant="secondary" @click="emit('close')">{{ t('common.close') }}</AppButton>
      </div>
    </template>
  </AppModal>
</template>