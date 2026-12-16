import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api } from '@/api/client'
import type { AccessRule, AccessStatus, CreateAccessRuleInput, UpdateAccessRuleInput } from '@/types'

const emptyStatus: AccessStatus = {
  enabled: false,
  default_action: 'allow',
  rule_count: 0,
  geo_configured: false,
  geo_loaded: false,
  geo_countries: [],
}

export const useAccessStore = defineStore('access', () => {
  const rules = ref<AccessRule[]>([])
  const status = ref<AccessStatus>({ ...emptyStatus })
  const loading = ref(false)
  const error = ref('')
  const busy = ref<Set<string>>(new Set())
  // refreshSeq prevents overlapping access reads from installing out of order.
  // refreshSeq 防止重叠的访问规则读取乱序安装。
  let refreshSeq = 0

  function invalidateRefresh(): void {
    refreshSeq += 1
    loading.value = false
  }

  async function refresh(background = false): Promise<void> {
    const seq = ++refreshSeq
    if (!background) loading.value = true
    error.value = ''
    try {
      const [list, current] = await Promise.all([api.access.list(), api.access.status()])
      if (seq !== refreshSeq) return
      rules.value = list ?? []
      status.value = current ?? { ...emptyStatus }
    } catch (cause) {
      if (seq !== refreshSeq) return
      error.value = cause instanceof Error ? cause.message : String(cause)
      if (!background) throw cause
    } finally {
      if (seq === refreshSeq) loading.value = false
    }
  }

  function markBusy(id: string, value: boolean): void {
    const next = new Set(busy.value)
    if (value) next.add(id)
    else next.delete(id)
    busy.value = next
  }

  async function create(input: CreateAccessRuleInput): Promise<AccessRule> {
    const rule = await api.access.create(input)
    invalidateRefresh()
    rules.value = [...rules.value.filter((item) => item.id !== rule.id), rule]
    void refresh(true)
    return rule
  }

  async function update(id: string, input: UpdateAccessRuleInput): Promise<AccessRule> {
    markBusy(id, true)
    try {
      const rule = await api.access.update(id, input)
      invalidateRefresh()
      rules.value = rules.value.map((item) => (item.id === rule.id ? rule : item))
      void refresh(true)
      return rule
    } finally {
      markBusy(id, false)
    }
  }

  async function remove(id: string): Promise<void> {
    markBusy(id, true)
    try {
      await api.access.remove(id)
      invalidateRefresh()
      rules.value = rules.value.filter((item) => item.id !== id)
      void refresh(true)
    } finally {
      markBusy(id, false)
    }
  }

  return { rules, status, loading, error, busy, refresh, create, update, remove }
})