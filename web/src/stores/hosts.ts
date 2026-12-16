import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api } from '@/api/client'
import type { CreateHostInput, HostGroup, HostView, UpdateHostInput } from '@/types'

export interface HostGroupInput {
  name: string
  description: string
}

// useHostsStore owns remote host and group state for the management UI.
// useHostsStore 管理远程主机与分组的页面状态。
export const useHostsStore = defineStore('hosts', () => {
  const groups = ref<HostGroup[]>([])
  const hosts = ref<HostView[]>([])
  const loading = ref(false)
  const refreshing = ref(false)
  const error = ref('')
  const busy = ref<Set<string>>(new Set())
  const groupBusy = ref<Set<string>>(new Set())
  const lastUpdated = ref('')
  // refreshSeq drops responses from stale or overlapping reads. Writes advance
  // it so an older in-flight refresh can never overwrite a completed mutation.
  // refreshSeq 丢弃过期或重叠读取的响应；写操作会推进它，避免旧的刷新覆盖已完成的变更。
  let refreshSeq = 0

  function invalidateRefresh(): number {
    refreshSeq += 1
    refreshing.value = false
    loading.value = false
    return refreshSeq
  }

  async function refresh(background = false): Promise<void> {
    const seq = ++refreshSeq
    refreshing.value = true
    if (!background) loading.value = true
    error.value = ''
    try {
      const [groupList, hostList] = await Promise.all([api.hostGroups.list(), api.hosts.list()])
      if (seq !== refreshSeq) return
      groups.value = groupList ?? []
      hosts.value = hostList ?? []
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

  // sortHosts keeps the local list in the server's name/creation order.
  // sortHosts 按服务端的名称/创建顺序维护本地列表。
  function sortHosts(list: HostView[]): HostView[] {
    return [...list].sort((left, right) => {
      if (left.name !== right.name) return left.name.localeCompare(right.name)
      return left.created_at.localeCompare(right.created_at)
    })
  }

  function markBusy(target: typeof busy, id: string, value: boolean): void {
    const next = new Set(target.value)
    if (value) next.add(id)
    else next.delete(id)
    target.value = next
  }

  async function fetchHost(id: string): Promise<HostView> {
    const host = await api.hosts.get(id)
    const index = hosts.value.findIndex((item) => item.id === host.id)
    if (index >= 0) {
      const next = [...hosts.value]
      next[index] = host
      hosts.value = next
    }
    return host
  }

  async function createHost(input: CreateHostInput): Promise<HostView> {
    const host = await api.hosts.create(input)
    invalidateRefresh()
    hosts.value = sortHosts([...hosts.value, host])
    lastUpdated.value = new Date().toISOString()
    return host
  }

  async function updateHost(id: string, input: UpdateHostInput): Promise<HostView> {
    markBusy(busy, id, true)
    try {
      const host = await api.hosts.update(id, input)
      invalidateRefresh()
      hosts.value = sortHosts(hosts.value.map((item) => (item.id === host.id ? host : item)))
      lastUpdated.value = new Date().toISOString()
      return host
    } finally {
      markBusy(busy, id, false)
    }
  }

  async function removeHost(id: string): Promise<void> {
    markBusy(busy, id, true)
    try {
      await api.hosts.remove(id)
      invalidateRefresh()
      hosts.value = hosts.value.filter((item) => item.id !== id)
      lastUpdated.value = new Date().toISOString()
    } finally {
      markBusy(busy, id, false)
    }
  }

  async function resetFingerprint(id: string): Promise<HostView> {
    markBusy(busy, id, true)
    try {
      const host = await api.hosts.resetFingerprint(id)
      invalidateRefresh()
      hosts.value = hosts.value.map((item) => (item.id === host.id ? host : item))
      return host
    } finally {
      markBusy(busy, id, false)
    }
  }

  function sortGroups(list: HostGroup[]): HostGroup[] {
    return [...list].sort((left, right) => left.name.localeCompare(right.name))
  }

  async function createGroup(input: HostGroupInput): Promise<HostGroup> {
    const group = await api.hostGroups.create(input)
    groups.value = sortGroups([...groups.value, group])
    return group
  }

  async function updateGroup(id: string, input: HostGroupInput): Promise<HostGroup> {
    markBusy(groupBusy, id, true)
    try {
      const group = await api.hostGroups.update(id, input)
      groups.value = sortGroups(groups.value.map((item) => (item.id === group.id ? group : item)))
      return group
    } finally {
      markBusy(groupBusy, id, false)
    }
  }

  async function removeGroup(id: string): Promise<void> {
    markBusy(groupBusy, id, true)
    try {
      await api.hostGroups.remove(id)
      groups.value = groups.value.filter((item) => item.id !== id)
      hosts.value = hosts.value.filter((item) => item.group_id !== id)
    } finally {
      markBusy(groupBusy, id, false)
    }
  }

  return {
    groups,
    hosts,
    loading,
    refreshing,
    error,
    busy,
    groupBusy,
    lastUpdated,
    refresh,
    fetchHost,
    createHost,
    updateHost,
    removeHost,
    resetFingerprint,
    createGroup,
    updateGroup,
    removeGroup,
  }
})