<template>
  <div class="flex flex-col items-start gap-1" :title="hint">
    <button
      type="button"
      role="switch"
      :aria-checked="on"
      :aria-label="hint"
      :title="hint"
      :disabled="pending || (enabled && paused)"
      class="relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2 disabled:cursor-not-allowed dark:focus:ring-offset-dark-800"
      :class="on ? 'bg-primary-500 hover:bg-primary-600' : 'bg-gray-300 dark:bg-dark-500'"
      @click="$emit('toggle')"
    >
      <span
        class="pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out"
        :class="on ? 'translate-x-4' : 'translate-x-0'"
      />
    </button>
    <span v-if="caption" class="text-[11px]" :class="paused ? 'text-amber-600 dark:text-amber-400' : 'text-gray-500 dark:text-gray-400'">
      {{ caption }}
    </span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QualityLimit } from '@/api/quality'
import { qualityAccountPaused } from '@/composables/useQualityLimits'

const props = defineProps<{ enabled: boolean; pending: boolean; limits?: QualityLimit[] }>()
defineEmits<{ toggle: [] }>()
const { t } = useI18n()
const paused = computed(() => qualityAccountPaused(props.limits))
const on = computed(() => props.enabled && !paused.value)
const caption = computed(() => {
  if (!props.limits?.length) return ''
  if (!props.enabled) return t('admin.accounts.schedulableDisabled')
  if (paused.value) {
    return props.limits.some(l => l.Wide && l.Blocked && l.Kind === 'manual')
      ? t('admin.accounts.status.qualitySource.manual')
      : t('admin.accounts.qualityAutoPaused')
  }
  return props.limits.some(l => l.Blocked)
    ? t('admin.accounts.qualityPartial')
    : t('admin.accounts.status.qualityReduced')
})
const hint = computed(() => {
  if (!props.enabled) return t('admin.accounts.schedulableDisabled')
  if (paused.value) return t('admin.accounts.qualitySwitchHint')
  return caption.value || t('admin.accounts.schedulableEnabled')
})
</script>
