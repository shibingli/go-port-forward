<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useMediaQuery, useStorage } from '@vueuse/core'
import Icon from '@/icons/Icon.vue'
import ToastHost from '@/components/ui/composites/ToastHost.vue'
import ConfirmDialog from '@/components/ui/composites/ConfirmDialog.vue'
import { setLocale, type Locale } from '@/i18n'
import { useTheme, type ThemeMode } from '@/composables/useTheme'
import { useMetaStore } from '@/stores/meta'

const { t, locale } = useI18n()
const route = useRoute()
const metaStore = useMetaStore()
const { mode, setMode } = useTheme()
const collapsed = useStorage('gpf.sidebar', false)
const mobileOpen = ref(false)
const isDesktop = useMediaQuery('(min-width: 1024px)')
const sidebarEl = ref<HTMLElement | null>(null)
const menuButton = ref<HTMLButtonElement | null>(null)
const sidebarHidden = computed(() => !isDesktop.value && !mobileOpen.value)

const allNavItems = [
  { to: '/', icon: 'lucide:layout-dashboard', label: 'nav.overview' },
  { to: '/hosts', icon: 'lucide:server', label: 'nav.hosts' },
  { to: '/diagnostics', icon: 'lucide:activity', label: 'nav.diagnostics' },
  { to: '/security', icon: 'lucide:shield-check', label: 'nav.security' },
  { to: '/waf', icon: 'lucide:shield-half', label: 'nav.waf' },
  { to: '/settings', icon: 'lucide:sliders-horizontal', label: 'nav.settings' },
] as const

// Hide remote host navigation when the backend disabled the feature.
// 后端禁用远程主机控制时隐藏对应导航。
const navItems = computed(() =>
  allNavItems.filter((item) => item.to !== '/hosts' || metaStore.meta?.remote_available !== false),
)

const title = computed(() => t((route.meta.titleKey as string) ?? 'nav.overview'))
const versionLabel = computed(() => (metaStore.meta?.version ?? '—').replace(/^v/, ''))
const themeIcon = computed(() =>
  mode.value === 'system' ? 'lucide:monitor' : mode.value === 'dark' ? 'lucide:moon' : 'lucide:sun',
)
const nextTheme = computed<ThemeMode>(() => {
  if (mode.value === 'system') return 'light'
  if (mode.value === 'light') return 'dark'
  return 'system'
})

function cycleTheme(): void {
  setMode(nextTheme.value)
}

function toggleLanguage(): void {
  const next: Locale = locale.value === 'zh-CN' ? 'en' : 'zh-CN'
  setLocale(next)
}

function isActive(path: string): boolean {
  return path === '/' ? route.path === '/' : route.path.startsWith(path)
}

function closeMobileSidebar(restoreFocus = false): void {
  mobileOpen.value = false
  if (restoreFocus) menuButton.value?.focus()
}

watch(mobileOpen, async (open) => {
  if (isDesktop.value) return
  document.body.classList.toggle('no-scroll', open)
  if (!open) return
  await nextTick()
  sidebarEl.value?.querySelector<HTMLElement>('a[href]')?.focus()
})

watch(isDesktop, (desktop) => {
  if (!desktop) return
  mobileOpen.value = false
  document.body.classList.remove('no-scroll')
})

onMounted(() => {
  void metaStore.load()
})

onBeforeUnmount(() => {
  document.body.classList.remove('no-scroll')
})
</script>

<template>
  <div class="min-h-screen">
    <a
      href="#main-content"
      class="sr-only focus:not-sr-only focus:absolute focus:left-4 focus:top-4 focus:z-50 focus:rounded-[var(--radius-control)] focus:bg-surface focus:px-3 focus:py-2 focus:text-sm focus:font-semibold focus:text-primary"
    >
      {{ t('nav.skipToContent') }}
    </a>
    <div
      class="fixed inset-0 z-30 bg-black/40 backdrop-blur-[1px] lg:hidden"
      :class="mobileOpen ? '' : 'hidden'"
      @click="closeMobileSidebar()"
    />

    <aside
      id="app-sidebar"
      ref="sidebarEl"
      :inert="sidebarHidden"
      :aria-hidden="sidebarHidden ? 'true' : undefined"
      :class="[
        collapsed ? 'lg:w-[76px]' : 'lg:w-[248px]',
        mobileOpen ? 'w-[248px] translate-x-0' : 'w-[248px] -translate-x-full',
      ]"
      class="fixed inset-y-0 left-0 z-40 flex flex-col border-r border-border bg-surface transition-[width,transform] duration-200 ease-out lg:translate-x-0"
      @keydown.esc="closeMobileSidebar(true)"
    >
      <div
        class="flex h-16 items-center gap-3 border-b border-border px-4"
        :class="collapsed ? 'lg:justify-center lg:gap-0 lg:px-0' : ''"
      >
        <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px] border border-primary/25 bg-primary-soft text-primary">
          <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">
            <circle cx="6" cy="6" r="2.2" />
            <circle cx="18" cy="12" r="2.2" />
            <circle cx="6" cy="18" r="2.2" />
            <path d="M8 7.2 16 11M8 16.8 16 13" stroke-linecap="round" />
          </svg>
        </span>
        <div class="min-w-0" :class="collapsed ? 'lg:hidden' : ''">
          <p class="truncate text-sm font-bold tracking-tight text-foreground">{{ t('app.name') }}</p>
          <p class="truncate text-[11px] text-subtle">{{ t('app.tagline') }}</p>
        </div>
      </div>

      <nav class="flex-1 space-y-1 overflow-y-auto px-2 py-4" :aria-label="t('app.name')">
        <RouterLink
          v-for="item in navItems"
          :key="item.to"
          :to="item.to"
          :title="collapsed ? t(item.label) : undefined"
          :aria-label="t(item.label)"
          :aria-current="isActive(item.to) ? 'page' : undefined"
          class="group flex items-center gap-3 rounded-[var(--radius-control)] px-3 py-2.5 text-sm font-medium transition"
          :class="[
            isActive(item.to)
              ? 'bg-primary-soft text-primary'
              : 'text-muted hover:bg-surface-2 hover:text-foreground',
            collapsed ? 'lg:justify-center lg:gap-0 lg:px-0' : '',
          ]"
          @click="mobileOpen = false"
        >
          <Icon :name="item.icon" :size="18" class="shrink-0" />
          <span class="truncate" :class="collapsed ? 'lg:hidden' : ''">{{ t(item.label) }}</span>
        </RouterLink>
      </nav>

      <div class="h-12 border-t border-border">
        <button
          type="button"
          class="hidden h-12 w-full items-center gap-3 px-3 text-sm text-muted transition hover:bg-surface-2 hover:text-foreground lg:flex"
          :class="collapsed ? 'lg:justify-center lg:gap-0 lg:px-0' : ''"
          :title="collapsed ? t('nav.expand') : t('nav.collapse')"
          @click="collapsed = !collapsed"
        >
          <Icon :name="collapsed ? 'lucide:panel-left-open' : 'lucide:panel-left-close'" :size="18" class="shrink-0" />
          <span :class="collapsed ? 'lg:hidden' : ''">{{ t('nav.collapse') }}</span>
        </button>
      </div>
    </aside>

    <div class="flex min-h-screen flex-col transition-[padding] duration-200" :class="collapsed ? 'lg:pl-[76px]' : 'lg:pl-[248px]'">
      <header class="sticky top-0 z-20 flex h-16 items-center gap-3 border-b border-border bg-surface/90 px-4 backdrop-blur lg:px-8">
        <button
          ref="menuButton"
          type="button"
          class="icon-button lg:hidden"
          :aria-label="t('nav.expand')"
          :aria-expanded="mobileOpen"
          aria-controls="app-sidebar"
          @click="mobileOpen = true"
        >
          <Icon name="lucide:menu" :size="20" />
        </button>
        <div class="min-w-0">
          <p class="truncate text-sm font-semibold text-foreground">{{ title }}</p>
          <p class="hidden text-[11px] text-subtle sm:block">{{ t('app.tagline') }}</p>
        </div>
        <div class="ml-auto flex items-center gap-2">
          <span class="hidden items-center gap-1.5 text-[11px] text-subtle sm:inline-flex">
            <span class="h-1.5 w-1.5 rounded-full" :class="metaStore.meta ? 'bg-success' : 'bg-subtle'" aria-hidden="true" />
            v{{ versionLabel }}
          </span>
          <button type="button" class="icon-button" :aria-label="t('settings.theme')" @click="cycleTheme">
            <Icon :name="themeIcon" :size="18" />
          </button>
          <button type="button" class="icon-button" :aria-label="t('settings.language')" @click="toggleLanguage">
            <Icon name="lucide:languages" :size="18" />
          </button>
        </div>
      </header>

      <main id="main-content" tabindex="-1" class="flex-1 px-4 py-6 lg:px-8 lg:py-8">
        <RouterView />
      </main>

      <footer class="flex h-12 items-center justify-center border-t border-border px-4 text-center text-[11px] text-subtle lg:px-8">
        {{ t('app.footer') }}
      </footer>
    </div>

    <ToastHost />
    <ConfirmDialog />
  </div>
</template>