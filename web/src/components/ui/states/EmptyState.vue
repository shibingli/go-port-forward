<script setup lang="ts">
import Icon from '@/icons/Icon.vue'

withDefaults(
  defineProps<{
    icon?: string
    title: string
    description?: string
  }>(),
  { icon: 'lucide:inbox', description: '' },
)
</script>

<template>
  <div class="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center">
    <span class="flex h-12 w-12 items-center justify-center rounded-full border border-border bg-surface-2 text-subtle">
      <Icon :name="icon" :size="22" />
    </span>
    <div>
      <p class="text-sm font-semibold text-foreground">{{ title }}</p>
      <p v-if="description" class="mt-1 max-w-sm text-xs leading-5 text-muted">{{ description }}</p>
    </div>
    <slot />
  </div>
</template>