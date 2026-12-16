<script setup lang="ts">
type Tone = 'neutral' | 'success' | 'warning' | 'danger' | 'info' | 'primary'

const props = withDefaults(defineProps<{ tone?: Tone; dot?: boolean }>(), {
  tone: 'neutral',
  dot: false,
})

const tones: Record<Tone, string> = {
  neutral: 'bg-surface-2 text-muted border-border',
  success: 'bg-success-soft text-success border-success/25',
  warning: 'bg-warning-soft text-warning border-warning/25',
  danger: 'bg-danger-soft text-danger border-danger/25',
  info: 'bg-info-soft text-info border-info/25',
  primary: 'bg-primary-soft text-primary border-primary/25',
}

const dots: Record<Tone, string> = {
  neutral: 'bg-subtle',
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-danger',
  info: 'bg-info',
  primary: 'bg-primary',
}
</script>

<template>
  <span :class="['inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-semibold', tones[props.tone]]">
    <span v-if="props.dot" :class="['h-1.5 w-1.5 rounded-full', dots[props.tone]]" aria-hidden="true" />
    <slot />
  </span>
</template>