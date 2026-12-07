<template>
  <div class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-[#263042] bg-[#10151d] p-4">
    <div class="min-w-0">
      <p class="text-xs">{{ t('manualPayment.remarkTitle') }}</p>
      <p class="mt-1.5 select-all break-all font-mono text-base text-slate-100">{{ orderNumber }}</p>
    </div>
    <button type="button" class="manual-copy rounded-xl px-4 py-2.5 text-sm font-medium"
      @click="copyToClipboard(orderNumber)">
      {{ copied ? t('common.copied') : t('manualPayment.copyOrderNumber') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useClipboard } from '@/composables/useClipboard'

defineProps<{ orderNumber: string }>()
const { t } = useI18n()
const { copied, copyToClipboard } = useClipboard()
</script>

<style scoped>
.manual-copy {
  background: var(--manual-accent);
  color: var(--manual-button-text);
}
.manual-copy:hover { background: color-mix(in srgb, var(--manual-accent) 90%, black); }
</style>
