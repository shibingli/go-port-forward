<script setup lang="ts">
import Icon from '@/icons/Icon.vue'
import { useToasts } from '@/composables/useToast'

const { toasts, dismissToast } = useToasts()

const styles: Record<string, string> = {
  success: 'border-success/30 bg-success-soft text-success',
  danger: 'border-danger/30 bg-danger-soft text-danger',
  warning: 'border-warning/30 bg-warning-soft text-warning',
  info: 'border-info/30 bg-info-soft text-info',
}

const icons: Record<string, string> = {
  success: 'lucide:circle-check',
  danger: 'lucide:circle-x',
  warning: 'lucide:triangle-exclamation-point',
  info: 'lucide:info',
}
</script>

<template>
  <Teleport to="body">
    <div class="pointer-events-none fixed inset-x-0 bottom-4 z-[60] flex flex-col items-center gap-2 px-4 sm:items-end sm:px-6" aria-live="polite" aria-atomic="false">
      <TransitionGroup
        enter-active-class="transition duration-200 ease-out"
        enter-from-class="translate-y-2 opacity-0"
        enter-to-class="translate-y-0 opacity-100"
        leave-active-class="transition duration-150 ease-in"
        leave-from-class="opacity-100"
        leave-to-class="opacity-0"
      >
        <div
          v-for="toast in toasts"
          :key="toast.id"
          :class="['pointer-events-auto flex w-full max-w-sm items-start gap-2.5 rounded-[var(--radius-control)] border px-3.5 py-2.5 text-sm shadow-lg', styles[toast.level] ?? styles.info]"
          role="status"
        >
          <Icon :name="icons[toast.level] ?? 'lucide:info'" :size="17" class="mt-0.5 shrink-0" />
          <span class="flex-1 text-foreground">{{ toast.message }}</span>
          <button type="button" class="icon-button h-6 w-6" :aria-label="$t('common.close')" @click="dismissToast(toast.id)">
            <Icon name="lucide:x" :size="14" />
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>