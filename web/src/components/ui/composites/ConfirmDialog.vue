<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppModal from './AppModal.vue'
import AppButton from '../primitives/AppButton.vue'
import { useConfirm } from '@/composables/useConfirm'

const { t } = useI18n()
const { state, answerConfirm } = useConfirm()
</script>

<template>
  <AppModal :open="state.open" :title="state.title" width="md" @close="answerConfirm(false)">
    <p class="text-sm leading-6 text-muted">{{ state.message }}</p>
    <template #footer>
      <div class="flex justify-end gap-2">
        <AppButton variant="secondary" @click="answerConfirm(false)">{{ t('common.cancel') }}</AppButton>
        <AppButton :variant="state.danger ? 'danger' : 'primary'" @click="answerConfirm(true)">
          {{ state.confirmLabel || t('common.confirm') }}
        </AppButton>
      </div>
    </template>
  </AppModal>
</template>