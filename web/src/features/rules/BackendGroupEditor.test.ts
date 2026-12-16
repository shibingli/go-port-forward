import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it } from 'vitest'
import BackendGroupEditor from '@/features/rules/BackendGroupEditor.vue'
import { i18n } from '@/i18n'
import type { Backend, HealthCheck, HTTPRoute } from '@/types'

const baseBackend: Backend = {
  name: 'api',
  address: '10.0.0.10',
  port: 8080,
  weight: 1,
  enabled: true,
}

const baseHealth: HealthCheck = {
  enabled: false,
  type: 'tcp',
  interval_seconds: 10,
  timeout_seconds: 3,
  fail_threshold: 3,
  rise_threshold: 2,
}

beforeEach(() => {
  i18n.global.locale.value = 'en'
})

describe('BackendGroupEditor', () => {
  it('emits a new backend row', async () => {
    const wrapper = mount(BackendGroupEditor, {
      props: {
        isL7: true,
        backends: [baseBackend],
        loadBalance: 'round_robin',
        healthCheck: baseHealth,
        httpRoutes: [] as HTTPRoute[],
      },
      global: { plugins: [i18n] },
    })
    const addButton = wrapper.findAll('button').find((button) => button.text().includes('Add backend'))
    expect(addButton).toBeDefined()
    await addButton!.trigger('click')
    const emitted = wrapper.emitted('update:backends')
    expect(emitted).toBeTruthy()
    const next = emitted!.at(-1)?.[0] as Backend[]
    expect(next).toHaveLength(2)
    expect(next[1]?.enabled).toBe(true)
  })

  it('emits a route with all backend indexes', async () => {
    const wrapper = mount(BackendGroupEditor, {
      props: {
        isL7: true,
        backends: [baseBackend, { ...baseBackend, address: '10.0.0.11' }],
        loadBalance: 'round_robin',
        healthCheck: baseHealth,
        httpRoutes: [] as HTTPRoute[],
      },
      global: { plugins: [i18n] },
    })
    const addButton = wrapper.findAll('button').find((button) => button.text().includes('Add route'))
    expect(addButton).toBeDefined()
    await addButton!.trigger('click')
    const emitted = wrapper.emitted('update:httpRoutes')
    expect(emitted).toBeTruthy()
    const routes = emitted!.at(-1)?.[0] as HTTPRoute[]
    expect(routes).toHaveLength(1)
    expect(routes[0]?.backend_indexes).toEqual([0, 1])
  })

  it('emits health enable changes', async () => {
    const wrapper = mount(BackendGroupEditor, {
      props: {
        isL7: true,
        backends: [baseBackend],
        loadBalance: 'round_robin',
        healthCheck: baseHealth,
        httpRoutes: [] as HTTPRoute[],
      },
      global: { plugins: [i18n] },
    })
    const switches = wrapper.findAll('[role="switch"]')
    const healthSwitch = switches.at(-1)
    expect(healthSwitch).toBeDefined()
    await healthSwitch!.trigger('click')
    const emitted = wrapper.emitted('update:healthCheck')
    expect(emitted).toBeTruthy()
    const health = emitted!.at(-1)?.[0] as HealthCheck
    expect(health.enabled).toBe(true)
  })
})