<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppBadge from '@/components/ui/primitives/AppBadge.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import AccessRuleDrawer from '@/features/security/AccessRuleDrawer.vue'
import { useAccessStore } from '@/stores/access'
import { useConfirm } from '@/composables/useConfirm'
import { pushToast } from '@/composables/useToast'
import type { AccessRule } from '@/types'

const { t } = useI18n()
const store = useAccessStore()
const { confirmAction } = useConfirm()

const drawerOpen = ref(false)
const editing = ref<AccessRule | null>(null)

const statusCards = computed(() => [
  { label: t('security.defaultAction'), value: store.status.default_action === 'deny' ? t('security.deny') : t('security.allow'), icon: 'lucide:scale' },
  { label: t('security.ruleCount'), value: String(store.status.rule_count), icon: 'lucide:list-filter' },
  {
    label: t('security.geo'),
    value: store.status.geo_loaded ? t('security.geoLoaded', { count: store.status.geo_countries?.length ?? 0 }) : t('security.geoMissing'),
    icon: 'lucide:earth',
  },
])

function actionTone(action: string): 'success' | 'danger' {
  return action === 'allow' ? 'success' : 'danger'
}

function typeLabel(type: string): string {
  return t(`security.type${type.charAt(0).toUpperCase()}${type.slice(1)}`)
}

function openCreate(): void {
  editing.value = null
  drawerOpen.value = true
}

function openEdit(rule: AccessRule): void {
  editing.value = rule
  drawerOpen.value = true
}

async function refresh(): Promise<void> {
  try {
    await store.refresh()
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.loadFailed'))
  }
}

async function toggle(rule: AccessRule): Promise<void> {
  try {
    await store.update(rule.id, { enabled: !rule.enabled })
    pushToast('success', t('security.saved'))
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.toggleFailed'))
  }
}

async function remove(rule: AccessRule): Promise<void> {
  const confirmed = await confirmAction({
    title: t('security.deleteTitle'),
    message: t('security.deleteBody', { name: rule.name }),
    confirmLabel: t('common.delete'),
    danger: true,
  })
  if (!confirmed) return
  try {
    await store.remove(rule.id)
    pushToast('success', t('toast.ruleDeleted'))
  } catch (cause) {
    pushToast('danger', cause instanceof Error ? cause.message : t('errors.deleteFailed'))
  }
}

onMounted(() => {
  void refresh()
})
</script>

<template>
  <div class="mx-auto max-w-[1500px] space-y-6">
    <header class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-foreground">{{ t('security.title') }}</h1>
        <p class="mt-1 text-sm text-muted">{{ t('security.subtitle') }}</p>
      </div>
      <div class="flex items-center gap-2">
        <AppButton size="sm" variant="secondary" :loading="store.loading" @click="refresh">
          <Icon v-if="!store.loading" name="lucide:refresh-cw" :size="16" />
          {{ t('common.refresh') }}
        </AppButton>
        <AppButton size="sm" variant="primary" @click="openCreate">
          <Icon name="lucide:plus" :size="16" />
          {{ t('security.addRule') }}
        </AppButton>
      </div>
    </header>

    <div
      class="flex items-start gap-3 rounded-[var(--radius-control)] border px-4 py-3 text-sm"
      :class="store.status.enabled ? 'border-success/30 bg-success-soft text-success' : 'border-warning/30 bg-warning-soft text-warning'"
    >
      <Icon :name="store.status.enabled ? 'lucide:shield-check' : 'lucide:shield-off'" :size="17" class="mt-0.5 shrink-0" />
      <div class="flex-1">
        <p class="font-semibold">{{ store.status.enabled ? t('security.enabled') : t('security.disabled') }}</p>
        <p class="mt-0.5 text-xs opacity-80">{{ t('security.applyNote') }}</p>
        <p v-if="store.status.geo_configured && !store.status.geo_loaded" class="mt-1 text-xs font-medium">{{ t('security.geoConfigured') }}</p>
      </div>
    </div>

    <section class="grid gap-3 sm:grid-cols-3">
      <article v-for="card in statusCards" :key="card.label" class="surface-card flex items-center gap-3 p-4">
        <span class="flex h-10 w-10 items-center justify-center rounded-[10px] bg-surface-2 text-primary">
          <Icon :name="card.icon" :size="18" />
        </span>
        <div class="min-w-0">
          <p class="text-[11px] font-semibold uppercase tracking-[0.08em] text-subtle">{{ card.label }}</p>
          <p class="mt-0.5 truncate text-sm font-semibold text-foreground">{{ card.value }}</p>
        </div>
      </article>
    </section>

    <div v-if="store.error" class="flex items-center gap-2 rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft px-4 py-3 text-sm text-danger" role="alert">
      <Icon name="lucide:circle-exclamation-point" :size="16" />
      <span class="flex-1">{{ store.error }}</span>
    </div>

    <section class="surface-card overflow-hidden">
      <div class="border-b border-border px-5 py-4">
        <h2 class="text-sm font-semibold text-foreground">{{ t('security.rulesTitle') }}</h2>
        <p class="mt-0.5 text-xs text-muted">{{ t('security.rulesSubtitle') }}</p>
      </div>

      <div v-if="store.loading && store.rules.length === 0" class="space-y-2 p-5">
        <div v-for="index in 4" :key="index" class="h-12 animate-pulse rounded bg-surface-2" />
      </div>
      <EmptyState
        v-else-if="store.rules.length === 0 && !store.error"
        icon="lucide:shield-plus"
        :title="t('security.emptyTitle')"
        :description="t('security.emptyBody')"
      >
        <AppButton size="sm" variant="primary" @click="openCreate">
          <Icon name="lucide:plus" :size="16" />
          {{ t('security.addRule') }}
        </AppButton>
      </EmptyState>
      <div v-else class="overflow-x-auto">
        <table class="w-full min-w-[760px] text-sm">
          <thead class="bg-surface-2/60">
            <tr>
              <th class="table-head px-5 py-2.5" scope="col">{{ t('security.priority') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('security.name') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('security.action') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('security.type') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('security.field') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('security.value') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('common.enabled') }}</th>
              <th class="table-head px-5 py-2.5 text-right" scope="col">{{ t('common.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="rule in store.rules" :key="rule.id" class="border-t border-border transition hover:bg-surface-2/60" :class="rule.enabled ? '' : 'opacity-60'">
              <td class="mono px-5 py-3 text-xs text-muted">{{ rule.priority }}</td>
              <td class="px-3 py-3 font-medium text-foreground">{{ rule.name }}</td>
              <td class="px-3 py-3"><AppBadge :tone="actionTone(rule.action)">{{ t(`security.${rule.action}`) }}</AppBadge></td>
              <td class="px-3 py-3 text-xs text-muted">{{ typeLabel(rule.type) }}</td>
              <td class="px-3 py-3 text-xs text-muted">{{ rule.type === 'regex' ? rule.field : '—' }}</td>
              <td class="mono max-w-[260px] truncate px-3 py-3 text-xs text-muted" :title="rule.value">{{ rule.value }}</td>
              <td class="px-3 py-3">
                <span :class="['inline-flex h-2 w-2 rounded-full', rule.enabled ? 'bg-success' : 'bg-subtle']" :aria-label="rule.enabled ? t('common.enabled') : t('common.disabled')" />
              </td>
              <td class="px-5 py-3">
                <div class="flex items-center justify-end gap-1">
                  <button type="button" class="icon-button" :aria-label="t('common.edit')" :title="t('common.edit')" @click="openEdit(rule)">
                    <Icon name="lucide:pencil" :size="16" />
                  </button>
                  <button
                    type="button"
                    class="icon-button"
                    :aria-label="rule.enabled ? t('common.disabled') : t('common.enabled')"
                    :title="rule.enabled ? t('common.disabled') : t('common.enabled')"
                    :disabled="store.busy.has(rule.id)"
                    @click="toggle(rule)"
                  >
                    <Icon :name="rule.enabled ? 'lucide:toggle-right' : 'lucide:toggle-left'" :size="16" />
                  </button>
                  <button type="button" class="icon-button icon-button--danger" :aria-label="t('common.delete')" :title="t('common.delete')" :disabled="store.busy.has(rule.id)" @click="remove(rule)">
                    <Icon name="lucide:trash" :size="16" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <AccessRuleDrawer :open="drawerOpen" :rule="editing" @close="drawerOpen = false" @saved="refresh" />
  </div>
</template>