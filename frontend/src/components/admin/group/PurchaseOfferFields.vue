<template>
  <section class="space-y-3" aria-labelledby="purchase-offer-heading">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <label class="flex cursor-pointer items-center gap-2 text-sm font-medium text-gray-700 dark:text-gray-200">
        <input type="checkbox" role="switch" class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
          :checked="offer?.enabled" @change="toggle" />
        <span id="purchase-offer-heading">{{ t('payment.offer.title') }}</span>
        <span v-if="valid && isOfferActive(offer, now)" class="rounded-md bg-emerald-500/10 px-2 py-0.5 text-xs text-emerald-700 dark:text-emerald-300">{{ t('payment.offer.active') }}</span>
      </label>
      <span v-if="offer?.enabled" class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.offer.zone') }}</span>
    </div>
    <template v-if="offer?.enabled">
      <div class="grid min-w-0 gap-3 md:grid-cols-[1fr_1fr_0.6fr]">
        <label class="min-w-0">
          <span class="input-label">{{ t('payment.offer.start') }}</span>
          <input v-model="start" class="input min-w-0" type="datetime-local" required />
        </label>
        <label class="min-w-0">
          <span class="input-label">{{ t('payment.offer.end') }}</span>
          <input v-model="end" class="input min-w-0" type="datetime-local" :min="start" required />
        </label>
        <label class="min-w-0">
          <span class="input-label">{{ t('payment.offer.rate') }}</span>
          <input v-model.number="rate" class="input" type="number" min="0.001" step="0.001" :max="Number((normalRate - 0.001).toFixed(3))" required />
        </label>
      </div>
      <p :class="valid ? 'input-hint' : 'text-xs text-amber-700 dark:text-amber-300'">{{ t(valid ? 'payment.offer.hint' : 'payment.offer.invalid') }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useTimestamp } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import type { PurchaseOffer } from '@/types'
import { beijingMinute, isOfferActive, offerInstant } from '@/utils/purchaseOffer'

const props = defineProps<{ normalRate: number }>()
const offer = defineModel<PurchaseOffer>()
const { t } = useI18n()
const now = useTimestamp({ interval: 1000 })
const start = computed({
  get: () => beijingMinute(offer.value?.starts_at),
  set: (v: string) => { offer.value = { ...offer.value, enabled: true, starts_at: offerInstant(v) } }
})
const end = computed({
  get: () => beijingMinute(offer.value?.ends_at, true),
  set: (v: string) => { offer.value = { ...offer.value, enabled: true, ends_at: offerInstant(v, true) } }
})
const rate = computed({
  get: () => offer.value?.rate,
  set: (v: number | undefined) => { offer.value = { ...offer.value, enabled: true, rate: v || undefined } }
})
const valid = computed(() => !!start.value && end.value >= start.value && !!rate.value && rate.value > 0 && rate.value < props.normalRate)
function toggle() {
  offer.value = offer.value?.enabled ? { enabled: false } : { enabled: true }
}
</script>
