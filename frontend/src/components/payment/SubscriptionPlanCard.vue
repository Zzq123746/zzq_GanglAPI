<template>
  <button
    type="button"
    class="subscription-plan amount-option"
    :class="{ 'is-selected': selected }"
    :aria-pressed="selectionMode ? selected : undefined"
    :aria-label="`${plan.name} — ${actionLabel}`"
    :aria-describedby="detailsId"
    :title="featureSummary || plan.name"
    @click="emit('select', plan)"
  >
    <span class="plan-card-heading">
      <span class="plan-title" :title="plan.name">{{ plan.name }}</span>
      <span v-if="isRenewal" class="plan-renewal">{{ t('payment.renewNow') }}</span>
    </span>
    <span class="amount-conversion">
      <span class="amount-payment">
        <span class="amount-label">{{ t('payment.subscriptionDesign.planPrice') }}</span>
        <span class="amount-value"><small>{{ planCurrencySymbol }}</small>{{ plan.price }}</span>
      </span>
      <svg class="amount-arrow" viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 12h15m-5-5 5 5-5 5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
      <span class="amount-credit">
        <span class="amount-label">{{ t(credit ? 'payment.rechargeBenefits.totalCredit' : 'payment.subscriptionDesign.validity') }}</span>
        <strong v-if="credit" data-testid="plan-total-credit">{{ formatPaymentAmount(credit.total, 'USD') }}</strong>
        <strong v-else class="standard-offer">{{ validitySuffix }}</strong>
      </span>
    </span>

    <SubscriptionPlanDetails :id="detailsId" class="plan-card-details" :plan="plan" compact />
    <span class="amount-option-footer">
      <span v-if="credit && credit.bonus != null && credit.bonus > 0" class="amount-benefit" data-testid="plan-bonus">
        <span v-if="credit.bonusPercent != null" class="amount-bonus-badge">{{ t('payment.rechargeBenefits.bonusBadge', { percent: formatRechargeBonusNumber(credit.bonusPercent) }) }}</span>
        <span>{{ t('payment.rechargeBenefits.extraBonus') }} <strong>+{{ formatPaymentAmount(credit.bonus, 'USD') }}</strong></span>
      </span>
      <span v-else class="amount-no-bonus">{{ t(packQuota(plan) ? 'payment.packs.validity' : 'payment.subscriptionDesign.standard') }}</span>
      <span class="amount-check" :class="{ 'is-checked': selected }" aria-hidden="true">
        <svg v-if="selected" viewBox="0 0 16 16" fill="none"><path d="m4 8 2.5 2.5L12 5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg>
      </span>
    </span>
  </button>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'
import { planValiditySuffix } from './validity'
import { currencySymbol, formatPaymentAmount } from '@/components/payment/currency'
import { formatRechargeBonusNumber } from '@/utils/rechargeBonus'
import { packQuota, planCredit, subscriptionFeatures } from './subscriptionCredit'
import SubscriptionPlanDetails from './SubscriptionPlanDetails.vue'

const props = defineProps<{
  plan: SubscriptionPlan
  activeSubscriptions?: UserSubscription[]
  selectionMode?: boolean
  selected?: boolean
}>()
const emit = defineEmits<{ select: [plan: SubscriptionPlan] }>()
const { t } = useI18n()
const detailsId = useId()

const platform = computed(() => props.plan.group_platform || '')
const isRenewal = computed(() =>
  props.activeSubscriptions?.some(s => s.group_id === props.plan.group_id && s.status === 'active') ?? false,
)
const actionLabel = computed(() => {
  if (props.selectionMode) return t(props.selected ? 'payment.subscriptionDesign.selected' : 'payment.selectPlan')
  return t(isRenewal.value ? 'payment.renewNow' : 'payment.subscribeNow')
})
const credit = computed(() => planCredit(props.plan))
const planCurrencySymbol = computed(() => currencySymbol(props.plan.currency || 'USD'))
const validitySuffix = computed(() => planValiditySuffix(props.plan, t))
const MODEL_SCOPE_LABELS: Record<string, string> = {
  claude: 'Claude',
  gemini_text: 'Gemini',
  gemini_image: 'Imagen',
}
const modelScopeLabels = computed(() => {
  if (platform.value !== 'antigravity') return []
  return (props.plan.supported_model_scopes || []).map(scope => MODEL_SCOPE_LABELS[scope] || scope)
})
const featureSummary = computed(() => [...subscriptionFeatures(props.plan), ...modelScopeLabels.value].filter(Boolean).join(' · '))
</script>

<style scoped src="./checkoutOptions.css"></style>

<style scoped>
.plan-card-heading { display: flex; align-items: flex-start; gap: 10px; padding: 18px 20px 0; }
.plan-title { display: block; flex: 1; min-width: 0; color: var(--billing-ink, var(--experience-ink)); font-size: 16px; font-weight: 600; line-height: 1.5; overflow-wrap: anywhere; }
.plan-renewal { padding: 3px 7px; border-radius: 5px; background: var(--billing-tint); color: var(--billing-accent); font-size: 11px; flex-shrink: 0; }
.subscription-plan .amount-conversion { padding-top: 20px; padding-bottom: 18px; }
.subscription-plan .amount-option-footer { margin-top: auto; }
.plan-card-details { flex: 1; padding: 16px 20px 20px; border-top: 1px solid var(--billing-border, #cad5e3); }
.amount-credit .standard-offer { color: var(--billing-ink, var(--experience-ink)); }
@container (max-width: 350px) { .plan-card-heading, .plan-card-details { padding-inline: 14px; } }
</style>
