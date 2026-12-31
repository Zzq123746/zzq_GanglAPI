<template>
  <span v-if="offer || facts.length || scopes.length || features.length" class="plan-entitlements" :class="{ 'plan-entitlements-compact': compact }">
    <span v-if="offer" class="flex flex-col gap-1 text-xs leading-5 text-emerald-700 dark:text-emerald-300">
      <strong>{{ t('payment.offer.discount') }} · <s class="font-normal opacity-70">×{{ plan.rate_multiplier }}</s> ×{{ offer.rate }}</strong>
      <span v-if="!compact">{{ t('payment.offer.until', { end: beijingMinute(offer.ends_at, true).replace('T', ' ') }) }}</span>
    </span>
    <span v-if="facts.length" class="plan-facts">
      <span v-for="fact in facts" :key="fact.label" class="plan-fact">
        <span>{{ t(fact.label) }}</span><strong>{{ fact.value }}</strong>
      </span>
    </span>
    <span v-if="scopes.length" class="plan-scope"><span>{{ t('payment.planCard.models') }}</span><strong>{{ scopes.join(' / ') }}</strong></span>
    <span v-if="features.length" class="plan-feature-list" role="list">
      <span v-for="feature in features" :key="feature" role="listitem"><Icon name="check" size="xs" aria-hidden="true" /><span>{{ feature }}</span></span>
    </span>
  </span>
</template>

<script setup lang="ts">
import { useTimestamp } from '@vueuse/core'
import { isOfferActive, beijingMinute } from '@/utils/purchaseOffer'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SubscriptionPlan } from '@/types/payment'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { formatPeakRateWindow, hasPeakRate, serverTimezoneLabel } from '@/utils/peak-rate'
import { platformLabel } from '@/utils/platformColors'
import { formatPaymentAmount } from './currency'
import { planValiditySuffix } from './validity'
import { subscriptionFeatures } from './subscriptionCredit'

const props = defineProps<{ plan: SubscriptionPlan; compact?: boolean }>()
const { t } = useI18n()
const appStore = useAppStore()
const now = useTimestamp({ interval: 1000 })
const offer = computed(() => isOfferActive(props.plan.purchase_offer, now.value) ? props.plan.purchase_offer : undefined)
const features = computed(() => subscriptionFeatures(props.plan))
const scopeLabels: Record<string, string> = { claude: 'Claude', gemini_text: 'Gemini', gemini_image: 'Imagen' }
const scopes = computed(() => props.plan.group_platform === 'antigravity'
  ? (props.plan.supported_model_scopes || []).map(scope => scopeLabels[scope] || scope)
  : [])
const facts = computed(() => {
  const plan = props.plan
  const rows: Array<{ label: string; value: string }> = []
  if (!props.compact) {
    rows.push({ label: 'payment.subscriptionDesign.validity', value: planValiditySuffix(plan, t) })
    if (plan.group_platform) rows.push({ label: 'payment.subscriptionDesign.platform', value: platformLabel(plan.group_platform) })
  }
  for (const [key, label] of [
    ['daily_limit_usd', 'payment.planCard.dailyLimit'],
    ['weekly_limit_usd', 'payment.planCard.weeklyLimit'],
  ] as const) {
    const value = plan[key]
    if (typeof value === 'number' && Number.isFinite(value) && value >= 0) rows.push({ label, value: formatPaymentAmount(value, 'USD') })
  }
  if (!offer.value && typeof plan.rate_multiplier === 'number' && Number.isFinite(plan.rate_multiplier) && plan.rate_multiplier >= 0 && plan.rate_multiplier !== 1) {
    rows.push({ label: 'payment.planCard.rate', value: `×${plan.rate_multiplier}` })
  }
  if (!offer.value && hasPeakRate(plan)) rows.push({ label: 'payment.planCard.peakRate', value: formatPeakRateWindow(plan, serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset)) })
  return rows
})
</script>

<style scoped>
.plan-entitlements { display: flex; flex-direction: column; gap: 14px; min-width: 0; font-family: var(--experience-caption-font); text-align: left; }
.plan-facts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 18px; }
.plan-fact { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.plan-fact > span, .plan-scope > span { color: var(--billing-muted, var(--experience-muted)); font-size: 11px; }
.plan-fact strong, .plan-scope strong { color: var(--billing-ink, var(--experience-ink)); font-size: 13px; font-weight: 500; line-height: 1.6; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.plan-scope { display: flex; flex-wrap: wrap; gap: 5px 10px; align-items: baseline; }
.plan-feature-list { display: grid; gap: 7px; }
.plan-feature-list > span { display: flex; align-items: flex-start; gap: 8px; color: var(--billing-ink, var(--experience-ink)); font-size: 12px; line-height: 1.7; }
.plan-feature-list svg { color: var(--billing-accent, var(--experience-accent)); flex-shrink: 0; margin-top: 3px; }
.plan-feature-list > span > span { min-width: 0; overflow-wrap: anywhere; }
.plan-entitlements-compact { gap: 12px; }
</style>
