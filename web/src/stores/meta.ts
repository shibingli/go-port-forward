import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api } from '@/api/client'
import type { MetaData } from '@/types'

export const useMetaStore = defineStore('meta', () => {
  const meta = ref<MetaData | null>(null)
  const loading = ref(false)
  const error = ref('')

  async function load(): Promise<void> {
    if (meta.value || loading.value) return
    loading.value = true
    error.value = ''
    try {
      meta.value = await api.meta()
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : String(cause)
    } finally {
      loading.value = false
    }
  }

  return { meta, loading, error, load }
})