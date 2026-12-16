<template>
  <div class="space-y-0.5 whitespace-normal text-sm [overflow-wrap:anywhere]">
    <p v-if="showLabel" class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.colUser') }}</p>
    <p>
      <span class="font-semibold text-gray-900 dark:text-white">{{ username || '#' + order.user_id }}</span>
      <span v-if="order.user_notes" class="ml-1 text-xs text-gray-500 dark:text-gray-400">({{ order.user_notes }})</span>
    </p>
    <p v-if="order.user_email && order.user_email !== username" class="text-xs text-gray-600 dark:text-gray-400">
      {{ order.user_email }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PaymentOrder } from '@/types/payment'

const props = defineProps<{ order: PaymentOrder; showLabel?: boolean }>()
const { t } = useI18n()
const username = computed(() => props.order.user_name?.trim())
</script>
