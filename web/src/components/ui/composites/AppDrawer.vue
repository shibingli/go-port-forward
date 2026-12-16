<script setup lang="ts">
import { ref } from 'vue'
import Icon from '@/icons/Icon.vue'
import { useFocusTrap } from '@/composables/useFocusTrap'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    subtitle?: string
    width?: 'md' | 'lg' | 'xl'
  }>(),
  { subtitle: '', width: 'lg' },
)

const emit = defineEmits<{ close: [] }>()
const panel = ref<HTMLElement | null>(null)

const widths = {
  md: 'max-w-lg',
  lg: 'max-w-2xl',
  xl: 'max-w-4xl',
}

useFocusTrap(
  () => props.open,
  panel,
  () => emit('close'),
)
</script>

<template>
  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-200 ease-out"
      enter-from-class="opacity-0"
      enter-to-class="opacity-100"
      leave-active-class="transition duration-150 ease-in"
      leave-from-class="opacity-100"
      leave-to-class="opacity-0"
    >
      <div v-if="props.open" class="fixed inset-0 z-40 bg-black/35 backdrop-blur-[2px]" @click="emit('close')" />
    </Transition>
    <Transition
      enter-active-class="transition duration-250 ease-out"
      enter-from-class="translate-x-6 opacity-0"
      enter-to-class="translate-x-0 opacity-100"
      leave-active-class="transition duration-150 ease-in"
      leave-from-class="translate-x-0 opacity-100"
      leave-to-class="translate-x-6 opacity-0"
    >
      <aside
        v-if="props.open"
        ref="panel"
        tabindex="-1"
        role="dialog"
        aria-modal="true"
        :aria-label="props.title"
        class="fixed inset-y-0 right-0 z-50 flex w-full flex-col border-l border-border bg-surface shadow-[var(--shadow-overlay)] outline-none"
        :class="[widths[props.width]]"
      >
        <header class="flex items-start justify-between gap-4 border-b border-border px-6 py-5">
          <div>
            <h2 class="text-lg font-semibold text-foreground">{{ props.title }}</h2>
            <p v-if="props.subtitle" class="mt-1 text-sm text-muted">{{ props.subtitle }}</p>
          </div>
          <button type="button" class="icon-button" :aria-label="$t('common.close')" @click="emit('close')">
            <Icon name="lucide:x" :size="18" />
          </button>
        </header>
        <div class="flex-1 overflow-y-auto px-6 py-5">
          <slot />
        </div>
        <footer v-if="$slots.footer" class="border-t border-border px-6 py-4">
          <slot name="footer" />
        </footer>
      </aside>
    </Transition>
  </Teleport>
</template>