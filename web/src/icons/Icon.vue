<script setup lang="ts">
import { Icon as IconifyIcon } from '@iconify/vue/offline'

// Icon renders a registered local Iconify icon with accessible labeling.
// Icon 渲染已注册的本地 Iconify 图标并提供可访问标签。
withDefaults(
  defineProps<{
    name: string
    size?: number | string
    label?: string
  }>(),
  {
    size: 18,
    label: '',
  },
)
</script>

<template>
  <IconifyIcon
    :icon="name"
    :width="size"
    :height="size"
    :aria-hidden="label ? undefined : true"
    :aria-label="label || undefined"
    :role="label ? 'img' : undefined"
    inline
  />
</template>