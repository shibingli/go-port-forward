<script setup lang="ts">
const model = defineModel<string>({ default: '' })

const props = withDefaults(
  defineProps<{
    id: string
    label?: string
    hint?: string
    placeholder?: string
    rows?: number
    mono?: boolean
  }>(),
  { label: '', hint: '', placeholder: '', rows: 4, mono: true },
)
</script>

<template>
  <div>
    <label v-if="props.label" class="field-label" :for="props.id">{{ props.label }}</label>
    <textarea
      :id="props.id"
      v-model="model"
      :name="props.id"
      :rows="props.rows"
      :placeholder="props.placeholder"
      :class="['field-control resize-y', props.mono ? 'mono text-xs' : '']"
    />
    <p v-if="props.hint" class="mt-1 text-xs text-subtle">{{ props.hint }}</p>
  </div>
</template>