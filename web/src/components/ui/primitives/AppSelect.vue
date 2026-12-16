<script setup lang="ts">
const model = defineModel<string>({ default: '' })

interface Option {
  value: string
  label: string
  disabled?: boolean
}

const props = withDefaults(
  defineProps<{
    id: string
    label?: string
    hint?: string
    error?: string
    options: Option[]
    required?: boolean
    disabled?: boolean
  }>(),
  {
    label: '',
    hint: '',
    error: '',
    required: false,
    disabled: false,
  },
)
</script>

<template>
  <div>
    <label v-if="props.label" class="field-label" :for="props.id">{{ props.label }}</label>
    <select
      :id="props.id"
      v-model="model"
      :name="props.id"
      :required="props.required"
      :disabled="props.disabled"
      :aria-invalid="props.error ? 'true' : undefined"
      :aria-describedby="props.error ? `${props.id}-error` : props.hint ? `${props.id}-hint` : undefined"
      :class="['field-control', props.error ? 'border-danger' : '']"
    >
      <option v-for="option in props.options" :key="option.value" :value="option.value" :disabled="option.disabled">
        {{ option.label }}
      </option>
    </select>
    <p v-if="props.hint && !props.error" :id="`${props.id}-hint`" class="mt-1 text-xs text-subtle">
      {{ props.hint }}
    </p>
    <p v-if="props.error" :id="`${props.id}-error`" class="mt-1 text-xs text-danger" role="alert">
      {{ props.error }}
    </p>
  </div>
</template>