<template>
  <div class="amount-picker">
    <!-- Quick Amount Buttons -->
    <div>
      <div class="amount-presets-heading">
        <p>{{ t('payment.rechargeDesign.selectCredit') }}</p>
        <span>{{ t('payment.rechargeBenefits.currencyHint', { currency: normalizePaymentCurrency(currency) }) }}</span>
      </div>
      <div class="amount-presets">
        <button
          v-for="{ amount: amt, quote } in presets"
          :key="amt"
          type="button"
          class="amount-option"
          :class="{ 'is-selected': modelValue === amt, 'has-bonus': quote.percent > 0 }"
          :aria-pressed="modelValue === amt"
          :data-testid="`quick-amount-${amt}`"
          @click="selectAmount(amt)"
        >
          <span class="amount-conversion">
            <span class="amount-payment">
              <span class="amount-label">{{ t('payment.amountLabel') }}</span>
              <span class="amount-value"><small>{{ currencySymbol(currency) }}</small>{{ amt }}</span>
            </span>
            <svg class="amount-arrow" viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 12h15m-5-5 5 5-5 5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
            <span class="amount-credit" data-testid="quick-amount-credited">
              <span class="amount-label">{{ t('payment.rechargeBenefits.totalCredit') }}</span>
              <strong>${{ quote.credited.toFixed(2) }}</strong>
            </span>
          </span>
          <span class="amount-option-footer">
            <span v-if="quote.percent > 0" class="amount-benefit" data-testid="quick-amount-benefit">
              <span class="amount-bonus-badge" data-testid="quick-amount-bonus-badge">
                {{ t(bonusMode === 'discount' ? 'payment.rechargeBenefits.discountBadge' : 'payment.rechargeBenefits.bonusBadge', { percent: formatRechargeBonusNumber(quote.percent) }) }}
              </span>
              <span>{{ t(bonusMode === 'discount' ? 'payment.rechargeBenefits.saved' : 'payment.rechargeBenefits.extraBonus') }} <strong>{{ bonusMode === 'discount' ? formatPaymentAmount(amt - quote.payBase, currency) : `+$${quote.bonus.toFixed(2)}` }}</strong></span>
            </span>
            <span v-else class="amount-no-bonus">{{ t('payment.rechargeBenefits.standard') }}</span>
            <span class="amount-check" :class="{ 'is-checked': modelValue === amt }" aria-hidden="true">
              <svg v-if="modelValue === amt" viewBox="0 0 16 16" fill="none"><path d="m4 8 2.5 2.5L12 5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg>
            </span>
          </span>
          <span v-if="bonusMode === 'discount'" class="amount-discount-pay">
            {{ t('payment.rechargeBonus.payShort', { amount: formatPaymentAmount(quote.payBase, currency) }) }}
          </span>
        </button>
        <div class="amount-custom-tile" :class="{ 'is-custom': modelValue && !presets.some(preset => preset.amount === modelValue) }">
          <label :for="inputId">{{ t('payment.customAmount') }}</label>
          <div class="amount-custom-control">
            <span class="amount-input-currency">{{ currencySymbol(currency) }}</span>
            <input
              :id="inputId"
              type="text"
              inputmode="decimal"
              :value="customText"
              :placeholder="placeholderText"
              class="amount-custom-input"
              @input="handleInput"
            />
            <span class="amount-input-code">{{ normalizePaymentCurrency(currency) }}</span>
          </div>
          <p>{{ t('payment.rechargeDesign.customHint') }}</p>
        </div>
      </div>
      <p class="amount-presets-note">{{ t('payment.rechargeBenefits.amountHint') }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RechargeBonusTier } from '@/types/payment'
import { formatRechargeBonusNumber, quoteRechargeBonus, type RechargeBonusMode } from '@/utils/rechargeBonus'
import { currencySymbol, formatPaymentAmount, normalizePaymentCurrency } from './currency'

const props = withDefaults(defineProps<{
  amounts?: number[]
  modelValue: number | null
  min?: number
  max?: number
  /** 充值优惠阶梯；仅命中有效优惠时显示优惠价签 */
  bonusTiers?: RechargeBonusTier[]
  /** 阶梯模式：bonus 赠金 / discount 折扣 */
  bonusMode?: RechargeBonusMode
  /** 充值倍率（1 支付币种 = multiplier USD），用于计算到账金额 */
  multiplier?: number
  /** 支付币种（折扣模式第二行实付金额的币种与精度） */
  currency?: string
}>(), {
  amounts: () => [50, 100, 200, 500],
  min: 0,
  max: 0,
  bonusTiers: () => [],
  bonusMode: 'bonus',
  multiplier: 1,
  currency: undefined,
})

const emit = defineEmits<{
  'update:modelValue': [value: number | null]
}>()

const { t } = useI18n()
const inputId = useId()

const customText = ref('')

// 0 = no limit
const presets = computed(() =>
  props.amounts
    .filter((a) => (props.min <= 0 || a >= props.min) && (props.max <= 0 || a <= props.max))
    .map(amount => ({ amount, quote: quoteFor(amount) }))
)

function currencyDigits(): number {
  if (!props.currency) return 2
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: props.currency }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function quoteFor(amt: number) {
  return quoteRechargeBonus(props.bonusTiers, amt, {
    multiplier: props.multiplier,
    mode: props.bonusMode,
    currencyDigits: currencyDigits(),
  })
}

const placeholderText = computed(() => {
  if (props.min > 0 && props.max > 0) return `${props.min} - ${props.max}`
  if (props.min > 0) return `≥ ${props.min}`
  if (props.max > 0) return `≤ ${props.max}`
  return t('payment.enterAmount')
})

const AMOUNT_PATTERN = /^\d*(\.\d{0,2})?$/

function selectAmount(amt: number) {
  customText.value = String(amt)
  emit('update:modelValue', amt)
}

function handleInput(e: Event) {
  const input = e.target as HTMLInputElement
  const val = input.value
  if (!AMOUNT_PATTERN.test(val)) {
    input.value = customText.value
    return
  }
  customText.value = val
  if (val === '') {
    emit('update:modelValue', null)
    return
  }
  const num = parseFloat(val)
  if (!isNaN(num) && num > 0) {
    emit('update:modelValue', num)
  } else {
    emit('update:modelValue', null)
  }
}

watch(() => props.modelValue, (v) => {
  if (v !== null && String(v) !== customText.value) {
    customText.value = String(v)
  }
}, { immediate: true })
</script>

<style scoped src="./checkoutOptions.css"></style>

<style scoped>
.amount-picker { container-type: inline-size; }
.amount-presets-heading { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: baseline; gap: 8px 16px; margin-bottom: 22px; }
.amount-presets-heading p { color: var(--billing-ink, var(--experience-ink)); font-size: 19px; font-weight: 600; letter-spacing: -.02em; }
.amount-presets-heading > span { color: var(--billing-muted, var(--experience-muted)); font-size: 12px; }
.amount-presets { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.amount-custom-tile { display: flex; flex-direction: column; justify-content: center; gap: 9px; min-width: 0; padding: 16px 20px; border: 1px dashed var(--billing-border, #cad5e3); border-radius: 14px; background: var(--billing-custom, #f3f6fb); }
.amount-custom-tile:focus-within, .amount-custom-tile.is-custom { border-style: solid; border-color: var(--billing-accent, #376cbd); }
.amount-custom-tile label { color: var(--billing-ink, var(--experience-ink)); font-size: 13px; font-weight: 500; }
.amount-custom-control { display: flex; align-items: baseline; gap: 6px; padding-bottom: 7px; border-bottom: 1px solid var(--billing-border, #cad5e3); }
.amount-custom-input { min-width: 0; width: 100%; padding: 0; border: 0; outline: none; box-shadow: none; background: transparent; color: var(--billing-ink, var(--experience-ink)); font-size: 22px; line-height: 1.4; font-variant-numeric: tabular-nums; }
.amount-custom-input::placeholder { color: var(--billing-muted, var(--experience-muted)); font-size: 14px; }
.amount-input-currency { color: var(--billing-ink, var(--experience-ink)); font-size: 16px; }
.amount-input-code { flex-shrink: 0; color: var(--billing-muted, var(--experience-muted)); font-size: 11px; }
.amount-custom-tile p, .amount-presets-note { color: var(--billing-muted, var(--experience-muted)); font-size: 11px; line-height: 1.7; }
.amount-presets-note { margin-top: 18px; max-width: 68ch; }
@container (max-width: 580px) {
  .amount-presets { grid-template-columns: minmax(0, 1fr); }
  .amount-custom-tile { padding: 18px 20px; }
}
</style>
