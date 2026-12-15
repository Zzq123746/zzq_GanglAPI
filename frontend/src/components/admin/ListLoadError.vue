<template>
  <div role="alert" class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900 dark:border-amber-700/40 dark:bg-amber-900/20 dark:text-amber-200">
    <div class="min-w-0">
      <span class="font-medium">{{ t('common.listLoad.' + list) }}</span>
      {{ t('common.listLoad.' + failure.reason) }}
      <span v-if="failure.status" class="tabular-nums"> (HTTP {{ failure.status }})</span>
      <div v-if="failure.requestId" class="mt-0.5 break-all text-xs">
        {{ t('common.listLoad.requestId') }} {{ failure.requestId }}
      </div>
    </div>
    <button type="button" class="btn btn-secondary shrink-0 px-3 py-1.5 text-xs" @click="$emit('retry')">
      {{ t('common.listLoad.retry') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { listFailure } from '@/api/admin/listRead'

defineProps<{ list: 'accounts' | 'orders'; failure: ReturnType<typeof listFailure> }>()
defineEmits<{ retry: [] }>()
const { t } = useI18n()
</script>
