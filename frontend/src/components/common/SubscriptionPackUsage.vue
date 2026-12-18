<template>
  <div v-if="summary" class="pack-usage" :class="{ compact }" data-testid="pack-usage">
    <div v-if="!compact || pack" class="pack-line flex-wrap">
      <div v-if="!compact" class="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span class="text-gray-500 dark:text-gray-400">{{ t('payment.packs.available') }}</span>
        <strong class="text-gray-900 dark:text-white">{{ money(summary.remaining_usd) }}</strong>
      </div>
      <span v-else class="text-blue-600 dark:text-blue-400">{{ timing }}</span>
      <div v-if="summary.packs.length > 1" class="pack-pager">
        <button type="button" :aria-label="t('payment.packs.previous')" :disabled="page === 0" @click.stop="emit('select', page - 1)">
          <Icon name="chevronLeft" size="sm" />
        </button>
        <span aria-live="polite" aria-atomic="true">{{ t('payment.packs.page', { page: page + 1, count: summary.packs.length }) }}</span>
        <button type="button" :aria-label="t('payment.packs.next')" :disabled="page >= summary.packs.length - 1" @click.stop="emit('select', page + 1)">
          <Icon name="chevronRight" size="sm" />
        </button>
      </div>
    </div>
    <template v-if="pack">
      <div class="pack-line" :class="{ 'order-first': compact }">
        <span :class="stateColor">{{ t('payment.packs.' + state) }}</span>
        <div class="pack-track" role="progressbar" :aria-label="t('payment.packs.used')" :aria-valuenow="Math.round(percent)" aria-valuemin="0" aria-valuemax="100">
          <div class="h-full rounded-full" :class="barColor" :style="{ width: percent + '%' }" />
        </div>
        <span class="whitespace-nowrap">{{ t('payment.packs.used') }} {{ money(pack.used_usd) }} / {{ money(pack.amount_usd) }}</span>
      </div>
      <div v-if="!compact" class="pack-line flex-wrap text-xs text-gray-500 dark:text-gray-400">
        <span>{{ t('payment.packs.remaining', { amount: money(Math.max(0, pack.amount_usd - pack.used_usd)) }) }}</span>
        <span>{{ timing }}</span>
      </div>
      <p v-if="switchMessage" role="status" class="flex items-center gap-1.5 text-xs font-medium text-emerald-700 dark:text-emerald-400">
        <Icon name="checkCircle" size="sm" aria-hidden="true" />
        {{ switchMessage }}
      </p>
      <p v-if="!compact && !switchMessage && summary.packs.length > 1 && summary.remaining_usd > 0" class="text-xs leading-5 text-gray-500 dark:text-gray-400">
        {{ t('payment.packs.priority') }}
      </p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { UserSubscription } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTimeToMinute } from '@/utils/format'
import { firstUsablePack } from '@/composables/useSubscriptionPacks'

const props = defineProps<{ subscription: UserSubscription; page: number; compact?: boolean }>()
const emit = defineEmits<{ select: [page: number] }>()
const { t } = useI18n()
const summary = computed(() => props.subscription.pack_summary)
const pack = computed(() => summary.value?.packs[props.page])
const timing = computed(() => {
  const current = pack.value
  if (!current) return ''
  return current.resets_at
    ? t('payment.packs.resets', { date: formatDateTimeToMinute(current.resets_at) })
    : t('payment.packs.starts', { date: formatDateTimeToMinute(current.starts_at) })
})
const percent = computed(() => pack.value?.amount_usd
  ? Math.min(100, pack.value.used_usd / pack.value.amount_usd * 100) : 0)
const currentPage = computed(() => firstUsablePack(props.subscription))
const state = computed(() => {
  if (percent.value >= 100) return 'packSpent'
  if (pack.value && Date.parse(pack.value.starts_at) > Date.now()) return 'scheduled'
  if (props.subscription.status !== 'active') return 'inactive'
  return currentPage.value === props.page ? 'current' : 'waiting'
})
const switchMessage = computed(() => {
  const active = currentPage.value
  if (active < 0 || props.subscription.status !== 'active') return ''
  if (state.value === 'packSpent' && props.page !== active) {
    return t('payment.packs.switched', { page: active + 1 })
  }
  const previous = summary.value?.packs[active - 1]
  return state.value === 'current' && previous && previous.used_usd >= previous.amount_usd
    ? t('payment.packs.previousSpent', { previous: active, page: active + 1 })
    : ''
})
const stateColor = computed(() => {
  if (state.value === 'packSpent') return 'font-semibold text-amber-700 dark:text-amber-400'
  return state.value === 'current' ? 'text-emerald-700 dark:text-emerald-400' : 'text-gray-500 dark:text-gray-400'
})
const barColor = computed(() => percent.value >= 100 ? 'bg-gray-400' : percent.value >= 90 ? 'bg-red-500' : percent.value >= 70 ? 'bg-amber-500' : 'bg-green-500')
function money(amount: number) {
  return amount > 0 && amount < 0.01 ? '< $0.01' : '$' + amount.toFixed(2)
}
</script>

<style scoped>
.pack-usage { @apply grid min-w-0 gap-2 text-sm tabular-nums text-gray-700 dark:text-gray-300; }
.pack-line { @apply flex items-center justify-between gap-x-3 gap-y-1; }
.pack-pager { @apply inline-flex shrink-0 items-center gap-1 text-xs font-medium; }
.pack-pager button { @apply inline-flex h-8 w-8 items-center justify-center rounded-md text-primary-700 hover:bg-primary-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary-500 disabled:cursor-default disabled:opacity-40 dark:text-primary-300 dark:hover:bg-dark-700; }
.pack-track { @apply h-2 min-w-[1.5rem] flex-1 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600; }
.compact { @apply min-w-[18rem] gap-1 text-xs; }
.compact .pack-pager button { @apply h-6 w-6; }
.compact .pack-track { @apply h-1.5; }
@media (max-width: 480px) {
  .pack-usage:not(.compact) .pack-line { flex-wrap: wrap; gap: 4px 8px; }
  .pack-usage:not(.compact) .pack-track { order: 1; flex-basis: 100%; }
}
</style>
