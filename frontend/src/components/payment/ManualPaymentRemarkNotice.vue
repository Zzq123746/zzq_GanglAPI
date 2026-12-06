<template>
  <aside class="manual-remark-notice" :aria-label="t('manualPayment.remarkTitle')">
    <Icon name="infoCircle" size="sm" aria-hidden="true" />
    <div>
      <h4>{{ t('manualPayment.remarkTitle') }}</h4>
      <p class="manual-remark-description">{{ t(checkout ? 'manualPayment.remarkBeforePay' : 'manualPayment.remarkAtPayment') }}</p>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
defineProps<{ checkout?: boolean }>()
const { t } = useI18n()
</script>

<style scoped>
.manual-remark-notice { display: flex; align-items: flex-start; gap: 9px; padding: 12px 13px; border: 1px solid #e3d5bb; border-radius: 8px; background: #fff9ed; text-align: left; font-family: var(--experience-caption-font, sans-serif); }
.manual-remark-notice > svg { flex-shrink: 0; margin-top: 3px; color: #97631c; }
.manual-remark-notice > div { min-width: 0; }
.manual-remark-notice h4 { margin: 0; color: #71491a; font-size: 13px; line-height: 1.6; font-weight: 650; }
.manual-remark-description { margin: 4px 0 0; color: #695337; font-size: 11px; line-height: 1.7; }
.dark .manual-remark-notice { border-color: #544a3b; background: #1c2637; }
.dark .manual-remark-notice > svg { color: #d5b78e; }
.dark .manual-remark-notice h4 { color: #f1d1a0; }
.dark .manual-remark-description { color: #b8c5d7; }
</style>
