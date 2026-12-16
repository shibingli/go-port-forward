<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppBadge from '@/components/ui/primitives/AppBadge.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import EmptyState from '@/components/ui/states/EmptyState.vue'
import Icon from '@/icons/Icon.vue'
import WafRuleDrawer from '@/features/waf/WafRuleDrawer.vue'
import { useRulesStore } from '@/stores/rules'
import { pushToast } from '@/composables/useToast'
import type { ForwardRule } from '@/types'

const { t } = useI18n()
const store = useRulesStore()
const drawerOpen = ref(false)
const editing = ref<ForwardRule | null>(null)

const l7Rules = computed(() =>
  store.rules.filter((rule) => rule.protocol === 'http' || rule.protocol === 'https'),
)
const enabledCount = computed(() => l7Rules.value.filter((rule) => rule.waf_enabled).length)
const detectCount = computed(
  () => l7Rules.value.filter((rule) => rule.waf_enabled && rule.waf_mode === 'detect').length,
)

function openRule(rule: ForwardRule): void {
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

function modeLabel(rule: ForwardRule): string {
  if (!rule.waf_enabled) return t('common.disabled')
  return rule.waf_mode === 'detect' ? t('waf.modeDetect') : t('waf.modeBlock')
}

onMounted(() => {
  void refresh()
})
</script>

<template>
  <div class="mx-auto max-w-[1500px] space-y-6">
    <header class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-foreground">{{ t('waf.title') }}</h1>
        <p class="mt-1 text-sm text-muted">{{ t('waf.subtitle') }}</p>
      </div>
      <div class="flex items-center gap-2">
        <AppButton size="sm" variant="secondary" :loading="store.refreshing" @click="refresh">
          <Icon v-if="!store.refreshing" name="lucide:refresh-cw" :size="16" />
          {{ t('common.refresh') }}
        </AppButton>
      </div>
    </header>

    <section class="grid gap-3 sm:grid-cols-3">
      <div class="surface-card p-4">
        <p class="text-xs text-subtle">{{ t('waf.httpRules') }}</p>
        <p class="mono mt-1 text-2xl font-semibold text-foreground">{{ l7Rules.length }}</p>
      </div>
      <div class="surface-card p-4">
        <p class="text-xs text-subtle">{{ t('waf.enabledRules') }}</p>
        <p class="mono mt-1 text-2xl font-semibold text-success">{{ enabledCount }}</p>
      </div>
      <div class="surface-card p-4">
        <p class="text-xs text-subtle">{{ t('waf.detectRules') }}</p>
        <p class="mono mt-1 text-2xl font-semibold text-warning">{{ detectCount }}</p>
      </div>
    </section>

    <div v-if="store.error" class="flex items-center gap-2 rounded-[var(--radius-control)] border border-danger/30 bg-danger-soft px-4 py-3 text-sm text-danger" role="alert">
      <Icon name="lucide:circle-exclamation-point" :size="16" />
      <span class="flex-1">{{ store.error }}</span>
      <button type="button" class="icon-button" :aria-label="t('common.retry')" @click="refresh">
        <Icon name="lucide:refresh-cw" :size="16" />
      </button>
    </div>

    <section class="surface-card overflow-hidden">
      <div class="border-b border-border px-5 py-4">
        <h2 class="text-sm font-semibold text-foreground">{{ t('waf.ruleList') }}</h2>
        <p class="mt-0.5 text-xs text-muted">{{ t('waf.ruleListHint') }}</p>
      </div>

      <div v-if="store.loading && store.rules.length === 0" class="space-y-2 p-5">
        <div v-for="index in 4" :key="index" class="h-12 animate-pulse rounded bg-surface-2" />
      </div>

      <EmptyState
        v-else-if="l7Rules.length === 0 && !store.error"
        icon="lucide:shield-half"
        :title="t('waf.emptyTitle')"
        :description="t('waf.emptyBody')"
      />

      <div v-else class="overflow-x-auto">
        <table class="w-full min-w-[760px] text-sm">
          <thead class="bg-surface-2/60">
            <tr>
              <th class="table-head px-5 py-2.5" scope="col">{{ t('form.name') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('form.listenPort') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('waf.status') }}</th>
              <th class="table-head px-3 py-2.5" scope="col">{{ t('waf.mode') }}</th>
              <th class="table-head px-3 py-2.5 text-right" scope="col">{{ t('waf.directives') }}</th>
              <th class="table-head px-3 py-2.5 text-right" scope="col">{{ t('waf.ruleFiles') }}</th>
              <th class="table-head px-5 py-2.5 text-right" scope="col">{{ t('hosts.tableActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="rule in l7Rules" :key="rule.id" class="border-t border-border transition hover:bg-surface-2/60">
              <td class="px-5 py-3">
                <p class="font-medium text-foreground">{{ rule.name }}</p>
                <p class="mono mt-0.5 text-[11px] text-subtle">{{ rule.listen_addr }}:{{ rule.listen_port }} · {{ rule.protocol.toUpperCase() }}</p>
              </td>
              <td class="mono px-3 py-3 text-xs text-muted">{{ rule.listen_port }}</td>
              <td class="px-3 py-3">
                <AppBadge :tone="rule.waf_enabled ? 'success' : 'neutral'">
                  {{ rule.waf_enabled ? t('common.enabled') : t('common.disabled') }}
                </AppBadge>
              </td>
              <td class="px-3 py-3 text-xs text-muted">{{ modeLabel(rule) }}</td>
              <td class="mono px-3 py-3 text-right text-xs text-muted">{{ (rule.waf_directives ?? []).length }}</td>
              <td class="mono px-3 py-3 text-right text-xs text-muted">{{ (rule.waf_rule_files ?? []).length }}</td>
              <td class="px-5 py-3 text-right">
                <AppButton size="sm" variant="secondary" @click="openRule(rule)">
                  <Icon name="lucide:sliders-horizontal" :size="15" />
                  {{ t('waf.configure') }}
                </AppButton>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <WafRuleDrawer :open="drawerOpen" :rule="editing" @close="drawerOpen = false" @saved="refresh" />
  </div>
</template>