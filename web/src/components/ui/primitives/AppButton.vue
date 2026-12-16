<script setup lang="ts">
import Icon from '@/icons/Icon.vue'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'success'
type Size = 'sm' | 'md'

const props = withDefaults(
  defineProps<{
    variant?: Variant
    size?: Size
    type?: 'button' | 'submit' | 'reset'
    disabled?: boolean
    loading?: boolean
    block?: boolean
  }>(),
  {
    variant: 'secondary',
    size: 'md',
    type: 'button',
    disabled: false,
    loading: false,
    block: false,
  },
)

const emit = defineEmits<{ click: [event: MouseEvent] }>()

const variants: Record<Variant, string> = {
  primary:
    'border-transparent bg-primary text-white hover:bg-primary-strong dark:text-[#06201d]',
  secondary:
    'border-border bg-surface text-foreground hover:border-border-strong hover:bg-surface-2',
  ghost: 'border-transparent bg-transparent text-muted hover:bg-surface-2 hover:text-foreground',
  danger:
    'border-transparent bg-danger text-white hover:brightness-95 dark:text-[#2a0e0c]',
  success:
    'border-transparent bg-success text-white hover:brightness-95 dark:text-[#0d2111]',
}

const sizes: Record<Size, string> = {
  sm: 'h-8 px-3 text-xs',
  md: 'h-9 px-4 text-sm',
}
</script>

<template>
  <button
    :type="props.type"
    :disabled="props.disabled || props.loading"
    :aria-busy="props.loading || undefined"
    :class="[
      'inline-flex items-center justify-center gap-2 rounded-[var(--radius-control)] border font-semibold transition disabled:cursor-not-allowed disabled:opacity-55',
      variants[props.variant],
      sizes[props.size],
      props.block ? 'w-full' : '',
    ]"
    @click="emit('click', $event)"
  >
    <Icon v-if="props.loading" name="lucide:loader-circle" :size="16" class="animate-spin" />
    <slot />
  </button>
</template>