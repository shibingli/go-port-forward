import { createRouter, createWebHistory } from 'vue-router'
import { i18n } from '@/i18n'

// Router uses history mode with lazy-loaded feature views.
// 路由使用 history 模式并按需加载功能视图。
export const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/',
      name: 'overview',
      component: () => import('@/features/dashboard/DashboardView.vue'),
      meta: { titleKey: 'nav.overview' },
    },
    {
      path: '/diagnostics',
      name: 'diagnostics',
      component: () => import('@/features/diagnostics/DiagnosticsView.vue'),
      meta: { titleKey: 'nav.diagnostics' },
    },
    {
      path: '/security',
      name: 'security',
      component: () => import('@/features/security/SecurityView.vue'),
      meta: { titleKey: 'nav.security' },
    },
    {
      path: '/waf',
      name: 'waf',
      component: () => import('@/features/waf/WafView.vue'),
      meta: { titleKey: 'nav.waf' },
    },
    {
      path: '/hosts',
      name: 'hosts',
      component: () => import('@/features/hosts/HostsView.vue'),
      meta: { titleKey: 'nav.hosts' },
    },
    {
      path: '/hosts/:id/ssh',
      name: 'host-ssh',
      component: () => import('@/features/hosts/SshTerminalView.vue'),
      meta: { titleKey: 'hosts.terminal.sshTitle' },
    },
    {
      path: '/hosts/:id/vnc',
      name: 'host-vnc',
      component: () => import('@/features/hosts/VncViewerView.vue'),
      meta: { titleKey: 'hosts.terminal.vncTitle' },
    },
    {
      path: '/hosts/:id/rdp',
      name: 'host-rdp',
      component: () => import('@/features/hosts/RdpViewerView.vue'),
      meta: { titleKey: 'hosts.terminal.rdpTitle' },
    },
    {
      path: '/settings',
      name: 'settings',
      component: () => import('@/features/settings/SettingsView.vue'),
      meta: { titleKey: 'nav.settings' },
    },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

// afterEach keeps the document title aligned with the active route.
// afterEach 使文档标题与当前路由保持一致。
router.afterEach((to) => {
  const appName = i18n.global.t('app.name')
  const key = typeof to.meta.titleKey === 'string' ? to.meta.titleKey : ''
  const page = key ? i18n.global.t(key) : ''
  document.title = page ? `${page} · ${appName}` : appName
})