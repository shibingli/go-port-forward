import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api } from '@/api/client'
import type { CreateRuleInput, ForwardRule, Stats, UpdateRuleInput } from '@/types'

const emptyStats: Stats = {
  total_rules: 0,
  enabled_rules: 0,
  active_rules: 0,
  error_rules: 0,
  total_bytes_in: 0,
  total_bytes_out: 0,
  total_conns: 0,
  active_conns: 0,
  rejected_conns: 0,
  dropped_packets: 0,
}

export const useRulesStore = defineStore('rules', () => {
  const rules = ref<ForwardRule[]>([])
  const stats = ref<Stats>({ ...emptyStats })
  const loading = ref(false)
  const refreshing = ref(false)
  const error = ref('')
  const lastUpdated = ref('')
  const busy = ref<Set<string>>(new Set())
  // refreshSeq keeps the newest read; writes advance it so stale dashboard
  // responses cannot restore a rule that was just updated or deleted.
  // refreshSeq 保证最新读取生效；写操作推进它，避免过期看板响应恢复刚更新或删除的规则。
  let refreshSeq = 0

  function invalidateRefresh(): void {
    refreshSeq += 1
    refreshing.value = false
    loading.value = false
  }

  async function refresh(background = false): Promise<void> {
    const seq = ++refreshSeq
    refreshing.value = true
    if (!background) loading.value = true
    error.value = ''
    try {
      const dashboard = await api.dashboard()
      if (seq !== refreshSeq) return
      rules.value = dashboard.rules ?? []
      stats.value = dashboard.stats ?? { ...emptyStats }
      lastUpdated.value = new Date().toISOString()
    } catch (cause) {
      if (seq !== refreshSeq) return
      error.value = cause instanceof Error ? cause.message : String(cause)
      if (!background) throw cause
    } finally {
      if (seq === refreshSeq) {
        refreshing.value = false
        loading.value = false
      }
    }
  }

  function markBusy(id: string, value: boolean): void {
    const next = new Set(busy.value)
    if (value) next.add(id)
    else next.delete(id)
    busy.value = next
  }

  async function create(input: CreateRuleInput): Promise<ForwardRule> {
    const rule = await api.createRule(input)
    invalidateRefresh()
    rules.value = [...rules.value.filter((item) => item.id !== rule.id), rule]
    lastUpdated.value = new Date().toISOString()
    void refresh(true)
    return rule
  }

  async function update(id: string, input: UpdateRuleInput): Promise<ForwardRule> {
    markBusy(id, true)
    try {
      const rule = await api.updateRule(id, input)
      invalidateRefresh()
      rules.value = rules.value.map((item) => (item.id === rule.id ? rule : item))
      lastUpdated.value = new Date().toISOString()
      void refresh(true)
      return rule
    } finally {
      markBusy(id, false)
    }
  }

  async function remove(id: string): Promise<void> {
    markBusy(id, true)
    try {
      await api.deleteRule(id)
      invalidateRefresh()
      rules.value = rules.value.filter((item) => item.id !== id)
      lastUpdated.value = new Date().toISOString()
      void refresh(true)
    } finally {
      markBusy(id, false)
    }
  }

  async function toggle(rule: ForwardRule): Promise<ForwardRule> {
    markBusy(rule.id, true)
    try {
      const updated = await api.toggleRule(rule.id, !rule.enabled)
      invalidateRefresh()
      rules.value = rules.value.map((item) => (item.id === updated.id ? updated : item))
      lastUpdated.value = new Date().toISOString()
      void refresh(true)
      return updated
    } finally {
      markBusy(rule.id, false)
    }
  }

  return { rules, stats, loading, refreshing, error, lastUpdated, busy, refresh, create, update, remove, toggle }
})