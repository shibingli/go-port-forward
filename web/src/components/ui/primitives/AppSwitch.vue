<script setup lang="ts">
const model = defineModel<boolean>({ default: false })

const props = withDefaults(
  defineProps<{
    id: string
    label: string
    hint?: string
    disabled?: boolean
  }>(),
  { hint: '', disabled: false },
)
</script>

<template>
  <div class="flex items-start gap-3">
    <button
      :id="props.id"
      type="button"
      role="switch"
      :aria-checked="model"
      :disabled="props.disabled"
      :class="[
        'relative mt-0.5 inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition',
        model ? 'border-primary bg-primary' : 'border-border-strong bg-surface-2',
        props.disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer',
      ]"
      @click="model = !model"
    >
      <span
        :class="[
          'inline-block h-3.5 w-3.5 rounded-full bg-white shadow transition',
          model ? 'translate-x-[18px]' : 'translate-x-[3px]',
        ]"
      />
    </button>
    <div>
      <label class="cursor-pointer text-sm font-medium text-foreground" :for="props.id">{{ props.label }}</label>
      <p v-if="props.hint" class="text-xs text-subtle">{{ props.hint }}</p>
    </div>
  </div>
</template>