<script setup lang="ts">
const model = defineModel<string>({ default: '' })

const props = withDefaults(
  defineProps<{
    id: string
    label?: string
    hint?: string
    error?: string
    placeholder?: string
    type?: string
    min?: number
    max?: number
    step?: number
    required?: boolean
    disabled?: boolean
    autocomplete?: string
    inputmode?: 'text' | 'numeric' | 'decimal' | 'url'
    mono?: boolean
  }>(),
  {
    label: '',
    hint: '',
    error: '',
    placeholder: '',
    type: 'text',
    step: 1,
    required: false,
    disabled: false,
    autocomplete: 'off',
    inputmode: 'text',
    mono: false,
  },
)
</script>

<template>
  <div>
    <label v-if="props.label" class="field-label" :for="props.id">
      {{ props.label }}
      <span v-if="props.required" class="text-danger" aria-hidden="true">*</span>
    </label>
    <input
      :id="props.id"
      v-model="model"
      :type="props.type"
      :name="props.id"
      :placeholder="props.placeholder"
      :min="props.min"
      :max="props.max"
      :step="props.step"
      :required="props.required"
      :disabled="props.disabled"
      :autocomplete="props.autocomplete"
      :inputmode="props.inputmode"
      :aria-invalid="props.error ? 'true' : undefined"
      :aria-describedby="props.error ? `${props.id}-error` : props.hint ? `${props.id}-hint` : undefined"
      :class="[
        'field-control',
        props.mono ? 'mono' : '',
        props.error ? 'border-danger focus:border-danger' : '',
      ]"
    />
    <p v-if="props.hint && !props.error" :id="`${props.id}-hint`" class="mt-1 text-xs text-subtle">
      {{ props.hint }}
    </p>
    <p v-if="props.error" :id="`${props.id}-error`" class="mt-1 text-xs text-danger" role="alert">
      {{ props.error }}
    </p>
  </div>
</template>