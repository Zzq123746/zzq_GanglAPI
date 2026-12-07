<template>
  <aside class="manual-remark-notice" :aria-label="t('manualPayment.remarkTitle')">
    <Icon name="infoCircle" size="sm" aria-hidden="true" />
    <div>
      <h4>{{ t('manualPayment.remarkTitle') }}</h4>
      <p class="my-1 select-all break-all font-mono text-sm">{{ orderNumber }}</p>
      <p class="manual-remark-description">{{ t('manualPayment.instructions') }}</p>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
defineProps<{ orderNumber: string }>()
const { t } = useI18n()
</script>

<style scoped>
.manual-remark-notice {
  display: grid;
  grid-template-columns: 16px minmax(0, 1fr);
  align-items: start;
  gap: 8px;
  padding: 9px 11px;
  border-inline-start: 2px solid #c38c42;
  border-radius: 6px;
  background: #fff8eb;
  text-align: start;
  font-family: var(--experience-caption-font, sans-serif);
}

.manual-remark-notice > svg {
  width: 16px;
  height: 16px;
  margin-top: 2px;
  color: #97631c;
}

.manual-remark-notice h4 {
  margin: 0;
  color: #71491a;
  font-size: 13px;
  line-height: 20px;
  font-weight: 600;
}

.manual-remark-description {
  margin: 2px 0 0;
  color: #695337;
  font-size: 12px;
  line-height: 1.5;
}

.dark .manual-remark-notice {
  border-color: #94734d;
  background: #1c2637;
}

.dark .manual-remark-notice > svg { color: #d5b78e; }
.dark .manual-remark-notice h4 { color: #f1d1a0; }
.dark .manual-remark-description { color: #b8c5d7; }
</style>
