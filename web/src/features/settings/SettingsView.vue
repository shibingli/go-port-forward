<script setup lang="ts">
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/icons/Icon.vue'
import AppButton from '@/components/ui/primitives/AppButton.vue'
import { setLocale, type Locale } from '@/i18n'
import { useTheme, type ThemeMode } from '@/composables/useTheme'
import { useMetaStore } from '@/stores/meta'
import { formatDateTime } from '@/composables/useFormat'

const { t, locale } = useI18n()
const { mode, setMode } = useTheme()
const metaStore = useMetaStore()

const themes: Array<{ value: ThemeMode; icon: string; label: string }> = [
  { value: 'system', icon: 'lucide:monitor', label: 'settings.themeSystem' },
  { value: 'light', icon: 'lucide:sun', label: 'settings.themeLight' },
  { value: 'dark', icon: 'lucide:moon', label: 'settings.themeDark' },
]

const languages: Array<{ value: Locale; label: string }> = [
  { value: 'zh-CN', label: 'settings.zh' },
  { value: 'en', label: 'settings.en' },
]

function chooseLanguage(value: Locale): void {
  setLocale(value)
}

onMounted(() => {
  void metaStore.load()
})
</script>

<template>
  <div class="mx-auto max-w-4xl space-y-6">
    <header>
      <h1 class="text-2xl font-bold tracking-tight text-foreground">{{ t('settings.title') }}</h1>
      <p class="mt-1 text-sm text-muted">{{ t('settings.subtitle') }}</p>
    </header>

    <section class="surface-card p-6">
      <h2 class="text-sm font-semibold text-foreground">{{ t('settings.appearance') }}</h2>
      <div class="mt-4 grid gap-3 sm:grid-cols-3">
        <button
          v-for="theme in themes"
          :key="theme.value"
          type="button"
          class="flex items-center gap-3 rounded-[var(--radius-control)] border px-4 py-3 text-left transition"
          :class="mode === theme.value ? 'border-primary bg-primary-soft text-primary' : 'border-border bg-surface hover:bg-surface-2'"
          :aria-pressed="mode === theme.value"
          @click="setMode(theme.value)"
        >
          <Icon :name="theme.icon" :size="18" />
          <span class="text-sm font-medium">{{ t(theme.label) }}</span>
          <Icon v-if="mode === theme.value" name="lucide:check" :size="16" class="ml-auto" />
        </button>
      </div>

      <h2 class="mt-8 text-sm font-semibold text-foreground">{{ t('settings.language') }}</h2>
      <div class="mt-4 flex flex-wrap gap-2">
        <AppButton
          v-for="language in languages"
          :key="language.value"
          size="sm"
          :variant="locale === language.value ? 'primary' : 'secondary'"
          @click="chooseLanguage(language.value)"
        >
          {{ t(language.label) }}
        </AppButton>
      </div>
    </section>

    <section class="surface-card p-6">
      <h2 class="text-sm font-semibold text-foreground">{{ t('settings.about') }}</h2>
      <dl class="mt-4 grid gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
        <div class="flex justify-between gap-3 border-b border-border pb-2">
          <dt class="text-muted">{{ t('settings.version') }}</dt>
          <dd class="mono text-foreground">{{ metaStore.meta?.version ?? '—' }}</dd>
        </div>
        <div class="flex justify-between gap-3 border-b border-border pb-2">
          <dt class="text-muted">{{ t('settings.commit') }}</dt>
          <dd class="mono truncate text-foreground">{{ metaStore.meta?.commit ?? '—' }}</dd>
        </div>
        <div class="flex justify-between gap-3 border-b border-border pb-2">
          <dt class="text-muted">{{ t('settings.buildTime') }}</dt>
          <dd class="mono text-foreground">{{ formatDateTime(metaStore.meta?.build_time, locale) }}</dd>
        </div>
        <div class="flex justify-between gap-3 border-b border-border pb-2">
          <dt class="text-muted">{{ t('settings.goVersion') }}</dt>
          <dd class="mono text-foreground">{{ metaStore.meta?.go_version ?? '—' }}</dd>
        </div>
        <div class="flex justify-between gap-3 border-b border-border pb-2">
          <dt class="text-muted">{{ t('settings.platform') }}</dt>
          <dd class="mono text-foreground">{{ metaStore.meta ? `${metaStore.meta.os}/${metaStore.meta.arch}` : '—' }}</dd>
        </div>
      </dl>
      <p class="mt-4 flex items-center gap-2 text-xs text-muted">
        <Icon name="lucide:wifi-off" :size="15" />
        {{ t('settings.offline') }}
      </p>
    </section>

    <section class="rounded-[var(--radius-card)] border border-warning/30 bg-warning-soft p-6 text-warning">
      <h2 class="flex items-center gap-2 text-sm font-semibold">
        <Icon name="lucide:shield-exclamation-point" :size="17" />
        {{ t('settings.securityNote') }}
      </h2>
      <p class="mt-2 text-xs leading-5 opacity-90">{{ t('settings.securityHint') }}</p>
    </section>
  </div>
</template>