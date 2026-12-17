<template>
  <AppLayout class="billing-workspace" :class="{ 'manual-payment-workspace': isManualCheckout }">
    <div class="billing-page mx-auto" :class="{ 'billing-page-compact': paymentPhase === 'paying', 'billing-page-manual': isManualCheckout }">
      <div v-if="loading" class="flex items-center justify-center py-20">
        <div class="h-8 w-8 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
      </div>
      <template v-else>
        <header v-if="paymentPhase === 'select'" class="billing-heading">
          <div>
            <h2>{{ tabs.length === 1 ? tabs[0].label : t('payment.title') }}</h2>
            <p>{{ t(activeTab === 'subscription' ? 'payment.choosePlanHint' : 'payment.rechargeDesign.pageHint') }}</p>
          </div>
          <div class="billing-heading-actions">
            <div v-if="activeTab === 'recharge' && !checkout.balance_disabled" class="billing-balance">
              <p class="billing-caption">{{ t('payment.currentBalance') }}</p>
              <p><span>$</span>{{ user?.balance?.toFixed(2) || '0.00' }}<small>USD</small></p>
            </div>
            <RouterLink to="/orders" class="billing-orders-link">
              <Icon name="clock" size="sm" />
              {{ t('payment.viewOrders') }}
            </RouterLink>
          </div>
        </header>
        <div v-if="tabs.length > 0 && paymentPhase === 'select'" class="billing-toolbar">
          <div v-if="tabs.length > 1" class="billing-tabs" :aria-label="t('payment.title')">
            <button v-for="tab in tabs" :key="tab.key" type="button"
              :aria-pressed="activeTab === tab.key" :class="{ 'is-active': activeTab === tab.key }"
              @click="activeTab = tab.key">
              <Icon :name="tab.key === 'recharge' ? 'creditCard' : 'gift'" size="sm" />
              {{ tab.label }}
            </button>
          </div>
          <div class="billing-account">
            <Icon name="user" size="sm" aria-hidden="true" />
            <span>{{ t('payment.rechargeAccount') }}</span>
            <strong>{{ user?.email || user?.username || t('payment.tabTopUp') }}</strong>
          </div>
        </div>
        <!-- Payment in progress (shared by recharge and subscription) -->
        <template v-if="paymentPhase === 'paying'">
          <PaymentStatusPanel
            :order-id="paymentState.orderId"
            :amount="paymentState.amount"
            :pay-amount="paymentState.payAmount"
            :qr-code="paymentState.qrCode"
            :payment-mode="paymentState.paymentMode"
            :created-at="paymentState.createdAt"
            :expires-at="paymentState.expiresAt"
            :payment-type="paymentState.paymentType"
            :pay-url="paymentState.payUrl"
            :order-type="paymentState.orderType"
            :currency="paymentState.currency || selectedCurrency"
            :out-trade-no="paymentState.outTradeNo"
            :mobile-alipay-deep-link="paymentState.alipayMobilePrecreateDeepLink"
            @done="onPaymentDone"
            @success="onPaymentSuccess"
            @settled="onPaymentSettled"
          />
        </template>
        <!-- Tab content (select phase) -->
        <template v-else>
          <!-- Neither top-up nor subscriptions available (balance recharge disabled via API while subscriptions are off) -->
          <div v-if="tabs.length === 0" class="card py-16 text-center">
            <p class="text-gray-500 dark:text-gray-400">{{ t('payment.billingUnavailable') }}</p>
          </div>
          <!-- Top-up Tab -->
          <template v-else-if="activeTab === 'recharge'">
            <div v-if="enabledMethods.length === 0" class="card py-16 text-center">
              <p class="text-gray-500 dark:text-gray-400">{{ t('payment.notAvailable') }}</p>
            </div>
            <div v-else class="billing-recharge-grid">
              <section class="billing-amount-panel">
                <!-- 充值赠送活动文案（后台 Markdown 配置，空则不渲染） -->
                <div
                  v-if="renderedBonusNotice"
                  class="mb-5 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm leading-relaxed text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-100 [&_a]:font-medium [&_a]:underline [&_h1]:text-base [&_h1]:font-semibold [&_h2]:text-base [&_h2]:font-semibold [&_h3]:text-sm [&_h3]:font-semibold [&_ol]:my-1 [&_ol]:ml-5 [&_ol]:list-decimal [&_p]:my-1 [&_strong]:font-semibold [&_ul]:my-1 [&_ul]:ml-5 [&_ul]:list-disc"
                  data-testid="recharge-bonus-notice"
                  v-html="renderedBonusNotice"
                ></div>
                <AmountInput
                  v-model="amount"
                  :amounts="[50, 100, 200, 500]"
                  :min="globalMinAmount"
                  :max="globalMaxAmount"
                  :bonus-tiers="rechargeBonusTiers"
                  :bonus-mode="rechargeBonusMode"
                  :multiplier="balanceRechargeMultiplier"
                  :currency="selectedCurrency"
                />
                <p v-if="amountError" role="status" class="mt-3 text-xs text-amber-600 dark:text-amber-300">{{ amountError }}</p>
              </section>
              <aside class="billing-checkout" :aria-label="t('payment.orderSummary')">
                <div class="billing-receipt">
                  <div class="billing-section-heading">
                    <h3>{{ t('payment.rechargeDesign.receiptTitle') }}</h3>
                    <Icon name="creditCard" size="md" aria-hidden="true" />
                  </div>
                  <div class="billing-credit-summary" :class="{ 'is-empty': validAmount <= 0 }" data-testid="recharge-credited-row" aria-live="polite" aria-atomic="true">
                    <span>{{ t('payment.rechargeBenefits.totalCredit') }}</span>
                    <strong v-if="validAmount > 0">${{ creditedAmount.toFixed(2) }}<small>USD</small></strong>
                    <strong v-else class="billing-credit-placeholder">—<small>USD</small></strong>
                    <p v-if="validAmount <= 0">{{ t('payment.selectAmountHint') }}</p>
                    <p v-else-if="showBonusRow">{{ t('payment.rechargeBenefits.creditComposition', { base: '$' + bonusQuote.base.toFixed(2), bonus: '$' + bonusQuote.bonus.toFixed(2) }) }}</p>
                    <p v-else>{{ t('payment.rechargeBenefits.walletCredit') }}</p>
                  </div>
                  <div v-if="validAmount > 0" class="billing-breakdown">
                    <div class="space-y-2 text-sm">
                      <div class="flex justify-between">
                        <span class="text-gray-500 dark:text-gray-400">{{ t('payment.paymentAmount') }}</span>
                        <span :class="discountAmount > 0 ? 'text-gray-400 line-through dark:text-gray-500' : 'text-gray-900 dark:text-white'">{{ formatSelectedPaymentAmount(validAmount) }}</span>
                      </div>
                      <div v-if="discountAmount > 0" class="flex justify-between" data-testid="recharge-discount-row">
                        <span class="text-gray-500 dark:text-gray-400">{{ t('payment.rechargeBonus.discountLabelWithPercent', { percent: formatRechargeBonusNumber(bonusQuote.percent) }) }}</span>
                        <span class="billing-benefit-value">-{{ formatSelectedPaymentAmount(discountAmount) }}</span>
                      </div>
                      <div v-if="feeRate > 0" class="flex justify-between">
                        <span class="text-gray-500 dark:text-gray-400">{{ t('payment.fee') }} ({{ feeRate }}%)</span>
                        <span class="text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(feeAmount) }}</span>
                      </div>
                      <div v-if="showBonusRow" class="flex justify-between" data-testid="recharge-bonus-row">
                        <span class="text-gray-500 dark:text-gray-400">{{ t('payment.rechargeBonus.amountLabelWithPercent', { percent: formatRechargeBonusNumber(bonusQuote.percent) }) }}</span>
                        <span class="billing-benefit-value">+${{ bonusQuote.bonus.toFixed(2) }}</span>
                      </div>
                      <p v-if="balanceRechargeMultiplier !== 1" class="border-t border-gray-200 pt-2 text-xs text-gray-500 dark:border-dark-600 dark:text-gray-400">
                        {{ t('payment.rechargeRatePreview', { currency: selectedCurrency, usd: formatBalanceRechargeMultiplier(balanceRechargeMultiplier) }) }}
                      </p>
                    </div>
                  </div>
                  <div v-if="enabledMethods.length >= 1" class="billing-methods">
                    <PaymentMethodSelector
                      :methods="methodOptions"
                      :selected="selectedMethod"
                      @select="selectedMethod = $event"
                    />
                  </div>
                  <div class="billing-total" aria-live="polite" aria-atomic="true">
                    <span>{{ t('payment.actualPay') }}</span>
                    <strong>{{ formatSelectedPaymentAmount(totalAmount) }}<small>{{ selectedCurrency }}</small></strong>
                  </div>
                  <button class="billing-pay-button" type="button" :disabled="!canSubmit || submitting" @click="handleSubmitRecharge">
                    <span v-if="submitting" class="flex items-center justify-center gap-2">
                      <span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>
                      {{ t('common.processing') }}
                    </span>
                    <span v-else>{{ t('payment.createOrder') }} {{ formatSelectedPaymentAmount(totalAmount) }}<Icon name="arrowRight" size="sm" aria-hidden="true" /></span>
                  </button>
                  <p class="billing-receipt-note"><Icon name="infoCircle" size="sm" aria-hidden="true" />{{ t('payment.rechargeDesign.receiptNote') }}</p>
                </div>
              </aside>
            </div>
          </template>
          <!-- Subscribe Tab -->
          <template v-else-if="activeTab === 'subscription'">
            <div v-if="checkout.plans.length === 0" class="card py-16 text-center">
              <Icon name="gift" size="xl" class="mx-auto mb-3 text-gray-300 dark:text-dark-600" />
              <p class="text-gray-500 dark:text-gray-400">{{ t('payment.noPlans') }}</p>
            </div>
            <div v-else class="billing-recharge-grid billing-subscription-grid">
              <section class="billing-amount-panel billing-plan-panel" :aria-label="t('payment.selectPlan')">
                <div class="billing-plans-heading">
                  <h3>{{ t('payment.selectPlan') }}</h3>
                  <span>{{ t('payment.subscriptionDesign.selectionHint') }}</span>
                </div>
                <div class="billing-plan-options">
                  <SubscriptionPlanCard
                    v-for="plan in checkout.plans" :key="plan.id" :plan="plan"
                    :active-subscriptions="activeSubscriptions" selection-mode
                    :selected="selectedPlan?.id === plan.id" @select="selectPlan"
                  />
                </div>
              </section>
              <aside class="billing-checkout" :aria-label="t('payment.orderSummary')" data-testid="subscription-checkout">
                <div class="billing-receipt">
                  <div class="billing-section-heading">
                    <h3>{{ t('payment.subscriptionDesign.receiptTitle') }}</h3>
                    <Icon name="gift" size="md" aria-hidden="true" />
                  </div>
                  <div class="billing-credit-summary billing-plan-summary" :class="{ 'is-empty': !selectedPlan }" aria-live="polite" aria-atomic="true">
                    <template v-if="selectedPlan">
                      <span>{{ selectedPlanCredit ? t('payment.rechargeBenefits.totalCredit') : selectedPlan.name }}</span>
                      <strong v-if="selectedPlanCredit" data-testid="subscription-credited-total">{{ formatPaymentAmount(selectedPlanCredit.total, 'USD') }}<small>USD</small></strong>
                      <strong v-else>{{ formatSelectedPaymentAmount(subPaymentAmount) }}<small>{{ selectedCurrency }}</small></strong>
                      <p v-if="selectedPlanCredit && selectedPlanCredit.base != null && selectedPlanCredit.bonus != null && selectedPlanCredit.bonus > 0">
                        {{ t('payment.rechargeBenefits.creditComposition', { base: formatPaymentAmount(selectedPlanCredit.base, 'USD'), bonus: formatPaymentAmount(selectedPlanCredit.bonus, 'USD') }) }}
                      </p>
                      <p v-if="selectedPlanCredit">{{ selectedPlan.name }}</p>
                      <template v-if="selectedPack">
                        <p v-if="existingQuota !== null" class="font-semibold" data-testid="pack-checkout-total">
                          {{ t('payment.packs.after', { current: formatPaymentAmount(existingQuota, 'USD'), total: formatPaymentAmount(existingQuota + selectedPack, 'USD') }) }}
                        </p>
                        <p data-testid="pack-checkout-rule">{{ t('payment.packs.rule') }}</p>
                      </template>
                    </template>
                    <template v-else>
                      <span>{{ t('payment.subscriptionDesign.planPrice') }}</span>
                      <strong>—<small>{{ selectedCurrency }}</small></strong>
                      <p>{{ t('payment.subscriptionDesign.emptyHint') }}</p>
                    </template>
                  </div>
                  <section v-if="selectedPlan" class="billing-selected-plan-details" data-testid="subscription-entitlements">
                    <h4>{{ t('payment.subscriptionDesign.entitlements') }}</h4>
                    <SubscriptionPlanDetails :plan="selectedPlan" />
                  </section>
                  <div v-if="selectedPlan && (selectedPlanCredit || subSavingsAmount > 0 || feeRate > 0)" class="billing-breakdown">
                    <div class="space-y-2 text-sm">
                      <div v-if="selectedPlanCredit" class="flex justify-between">
                        <span>{{ t('payment.paymentAmount') }}</span>
                        <span>{{ formatSelectedPaymentAmount(subPaymentAmount) }}</span>
                      </div>
                      <div v-if="selectedPlanCredit && selectedPlanCredit.bonus != null && selectedPlanCredit.bonus > 0" class="flex justify-between" data-testid="subscription-bonus">
                        <span>{{ selectedPlanCredit.bonusPercent != null ? t('payment.rechargeBonus.amountLabelWithPercent', { percent: formatRechargeBonusNumber(selectedPlanCredit.bonusPercent) }) : t('payment.rechargeBonus.amountLabel') }}</span>
                        <span class="billing-benefit-value">+{{ formatPaymentAmount(selectedPlanCredit.bonus, 'USD') }}</span>
                      </div>
                      <div v-if="subSavingsAmount > 0" class="flex justify-between">
                        <span>{{ t('payment.admin.originalPrice') }}</span>
                        <span class="line-through">{{ formatSelectedSubscriptionPaymentAmount(selectedPlan.original_price ?? selectedPlan.price) }}</span>
                      </div>
                      <div v-if="subSavingsAmount > 0" class="flex justify-between" data-testid="subscription-savings">
                        <span>{{ t('payment.subscriptionDesign.orderSavings') }}</span>
                        <span class="billing-benefit-value">-{{ formatSelectedPaymentAmount(subSavingsAmount) }}</span>
                      </div>
                      <div v-if="feeRate > 0" class="flex justify-between">
                        <span>{{ t('payment.fee') }} ({{ feeRate }}%)</span>
                        <span>{{ formatSelectedPaymentAmount(subFeeAmount) }}</span>
                      </div>
                    </div>
                  </div>
                  <div v-if="enabledMethods.length >= 1" class="billing-methods">
                    <PaymentMethodSelector :methods="subMethodOptions" :selected="selectedMethod" @select="selectedMethod = $event" />
                  </div>
                  <p v-else class="billing-receipt-note" role="status">{{ t('payment.notAvailable') }}</p>
                  <div class="billing-total" aria-live="polite" aria-atomic="true">
                    <span>{{ t('payment.actualPay') }}</span>
                    <strong>{{ selectedPlan ? formatSelectedPaymentAmount(subTotalAmount) : '—' }}<small>{{ selectedCurrency }}</small></strong>
                  </div>
                  <button class="billing-pay-button" type="button" :disabled="!canSubmitSubscription || submitting" @click="confirmSubscribe">
                    <span v-if="submitting" class="flex items-center justify-center gap-2">
                      <span class="h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent"></span>
                      {{ t('common.processing') }}
                    </span>
                    <span v-else-if="selectedPlan">{{ t('payment.createOrder') }} {{ formatSelectedPaymentAmount(subTotalAmount) }}<Icon name="arrowRight" size="sm" aria-hidden="true" /></span>
                    <span v-else>{{ t('payment.selectPlan') }}</span>
                  </button>
                  <p v-if="!['alipay', 'wxpay'].includes(normalizeVisibleMethod(selectedMethod))" class="billing-receipt-note"><Icon name="infoCircle" size="sm" aria-hidden="true" />{{ t('payment.subscriptionDesign.receiptNote') }}</p>
                </div>
              </aside>
            </div>
            <!-- Active subscriptions (compact, below plan list) -->
            <div v-if="activeSubscriptions.length > 0" class="billing-active-subscriptions">
              <p class="mb-2 text-xs font-medium text-gray-400 dark:text-gray-500">{{ t('payment.activeSubscription') }}</p>
              <div class="space-y-2">
                <div v-for="sub in activeSubscriptions" :key="sub.id"
                  class="flex items-center gap-3 rounded-xl border border-gray-100 bg-white px-3 py-2 dark:border-dark-700 dark:bg-dark-800">
                  <div :class="['h-6 w-1 shrink-0 rounded-full', platformAccentBarClass(sub.group?.platform || '')]" />
                  <div class="min-w-0 flex-1">
                    <div class="flex items-center gap-1.5">
                      <span class="truncate text-xs font-semibold text-gray-900 dark:text-white">{{ sub.group?.name || t('payment.groupFallback', { id: sub.group_id }) }}</span>
                      <span :class="['shrink-0 rounded-full px-1.5 py-0.5 text-[9px] font-medium', platformBadgeLightClass(sub.group?.platform || '')]">{{ platformLabel(sub.group?.platform || '') }}</span>
                    </div>
                    <div class="flex flex-wrap gap-x-3 text-[11px] text-gray-400 dark:text-gray-500">
                      <span v-if="sub.pack_summary">{{ t('payment.packs.available') }} {{ formatPaymentAmount(sub.pack_summary.remaining_usd, 'USD') }}</span>
                      <span v-else-if="sub.expires_at">{{ t('userSubscriptions.daysRemaining', { days: getDaysRemaining(sub.expires_at) }) }}</span>
                      <span v-else>{{ t('userSubscriptions.noExpiration') }}</span>
                    </div>
                  </div>
                  <span class="badge badge-success shrink-0 text-[10px]">{{ t(packStatusKey(sub) ?? 'userSubscriptions.status.active') }}</span>
                </div>
              </div>
            </div>
          </template>
        </template>
        <section class="billing-purchase-notes" :aria-label="t('payment.purchaseNotes.title')">
          <details v-if="paymentPhase === 'select' && (activeTab === 'subscription' || !checkout.balance_disabled)" :key="activeTab" open data-testid="purchase-usage-notes">
            <summary>{{ t('payment.purchaseNotes.title') }}<Icon name="chevronDown" size="sm" aria-hidden="true" /></summary>
            <ul>
              <template v-if="activeTab === 'subscription'">
                <li>{{ t('payment.subscriptionNotes.renewal') }}</li>
                <li>{{ t('payment.subscriptionNotes.validity') }}</li>
                <li>{{ t('payment.subscriptionNotes.access') }}</li>
              </template>
              <template v-else>
                <li>{{ t('payment.purchaseNotes.validity') }}</li>
                <li>{{ t('payment.purchaseNotes.balance') }}</li>
                <li>{{ t('payment.purchaseNotes.usage') }}</li>
              </template>
              <li>{{ t('payment.purchaseNotes.manualPayment') }}</li>
              <li>{{ t('payment.purchaseNotes.order') }}</li>
            </ul>
          </details>
          <div class="billing-invoice" data-testid="payment-invoice-notice">
            <div class="billing-invoice-intro">
              <Icon name="document" size="md" aria-hidden="true" />
              <div>
                <h3>{{ t('payment.purchaseNotes.invoiceTitle') }}</h3>
                <p>{{ t('payment.purchaseNotes.invoiceHint') }}</p>
              </div>
            </div>
            <div class="billing-invoice-contact">
              <svg class="billing-contact-icon" viewBox="0 0 48 54" fill="none" stroke="currentColor"
                stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M11 23C10 11.5 16.8 2.8 25 2.6c6.7-.2 10.7 4 12.2 9.4 2.2 0 4 .6 5.3 1.7-1.1 1.6-2.8 2.6-5.1 3.5-.7 2-.6 5.2.2 7.3 4.3 13.8-1.1 24-13.5 24-12.2 0-17.7-9.8-13.1-25.5Z" />
                <path d="M11 22.8c5 2.9 16.8 2.2 26-2.1M10.7 23.4C6.9 27.5 2.1 35.4 3.4 38.3c.9 2.1 3.6.9 5.6-1.3M37.8 24c3.7 4.4 8.1 11 7.2 14.4-.5 2-3.1 1.5-5.7-1.1M14.9 46.5c-3 .8-6 2.6-5.7 4.2.3 1 2.7.8 5.6.8 2.9 0 3.1-1.1 4.2-3.2M32.7 46.6c3.2 1.1 6.5 2.8 6.1 4.1-.3 1.2-3 .8-5.4.8-3.1 0-3.4-1.4-4.1-3.4" />
                <circle cx="30.3" cy="12" r="1.9" fill="currentColor" stroke="none" />
              </svg>
              <span class="sr-only">QQ</span>
              <strong>{{ merchantQQ }}</strong>
            </div>
          </div>
        </section>
        <div v-if="(checkout.help_text || checkout.help_image_url) && paymentPhase === 'select'" class="card p-4">
          <div class="flex flex-col items-center gap-3">
            <img v-if="checkout.help_image_url" :src="checkout.help_image_url" alt=""
              class="h-40 max-w-full cursor-pointer rounded-lg object-contain transition-opacity hover:opacity-80"
              @click="previewImage = checkout.help_image_url" />
            <div v-if="checkout.help_text" class="markdown-body w-full overflow-x-auto break-words" v-html="renderedHelpText"></div>
          </div>
        </div>
      </template>
    </div>
    <!-- Renewal Plan Selection Modal -->
    <Teleport to="body">
      <Transition name="modal">
        <div v-if="showRenewalModal" class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm p-4" @click.self="closeRenewalModal">
          <div class="relative flex max-h-full w-full max-w-lg flex-col rounded-2xl border border-gray-200 bg-white p-6 shadow-2xl dark:border-dark-700 dark:bg-dark-900">
            <!-- Close button -->
            <button class="absolute right-4 top-4 rounded-lg p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-200" @click="closeRenewalModal">
              <svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" /></svg>
            </button>
            <h3 class="mb-4 shrink-0 text-lg font-semibold text-gray-900 dark:text-white">{{ t('payment.selectPlan') }}</h3>
            <div class="min-h-0 space-y-4 overflow-y-auto">
              <SubscriptionPlanCard v-for="plan in renewalPlans" :key="plan.id" :plan="plan" :active-subscriptions="activeSubscriptions" @select="selectPlanFromModal" />
            </div>
          </div>
        </div>
      </Transition>
    </Teleport>
    <!-- Image Preview Overlay -->
    <Teleport to="body">
      <Transition name="modal">
        <div v-if="previewImage" class="fixed inset-0 z-[60] flex items-center justify-center bg-black/70 backdrop-blur-sm" @click="previewImage = ''">
          <img :src="previewImage" alt="" class="max-h-[85vh] max-w-[90vw] rounded-xl object-contain shadow-2xl" />
        </div>
      </Transition>
    </Teleport>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import '@/styles/announcement-markdown.css'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { usePaymentStore } from '@/stores/payment'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { useAppStore } from '@/stores'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import { paymentAPI } from '@/api/payment'
import { extractApiErrorMessage, extractI18nErrorMessage } from '@/utils/apiError'
import { isMobileDevice } from '@/utils/device'
import type { SubscriptionPlan, CheckoutInfoResponse, CreateOrderResult, OrderType } from '@/types/payment'
import { formatBalanceRechargeMultiplier, formatRechargeBonusNumber, normalizeRechargeBonusMode, normalizeRechargeBonusTiers, quoteRechargeBonus } from '@/utils/rechargeBonus'
import AppLayout from '@/components/layout/AppLayout.vue'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'
import { METHOD_ORDER, getPaymentPopupFeatures } from '@/components/payment/providerConfig'
import {
  PAYMENT_RECOVERY_STORAGE_KEY,
  buildCreateOrderPayload,
  clearPaymentRecoverySnapshot,
  decidePaymentLaunch,
  getVisibleMethods,
  normalizeVisibleMethod,
  readPaymentRecoverySnapshot,
  type PaymentRecoverySnapshot,
  writePaymentRecoverySnapshot,
} from '@/components/payment/paymentFlow'
import { platformAccentBarClass, platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import SubscriptionPlanCard from '@/components/payment/SubscriptionPlanCard.vue'
import SubscriptionPlanDetails from '@/components/payment/SubscriptionPlanDetails.vue'
import { packQuota, planCredit } from '@/components/payment/subscriptionCredit'
import { packStatusKey } from '@/composables/useSubscriptionPacks'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import Icon from '@/components/icons/Icon.vue'
import { DEFAULT_PAYMENT_CURRENCY, formatPaymentAmount, normalizePaymentCurrency } from '@/components/payment/currency'
import type { PaymentMethodOption } from '@/components/payment/PaymentMethodSelector.vue'
import { buildPaymentErrorToastMessage, describePaymentScenarioError } from './paymentUx'
import { hasWechatResumeQuery, parseWechatResumeRoute, stripWechatResumeQuery } from './paymentWechatResume'

const i18n = useI18n()
const { t } = i18n
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const paymentStore = usePaymentStore()
const subscriptionStore = useSubscriptionStore()
const appStore = useAppStore()
const merchantQQ = '502348912'

const user = computed(() => authStore.user)
const activeSubscriptions = computed(() => subscriptionStore.activeSubscriptions)

function getDaysRemaining(expiresAt: string): number {
  const diff = new Date(expiresAt).getTime() - Date.now()
  return Math.max(0, Math.ceil(diff / (1000 * 60 * 60 * 24)))
}

const loading = ref(true)
const submitting = ref(false)
const errorMessage = ref('')
const errorHintMessage = ref('')
const activeTab = ref<'recharge' | 'subscription'>('recharge')
const amount = ref<number | null>(null)
const selectedMethod = ref('')
const selectedPlan = ref<SubscriptionPlan | null>(null)
const previewImage = ref('')

const paymentPhase = ref<'select' | 'paying'>('select')

interface CreateOrderOptions {
  openid?: string
  wechatResumeToken?: string
  paymentType?: string
  isResume?: boolean
  mobileQrFallbackAttempted?: boolean
}

interface WeixinJSBridgeLike {
  invoke(
    action: string,
    payload: Record<string, unknown>,
    callback: (result: Record<string, unknown>) => void,
  ): void
}

function emptyPaymentState(): PaymentRecoverySnapshot {
  return {
    orderId: 0,
    amount: 0,
    qrCode: '',
    expiresAt: '',
    paymentType: '',
    payUrl: '',
    outTradeNo: '',
    clientSecret: '',
    intentId: '',
    currency: '',
    countryCode: '',
    paymentEnv: '',
    payAmount: 0,
    orderType: '',
    paymentMode: '',
    resumeToken: '',
    alipayMobilePrecreateDeepLink: false,
    createdAt: 0,
  }
}

function getWeixinJSBridge(): WeixinJSBridgeLike | undefined {
  return (window as Window & { WeixinJSBridge?: WeixinJSBridgeLike }).WeixinJSBridge
}

function waitForWeixinJSBridge(timeoutMs = 4000): Promise<WeixinJSBridgeLike | null> {
  const existing = getWeixinJSBridge()
  if (existing) return Promise.resolve(existing)

  return new Promise((resolve) => {
    let settled = false
    const finish = (bridge: WeixinJSBridgeLike | null) => {
      if (settled) return
      settled = true
      document.removeEventListener('WeixinJSBridgeReady', handleReady)
      document.removeEventListener('onWeixinJSBridgeReady', handleReady)
      window.clearTimeout(timer)
      resolve(bridge)
    }
    const handleReady = () => finish(getWeixinJSBridge() ?? null)
    const timer = window.setTimeout(() => finish(getWeixinJSBridge() ?? null), timeoutMs)
    document.addEventListener('WeixinJSBridgeReady', handleReady, false)
    document.addEventListener('onWeixinJSBridgeReady', handleReady, false)
  })
}

async function invokeWechatJsapiPayment(payload: Record<string, unknown>): Promise<Record<string, unknown>> {
  const bridge = await waitForWeixinJSBridge()
  if (!bridge) {
    throw new Error('WECHAT_JSAPI_UNAVAILABLE')
  }
  return new Promise((resolve) => {
    bridge.invoke('getBrandWCPayRequest', payload, (result) => resolve(result || {}))
  })
}

const paymentState = ref<PaymentRecoverySnapshot>(emptyPaymentState())
const isManualCheckout = computed(() => paymentPhase.value === 'paying' && paymentState.value.paymentMode === 'manual')

function persistRecoverySnapshot(snapshot: PaymentRecoverySnapshot) {
  if (typeof window === 'undefined' || !snapshot.orderId) return
  // Receipt images stay on the order so large originals do not fill browser storage.
  const recovery = snapshot.paymentMode === 'manual' ? { ...snapshot, qrCode: '' } : snapshot
  writePaymentRecoverySnapshot(window.localStorage, recovery, PAYMENT_RECOVERY_STORAGE_KEY)
}

function removeRecoverySnapshot() {
  if (typeof window === 'undefined') return
  clearPaymentRecoverySnapshot(window.localStorage, PAYMENT_RECOVERY_STORAGE_KEY)
}

function resetPayment() {
  paymentPhase.value = 'select'
  paymentState.value = emptyPaymentState()
  removeRecoverySnapshot()
}

async function redirectToPaymentResult(state: PaymentRecoverySnapshot): Promise<void> {
  const query: Record<string, string | undefined> = {}
  if (state.orderId > 0) {
    query.order_id = String(state.orderId)
  }
  if (state.outTradeNo) {
    query.out_trade_no = state.outTradeNo
  }
  if (state.resumeToken) {
    query.resume_token = state.resumeToken
  }
  await router.push({
    path: '/payment/result',
    query,
  })
}

function buildWechatOAuthAuthorizeUrl(
  authorizeUrl: string,
  context: { paymentType: string; orderType: OrderType; planId?: number; orderAmount: number },
): string {
  const normalizedUrl = authorizeUrl.trim()
  if (!normalizedUrl || typeof window === 'undefined') {
    return normalizedUrl
  }

  try {
    const targetUrl = new URL(normalizedUrl, window.location.origin)
    const redirectPath = targetUrl.searchParams.get('redirect') || '/purchase'
    const redirectUrl = new URL(redirectPath, window.location.origin)
    const paymentType = normalizeVisibleMethod(context.paymentType) || context.paymentType.trim() || 'wxpay'

    redirectUrl.searchParams.set('payment_type', paymentType)
    redirectUrl.searchParams.set('order_type', context.orderType)

    if (context.planId) {
      redirectUrl.searchParams.set('plan_id', String(context.planId))
    } else {
      redirectUrl.searchParams.delete('plan_id')
    }

    if (context.orderAmount > 0) {
      redirectUrl.searchParams.set('amount', String(context.orderAmount))
    } else {
      redirectUrl.searchParams.delete('amount')
    }

    targetUrl.searchParams.set('redirect', `${redirectUrl.pathname}${redirectUrl.search}`)
    return targetUrl.toString()
  } catch {
    return normalizedUrl
  }
}

function onPaymentDone() {
  const wasSubscription = paymentState.value.orderType === 'subscription'
  resetPayment()
  selectedPlan.value = null
  if (wasSubscription) {
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
  }
}

async function onPaymentSuccess() {
  const completedPayment = { ...paymentState.value }
  removeRecoverySnapshot()
  authStore.refreshUser()
  if (paymentState.value.orderType === 'subscription') {
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
  }
  await redirectToPaymentResult(completedPayment)
}

function onPaymentSettled() {
  removeRecoverySnapshot()
}

// All checkout data from single API call
const checkout = ref<CheckoutInfoResponse>({
  methods: {}, global_min: 0, global_max: 0,
  plans: [], balance_disabled: false, balance_recharge_multiplier: 1, subscription_usd_to_cny_rate: 0, recharge_fee_rate: 0, help_text: '', help_image_url: '', stripe_publishable_key: '',
  recharge_bonus_tiers: [], recharge_bonus_mode: 'bonus', recharge_bonus_notice: '',
})

const renderedHelpText = computed(() => DOMPurify.sanitize(
  marked.parse(checkout.value.help_text || '', { async: false, gfm: true, breaks: false }),
))

// 充值赠送活动文案：后台 Markdown 配置，空字符串时金额卡顶部不渲染
const renderedBonusNotice = computed(() => {
  const raw = (checkout.value.recharge_bonus_notice || '').trim()
  if (!raw) return ''
  return DOMPurify.sanitize(marked.parse(raw, { async: false, gfm: true, breaks: true }))
})

// 订阅功能开关（public settings 的 subscription_enabled，opt-out）。关闭后购买页只保留充值：
// 不再渲染「订阅」tab，只剩单个 tab 时顶部切换器也随之隐藏。
const subscriptionEnabled = computed(() => resolveFeatureFlag(appStore.cachedPublicSettings, FeatureFlags.subscription))

const tabs = computed(() => {
  const result: { key: 'recharge' | 'subscription'; label: string }[] = []
  if (!checkout.value.balance_disabled) result.push({ key: 'recharge', label: t('payment.tabTopUp') })
  if (subscriptionEnabled.value) result.push({ key: 'subscription', label: t('payment.tabSubscribe') })
  return result
})

// tab 列表随 checkout（balance_disabled）与订阅开关变化。当前 tab 不在列表里时收敛到第一个可用 tab，
// 两个方向都覆盖：关闭订阅 → 回到充值；仅订阅站点重新打开订阅 → 进入订阅。列表为空时模板展示不可用提示。
watch(tabs, (available) => {
  if (available.some((tab) => tab.key === activeTab.value)) return
  const leavingSubscription = activeTab.value === 'subscription'
  activeTab.value = available[0]?.key ?? 'recharge'
  if (leavingSubscription) selectedPlan.value = null
})

const visibleMethods = computed(() => getVisibleMethods(checkout.value.methods))
const enabledMethods = computed(() => Object.keys(visibleMethods.value))
const validAmount = computed(() => amount.value ?? 0)
const balanceRechargeMultiplier = computed(() => {
  const multiplier = checkout.value.balance_recharge_multiplier
  return Number.isFinite(multiplier) && multiplier > 0 ? multiplier : 1
})
// 订阅 CNY 换算汇率（1 USD = X CNY）。0 = 未配置，订阅保持 price 直付（与后端 opt-in 条件严格镜像）。
const subscriptionUsdToCnyRate = computed(() => {
  const rate = checkout.value.subscription_usd_to_cny_rate
  return Number.isFinite(rate) && rate > 0 ? rate : 0
})
const rechargeBonusTiers = computed(() => normalizeRechargeBonusTiers(checkout.value.recharge_bonus_tiers))
const rechargeBonusMode = computed(() => normalizeRechargeBonusMode(checkout.value.recharge_bonus_mode))

// Check if an amount fits a method's [min, max]. 0 = no limit.
function amountFitsMethod(amt: number, methodType: string): boolean {
  if (amt <= 0) return true
  const ml = visibleMethods.value[methodType]
  if (!ml) return false
  if (ml.single_min > 0 && amt < ml.single_min) return false
  if (ml.single_max > 0 && amt > ml.single_max) return false
  return true
}

// Visible methods decide the amount range shown to users.
const globalMinAmount = computed(() => {
  const limits = Object.values(visibleMethods.value)
  if (limits.length === 0) return 0
  if (limits.some(limit => limit.single_min <= 0)) return 0
  return Math.min(...limits.map(limit => limit.single_min))
})
const globalMaxAmount = computed(() => {
  const limits = Object.values(visibleMethods.value)
  if (limits.length === 0) return 0
  if (limits.some(limit => limit.single_max <= 0)) return 0
  return Math.max(...limits.map(limit => limit.single_max))
})

// Selected method's limits (for validation and error messages)
const selectedLimit = computed(() => visibleMethods.value[selectedMethod.value])
const selectedCurrency = computed(() => normalizePaymentCurrency(selectedLimit.value?.currency))
const localeCode = computed(() => {
  const raw = i18n.locale as unknown
  if (typeof raw === 'string') return raw
  if (raw && typeof raw === 'object' && 'value' in raw) {
    return String((raw as { value?: string }).value || '')
  }
  return undefined
})

function currencyFractionDigits(currency: string): number {
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency,
    }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function roundPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.round(value * factor) / factor
}

function ceilPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.ceil(value * factor) / factor
}

function subscriptionPaymentAmountForCurrency(value: number, currency: string): number {
  const rate = subscriptionUsdToCnyRate.value
  if (rate <= 0 || currency !== DEFAULT_PAYMENT_CURRENCY) return roundPaymentAmount(value, currency)
  return roundPaymentAmount(value * rate, currency)
}

function formatSelectedPaymentAmount(value: number): string {
  return formatPaymentAmount(value, selectedCurrency.value, localeCode.value)
}

function formatSelectedSubscriptionPaymentAmount(value: number): string {
  return formatSelectedPaymentAmount(subscriptionPaymentAmountForCurrency(value, selectedCurrency.value))
}

// 充值优惠：输入金额精确匹配档位；赠金模式按到账基数（输入 × 倍率）加赠送，折扣模式按百分比减实付。
// 与后端 quoteRechargeBonus 一致；渠道限额、手续费、实付都按折后基数（payBaseAmount）计算，提交仍发送输入金额。
const bonusQuote = computed(() => quoteRechargeBonus(rechargeBonusTiers.value, validAmount.value, {
  multiplier: balanceRechargeMultiplier.value,
  mode: rechargeBonusMode.value,
  currencyDigits: currencyFractionDigits(selectedCurrency.value),
}))
const payBaseAmount = computed(() => bonusQuote.value.payBase)
const discountAmount = computed(() => roundPaymentAmount(validAmount.value - payBaseAmount.value, selectedCurrency.value))
const creditedAmount = computed(() => bonusQuote.value.credited)
const showBonusRow = computed(() => bonusQuote.value.mode !== 'discount' && bonusQuote.value.bonus > 0)

const methodOptions = computed<PaymentMethodOption[]>(() =>
  enabledMethods.value.map((type) => {
    const ml = visibleMethods.value[type]
    return {
      type,
      display_name: ml?.display_name,
      fee_rate: ml?.fee_rate ?? 0,
      available: ml?.available !== false && amountFitsMethod(payBaseAmount.value, type),
    }
  })
)

const feeRate = computed(() => checkout.value?.recharge_fee_rate ?? 0)
const feeAmount = computed(() =>
  feeRate.value > 0 && payBaseAmount.value > 0
    ? Math.ceil(((payBaseAmount.value * feeRate.value) / 100) * 100) / 100
    : 0
)
const totalAmount = computed(() =>
  feeRate.value > 0 && payBaseAmount.value > 0
    ? Math.round((payBaseAmount.value + feeAmount.value) * 100) / 100
    : payBaseAmount.value
)

const amountError = computed(() => {
  if (validAmount.value <= 0) return ''
  // No method can handle this amount
  if (!enabledMethods.value.some((m) => amountFitsMethod(payBaseAmount.value, m))) {
    return t('payment.amountNoMethod')
  }
  // Selected method can't handle this amount (but others can)
  const ml = selectedLimit.value
  if (ml) {
    if (ml.single_min > 0 && payBaseAmount.value < ml.single_min) return t('payment.amountTooLow', { min: formatSelectedPaymentAmount(ml.single_min) })
    if (ml.single_max > 0 && payBaseAmount.value > ml.single_max) return t('payment.amountTooHigh', { max: formatSelectedPaymentAmount(ml.single_max) })
  }
  return ''
})

const canSubmit = computed(() =>
  validAmount.value > 0
    && amountFitsMethod(payBaseAmount.value, selectedMethod.value)
    && selectedLimit.value?.available !== false
)

const subPaymentAmount = computed(() => {
  const price = selectedPlan.value?.price ?? 0
  return subscriptionPaymentAmountForCurrency(price, selectedCurrency.value)
})

const selectedPack = computed(() => selectedPlan.value ? packQuota(selectedPlan.value) : null)
const existingQuota = computed(() => {
  if (!selectedPack.value) return null
  const sub = activeSubscriptions.value.find(s => s.group_id === selectedPlan.value?.group_id && s.status === 'active')
  if (!sub) return null
  if (sub.pack_summary) return sub.pack_summary.remaining_usd
  return Math.max(0, (sub.group?.monthly_limit_usd ?? selectedPack.value) - (sub.monthly_usage_usd || 0))
})
const selectedPlanCredit = computed(() => selectedPlan.value ? planCredit(selectedPlan.value) : null)

const subSavingsAmount = computed(() => {
  const plan = selectedPlan.value
  if (selectedPlanCredit.value || !plan?.original_price || plan.original_price <= plan.price) return 0
  return roundPaymentAmount(
    subscriptionPaymentAmountForCurrency(plan.original_price, selectedCurrency.value) - subPaymentAmount.value,
    selectedCurrency.value,
  )
})

const subFeeAmount = computed(() => {
  if (feeRate.value <= 0 || subPaymentAmount.value <= 0) return 0
  return ceilPaymentAmount((subPaymentAmount.value * feeRate.value) / 100, selectedCurrency.value)
})

const subTotalAmount = computed(() => {
  if (feeRate.value <= 0 || subPaymentAmount.value <= 0) return subPaymentAmount.value
  return roundPaymentAmount(subPaymentAmount.value + subFeeAmount.value, selectedCurrency.value)
})

function subscriptionTotalAmountForCurrency(value: number, currency: string): number {
  const paymentAmount = subscriptionPaymentAmountForCurrency(value, currency)
  if (feeRate.value <= 0 || paymentAmount <= 0) return paymentAmount
  const fee = ceilPaymentAmount((paymentAmount * feeRate.value) / 100, currency)
  return roundPaymentAmount(paymentAmount + fee, currency)
}

// Subscription-specific: method options based on gateway pay amount
const subMethodOptions = computed<PaymentMethodOption[]>(() => {
  const price = selectedPlan.value?.price ?? 0
  return enabledMethods.value.map((type) => {
    const ml = visibleMethods.value[type]
    const currency = normalizePaymentCurrency(ml?.currency)
    return {
      type,
      display_name: ml?.display_name,
      fee_rate: ml?.fee_rate ?? 0,
      available: ml?.available !== false && amountFitsMethod(subscriptionTotalAmountForCurrency(price, currency), type),
    }
  })
})

const canSubmitSubscription = computed(() =>
  selectedPlan.value !== null
    && amountFitsMethod(subTotalAmount.value, selectedMethod.value)
    && selectedLimit.value?.available !== false
)

// Auto-switch to first available method when current selection can't handle the amount
watch(() => [payBaseAmount.value, selectedMethod.value] as const, ([amt, method]) => {
  if (amt <= 0 || amountFitsMethod(amt, method)) return
  const available = enabledMethods.value.find((m) => amountFitsMethod(amt, m))
  if (available) selectedMethod.value = available
})

// Renewal modal state
const showRenewalModal = ref(false)
const renewGroupId = ref<number | null>(null)
const renewalPlans = computed(() => {
  if (renewGroupId.value == null) return []
  return checkout.value.plans.filter(p => p.group_id === renewGroupId.value)
})

function selectPlan(plan: SubscriptionPlan) {
  selectedPlan.value = plan
  errorMessage.value = ''
}

function selectPlanFromModal(plan: SubscriptionPlan) {
  showRenewalModal.value = false
  renewGroupId.value = null
  selectedPlan.value = plan
  errorMessage.value = ''
}

function closeRenewalModal() {
  showRenewalModal.value = false
  renewGroupId.value = null
}

async function handleSubmitRecharge() {
  if (!canSubmit.value || submitting.value) return
  await createOrder(validAmount.value, 'balance')
}

async function confirmSubscribe() {
  if (!selectedPlan.value || submitting.value) return
  await createOrder(selectedPlan.value.price, 'subscription', selectedPlan.value.id)
}

async function createOrder(orderAmount: number, orderType: OrderType, planId?: number, options: CreateOrderOptions = {}) {
  submitting.value = true
  errorMessage.value = ''
  errorHintMessage.value = ''
  const requestType = normalizeVisibleMethod(options.paymentType || selectedMethod.value) || options.paymentType || selectedMethod.value
  try {
    const payload = buildCreateOrderPayload({
      amount: orderAmount,
      paymentType: requestType,
      orderType,
      planId,
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isMobile: isMobileDevice(),
      isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
      forceQRCode: !!(checkout.value.alipay_force_qrcode && normalizeVisibleMethod(requestType) === 'alipay'),
      mobilePrecreateDeepLink: checkout.value.alipay_mobile_precreate_deep_link === true,
    })
    if (options.openid) {
      payload.openid = options.openid
    }
    if (options.wechatResumeToken) {
      payload.wechat_resume_token = options.wechatResumeToken
    }

    const result = await paymentStore.createOrder(payload) as CreateOrderResult & { resume_token?: string }
    const openWindow = (url: string) => {
      const win = window.open(url, 'paymentPopup', getPaymentPopupFeatures())
      if (!win || win.closed) {
        window.location.href = url
      }
    }
    const visibleMethod = normalizeVisibleMethod(requestType) || requestType
    // When user clicks the dedicated Stripe button, leave method blank so the
    // landing page renders Stripe's full Payment Element (card/link/alipay/wxpay).
    const stripeMethod = visibleMethod === 'stripe'
      ? ''
      : visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay'
    const stripeRouteUrl = result.client_secret && visibleMethod !== 'airwallex'
      ? router.resolve({
        path: '/payment/stripe',
        query: {
          order_id: String(result.order_id),
          method: stripeMethod || undefined,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const airwallexRouteUrl = result.client_secret && result.intent_id
      ? router.resolve({
        path: '/payment/airwallex',
        query: {
          order_id: String(result.order_id),
          out_trade_no: result.out_trade_no || undefined,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const decision = decidePaymentLaunch(result, {
      visibleMethod,
      orderType,
      isMobile: isMobileDevice(),
      isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
      forceQRCode: !!(checkout.value.alipay_force_qrcode && visibleMethod === 'alipay'),
      mobilePrecreateDeepLink: checkout.value.alipay_mobile_precreate_deep_link === true,
      stripePopupUrl: stripeRouteUrl,
      stripeRouteUrl,
      airwallexRouteUrl,
    })

    if (decision.kind === 'wechat_oauth' && decision.oauth?.authorize_url) {
      window.location.href = buildWechatOAuthAuthorizeUrl(decision.oauth.authorize_url, {
        paymentType: visibleMethod,
        orderType,
        planId,
        orderAmount,
      })
      return
    }

    if (decision.kind === 'unhandled') {
      applyScenarioError({ reason: 'UNHANDLED_PAYMENT_SCENARIO' }, visibleMethod)
      return
    }

    paymentState.value = decision.paymentState
    paymentPhase.value = 'paying'
    persistRecoverySnapshot(decision.recovery)

    if (decision.kind === 'stripe_popup') {
      openWindow(decision.paymentState.payUrl)
      return
    }
    if (decision.kind === 'stripe_route') {
      window.location.href = decision.paymentState.payUrl
      return
    }
    if (decision.kind === 'airwallex_route') {
      window.location.href = decision.paymentState.payUrl
      return
    }
    if (decision.kind === 'wechat_jsapi' && decision.jsapi) {
      try {
        const jsapiResult = await invokeWechatJsapiPayment(decision.jsapi as Record<string, unknown>)
        const errMsg = String(jsapiResult.err_msg || '').toLowerCase()
        if (errMsg.includes('cancel')) {
          appStore.showInfo(t('payment.qr.cancelled'))
          resetPayment()
        } else if (errMsg && !errMsg.includes('ok')) {
          resetPayment()
          const fallbackApplied = await attemptMobileQrFallback(
            { reason: 'WECHAT_JSAPI_FAILED', message: errMsg },
            {
              orderAmount,
              orderType,
              planId,
              paymentType: visibleMethod,
              attempted: options.mobileQrFallbackAttempted === true,
            },
          )
          if (!fallbackApplied) {
            applyScenarioError({ reason: 'WECHAT_JSAPI_FAILED', message: errMsg }, visibleMethod)
          }
        } else {
          const resultState = { ...decision.paymentState }
          resetPayment()
          await redirectToPaymentResult(resultState)
        }
      } catch (err: unknown) {
        resetPayment()
        const fallbackApplied = await attemptMobileQrFallback(err, {
          orderAmount,
          orderType,
          planId,
          paymentType: visibleMethod,
          attempted: options.mobileQrFallbackAttempted === true,
        })
        if (!fallbackApplied) {
          throw err
        }
      }
      return
    }
    if (decision.kind === 'redirect_waiting' && decision.paymentState.payUrl) {
      if (isMobileDevice()) {
        window.location.href = decision.paymentState.payUrl
        return
      }
      openWindow(decision.paymentState.payUrl)
    }
  } catch (err: unknown) {
    const apiErr = err as Record<string, unknown>
    if (apiErr.reason === 'TOO_MANY_PENDING') {
      const metadata = apiErr.metadata as Record<string, unknown> | undefined
      errorMessage.value = t('payment.errors.tooManyPending', { max: metadata?.max || '' })
      errorHintMessage.value = ''
    } else if (apiErr.reason === 'CANCEL_RATE_LIMITED') {
      errorMessage.value = t('payment.errors.cancelRateLimited')
      errorHintMessage.value = ''
    } else if (await attemptMobileQrFallback(err, {
      orderAmount,
      orderType,
      planId,
      paymentType: requestType,
      attempted: options.mobileQrFallbackAttempted === true,
    })) {
      return
    } else {
      const handled = applyScenarioError(
        err,
        normalizeVisibleMethod(options.paymentType || selectedMethod.value) || selectedMethod.value,
      )
      if (!handled) {
        errorMessage.value = extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('payment.result.failed')))
        errorHintMessage.value = ''
      }
      if (handled) {
        return
      }
    }
    appStore.showError(buildPaymentErrorToastMessage(errorMessage.value, errorHintMessage.value))
  } finally {
    submitting.value = false
  }
}

interface MobileQrFallbackContext {
  orderAmount: number
  orderType: OrderType
  planId?: number
  paymentType: string
  attempted: boolean
}

function shouldFallbackToDesktopQr(err: unknown, paymentMethod: string, attempted: boolean): boolean {
  if (attempted || !isMobileDevice()) {
    return false
  }

  const normalizedMethod = normalizeVisibleMethod(paymentMethod) || paymentMethod
  const reason = typeof err === 'object' && err && 'reason' in err && typeof err.reason === 'string'
    ? err.reason
    : ''
  const message = err instanceof Error
    ? err.message
    : (typeof err === 'object' && err && 'message' in err && typeof err.message === 'string'
      ? err.message
      : '')
  const normalizedMessage = message.toLowerCase()

  if (normalizedMethod === 'wxpay') {
    return reason === 'WECHAT_H5_NOT_AUTHORIZED'
      || reason === 'WECHAT_PAYMENT_MP_NOT_CONFIGURED'
      || reason === 'WECHAT_JSAPI_FAILED'
      || reason === 'PAYMENT_GATEWAY_ERROR'
      || reason === 'UNHANDLED_PAYMENT_SCENARIO'
      || normalizedMessage.includes('weixinjsbridge is unavailable')
      || normalizedMessage.includes('wechat_jsapi_unavailable')
  }

  if (normalizedMethod === 'alipay') {
    return reason === 'PAYMENT_GATEWAY_ERROR' || reason === 'UNHANDLED_PAYMENT_SCENARIO'
  }

  return false
}

async function attemptMobileQrFallback(err: unknown, context: MobileQrFallbackContext): Promise<boolean> {
  if (!shouldFallbackToDesktopQr(err, context.paymentType, context.attempted)) {
    return false
  }

  try {
    const visibleMethod = normalizeVisibleMethod(context.paymentType) || context.paymentType
    const payload = buildCreateOrderPayload({
      amount: context.orderAmount,
      paymentType: visibleMethod,
      orderType: context.orderType,
      planId: context.planId,
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isMobile: false,
      isWechatBrowser: false,
    })
    const result = await paymentStore.createOrder(payload) as CreateOrderResult & { resume_token?: string }
    const stripeMethod = visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay'
    const stripeRouteUrl = result.client_secret
      ? router.resolve({
        path: '/payment/stripe',
        query: {
          order_id: String(result.order_id),
          method: stripeMethod,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const decision = decidePaymentLaunch(result, {
      visibleMethod,
      orderType: context.orderType,
      isMobile: false,
      isWechatBrowser: false,
      stripePopupUrl: stripeRouteUrl,
      stripeRouteUrl,
    })

    if (decision.kind !== 'qr_waiting' || !decision.paymentState.qrCode) {
      return false
    }

    errorMessage.value = ''
    errorHintMessage.value = ''
    paymentState.value = decision.paymentState
    paymentPhase.value = 'paying'
    persistRecoverySnapshot(decision.recovery)
    appStore.showWarning(t('payment.errors.mobilePaymentFallbackToQr'))
    return true
  } catch {
    return false
  }
}

function applyScenarioError(err: unknown, paymentMethod: string): boolean {
  const descriptor = describePaymentScenarioError(err, {
    paymentMethod,
    isMobile: isMobileDevice(),
    isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
  })
  if (!descriptor) {
    errorMessage.value = ''
    errorHintMessage.value = ''
    return false
  }
  errorMessage.value = t(descriptor.messageKey)
  errorHintMessage.value = descriptor.hintKey ? t(descriptor.hintKey) : ''
  appStore.showError(buildPaymentErrorToastMessage(errorMessage.value, errorHintMessage.value))
  return true
}

async function resumeWechatPaymentFromQuery() {
  const resume = parseWechatResumeRoute(route.query, checkout.value.plans, validAmount.value)
  if (!resume) {
    return
  }

  selectedMethod.value = resume.paymentType
  if (resume.orderType === 'balance' && resume.orderAmount > 0) {
    amount.value = resume.orderAmount
  }
  if (resume.orderType === 'subscription' && resume.planId) {
    selectedPlan.value = checkout.value.plans.find(plan => plan.id === resume.planId) ?? null
  }

  await router.replace({ path: route.path, query: stripWechatResumeQuery(route.query) })

  if (resume.wechatResumeToken) {
    await createOrder(0, resume.orderType, resume.planId, {
      wechatResumeToken: resume.wechatResumeToken,
      paymentType: resume.paymentType,
      isResume: true,
    })
    return
  }

  if (resume.orderAmount > 0 && resume.openid) {
    await createOrder(resume.orderAmount, resume.orderType, resume.planId, {
      openid: resume.openid,
      paymentType: resume.paymentType,
      isResume: true,
    })
  }
}

onMounted(async () => {
  try {
    const res = await paymentAPI.getCheckoutInfo()
    checkout.value = res.data
    if (enabledMethods.value.length) {
      const order: readonly string[] = METHOD_ORDER
      const sorted = [...enabledMethods.value].sort((a, b) => {
        const ai = order.indexOf(a)
        const bi = order.indexOf(b)
        return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi)
      })
      selectedMethod.value = sorted[0]
    }
    if (typeof window !== 'undefined') {
      if (hasWechatResumeQuery(route.query)) {
        removeRecoverySnapshot()
      }
      const routeResumeToken = typeof route.query.resume_token === 'string'
        ? route.query.resume_token
        : typeof route.query.wechat_resume_token === 'string'
          ? route.query.wechat_resume_token
          : undefined
      const restored = readPaymentRecoverySnapshot(
        window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY),
        { resumeToken: routeResumeToken },
      )
      if (restored) {
        if (restored.paymentMode === 'manual') {
          const { data } = await paymentAPI.getCollectionQR(restored.orderId)
          restored.qrCode = data.qr_code
        }
        paymentState.value = restored
        paymentPhase.value = 'paying'
        const restoredMethod = normalizeVisibleMethod(restored.paymentType)
          || (visibleMethods.value[restored.paymentType] ? restored.paymentType : '')
        if (restoredMethod) {
          selectedMethod.value = restoredMethod
        }
      } else {
        removeRecoverySnapshot()
      }
    }
    await resumeWechatPaymentFromQuery()
    // balance_disabled → the tabs watcher above moves activeTab to the subscription tab (when enabled).
    // Handle renewal navigation: ?tab=subscription&group=123 (ignored when subscriptions are disabled)
    if (route.query.tab === 'subscription' && subscriptionEnabled.value) {
      activeTab.value = 'subscription'
      if (route.query.group) {
        const groupId = Number(route.query.group)
        const groupPlans = checkout.value.plans.filter(p => p.group_id === groupId)
        if (groupPlans.length === 1) {
          selectedPlan.value = groupPlans[0]
        } else if (groupPlans.length > 1) {
          renewGroupId.value = groupId
          showRenewalModal.value = true
        }
      }
    }
  } catch (err: unknown) { appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))) }
  finally { loading.value = false }
  // Fetch active subscriptions (uses cache, non-blocking); skipped when the subscription feature is off
  if (subscriptionEnabled.value) {
    subscriptionStore.fetchActiveSubscriptions().catch(() => {})
  }
})
</script>

<style scoped>
@font-face {
  font-family: 'Gangl Contact Number';
  src: url('/fonts/manrope-latin.woff2') format('woff2');
  font-style: normal;
  font-weight: 200 800;
  font-display: swap;
}
.billing-workspace { background: #f0f4fa; }
.dark .billing-workspace { background: #09111f; }
.billing-workspace :deep(.workspace-backdrop) { opacity: .22; }
.billing-page {
  --billing-ink: #1b2d48;
  --billing-muted: #60728a;
  --billing-accent: #315f9f;
  --billing-on-accent: #fff;
  --billing-credit: #315f9f;
  --billing-border: #d3ddea;
  --billing-surface: #fff;
  --billing-card: #f8fafd;
  --billing-card-foot: #f0f4fa;
  --billing-custom: #f8fafd;
  --billing-selected: #eaf2ff;
  --billing-hover: #f0f5fe;
  --billing-benefit: #855c21;
  --billing-receipt: #edf3fb;
  --billing-tint: #eaf2ff;
  max-width: 1280px;
  color: var(--billing-ink);
  padding: 8px 0 24px;
}
.dark .billing-page {
  --billing-ink: #eef3fc;
  --billing-muted: #9bacc3;
  --billing-accent: #a9c8f6;
  --billing-on-accent: #12233b;
  --billing-credit: #c3d9fa;
  --billing-border: #2b3c53;
  --billing-surface: #0e192b;
  --billing-card: #132139;
  --billing-card-foot: #101c30;
  --billing-custom: #0e192b;
  --billing-selected: #203956;
  --billing-hover: #192c46;
  --billing-benefit: #dfc39a;
  --billing-receipt: #111f34;
  --billing-tint: #203956;
}
.dark .billing-workspace.manual-payment-workspace {
  background: radial-gradient(ellipse at top, #131e30, transparent 64%), #0d1118;
}
.manual-payment-workspace :deep(.workspace-backdrop) { visibility: hidden; }
.billing-page-compact { max-width: 56rem; }
.billing-page-manual { max-width: 960px; container-type: inline-size; align-content: center; min-height: 80vh; }
.billing-heading { display: flex; align-items: center; justify-content: space-between; gap: 24px; margin-bottom: 30px; }
.billing-heading h2 { font-size: 32px; font-weight: 600; line-height: 1.3; letter-spacing: -.035em; }
.billing-heading p { margin-top: 10px; color: var(--billing-muted); font-size: 14px; line-height: 1.7; }
.billing-heading-actions { display: flex; align-items: center; gap: 28px; flex-shrink: 0; }
.billing-orders-link { display: inline-flex; align-items: center; gap: 7px; padding: 11px 14px; border: 1px solid var(--billing-border); border-radius: 10px; color: var(--billing-muted); font-size: 12px; transition: border-color .2s, color .2s; }
.billing-orders-link:hover { border-color: var(--billing-accent); color: var(--billing-ink); }
.billing-balance { text-align: right; }
.billing-balance .billing-caption { margin: 0 0 2px; font-size: 11px; }
.billing-balance > p:last-child { display: flex; align-items: baseline; justify-content: flex-end; gap: 3px; margin: 0; color: var(--billing-ink); font-size: 25px; font-weight: 500; line-height: 1.3; font-variant-numeric: tabular-nums; }
.billing-balance span { font-size: 16px; }
.billing-balance small { margin-left: 4px; color: var(--billing-muted); font-size: 10px; font-weight: 400; }
.billing-toolbar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 16px; padding-bottom: 18px; }
.billing-tabs { display: inline-flex; padding: 4px; gap: 4px; border: 1px solid var(--billing-border); border-radius: 12px; background: var(--billing-surface); }
.billing-tabs button { display: inline-flex; align-items: center; justify-content: center; gap: 8px; padding: 8px 20px; border-radius: 8px; color: var(--billing-muted); font-size: 13px; transition: color .2s, background .2s; }
.billing-tabs button:hover { color: var(--billing-ink); }
.billing-tabs button.is-active { background: var(--billing-selected); color: var(--billing-ink); }
.billing-account { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; min-width: 0; margin-left: auto; color: var(--billing-muted); font-size: 12px; }
.billing-account > svg { flex-shrink: 0; }
.billing-account strong { color: var(--billing-ink); font-weight: 500; overflow-wrap: anywhere; }
.billing-recharge-grid { display: grid; grid-template-columns: minmax(0, 1fr) 340px; border: 1px solid var(--billing-border); border-radius: 22px; background: var(--billing-surface); box-shadow: 0 16px 60px -40px #02081770; }
.billing-amount-panel { min-width: 0; padding: 30px; }
.billing-checkout { min-width: 0; padding: 28px; border-left: 1px solid var(--billing-border); border-radius: 0 21px 21px 0; background: var(--billing-receipt); }
.billing-receipt { position: sticky; top: 88px; }
.billing-section-heading { display: flex; align-items: center; justify-content: space-between; gap: 12px; color: var(--billing-muted); }
.billing-section-heading h3 { font-size: 13px; font-weight: 500; }
.billing-section-heading > svg { opacity: .7; }
.billing-credit-summary { margin-top: 32px; padding-bottom: 26px; border-bottom: 1px dashed var(--billing-border); font-variant-numeric: tabular-nums; }
.billing-credit-summary > span { color: var(--billing-muted); font-size: 12px; }
.billing-credit-summary strong { display: flex; flex-wrap: wrap; align-items: baseline; gap: 7px; margin: 7px 0 8px; color: var(--billing-ink); font-size: clamp(32px, 3vw, 42px); font-weight: 500; line-height: 1.25; letter-spacing: -.04em; overflow-wrap: anywhere; }
.billing-credit-summary small { color: var(--billing-muted); font-size: 12px; font-weight: 400; letter-spacing: 0; }
.billing-credit-summary p { color: var(--billing-muted); font-size: 11px; line-height: 1.9; }
.billing-credit-summary.is-empty strong { color: var(--billing-muted); }
.billing-breakdown { padding: 23px 0 0; font-variant-numeric: tabular-nums; }
.billing-breakdown .flex.justify-between { gap: 12px; font-size: 12px; line-height: 1.8; }
.billing-breakdown .flex.justify-between > span:first-child { color: var(--billing-muted); }
.billing-breakdown .flex.justify-between > span:last-child { color: var(--billing-ink); text-align: right; }
.billing-breakdown .flex.justify-between > span.billing-benefit-value { color: var(--billing-benefit); font-weight: 500; }
.billing-methods { margin-top: 28px; }
.billing-methods :deep(.payment-method-selector > p) { color: var(--billing-muted); font-size: 12px; margin-bottom: 12px; font-weight: 400; }
.billing-methods :deep([data-testid='payment-method-grid']) { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.billing-methods :deep(.payment-method-option) { min-height: 54px; padding: 12px 10px; border-radius: 10px; background: var(--billing-card); border-color: var(--billing-border); color: var(--billing-ink); box-shadow: none; }
.billing-methods :deep(.payment-method-option[aria-pressed='true']) { border-color: var(--billing-accent); background: var(--billing-selected); }
.billing-methods :deep(.payment-method-option:not(:disabled):hover) { border-color: var(--billing-accent); }
.billing-methods :deep([data-testid='payment-method-label']) { font-size: 12px; font-weight: 500; }
.billing-methods :deep(.payment-method-option img) { width: 21px; height: 21px; }
.billing-methods :deep(.payment-method-option > span:last-child) { justify-content: flex-start; gap: 7px; }
.billing-total { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 10px; margin-top: 28px; padding-top: 20px; border-top: 1px dashed var(--billing-border); }
.billing-total > span { color: var(--billing-muted); font-size: 12px; }
.billing-total strong { font-size: 24px; font-weight: 600; line-height: 1.4; font-variant-numeric: tabular-nums; }
.billing-total small { margin-left: 6px; color: var(--billing-muted); font-size: 10px; font-weight: 400; }
.billing-pay-button { display: block; width: 100%; margin-top: 20px; padding: 15px 14px; border: 1px solid transparent; border-radius: 11px; background: var(--billing-accent); color: var(--billing-on-accent); font-size: 14px; font-weight: 600; transition: filter .2s, box-shadow .2s; }
.billing-pay-button > span { display: flex; align-items: center; justify-content: center; gap: 12px; }
.billing-pay-button svg { transition: transform .2s; }
.billing-pay-button:not(:disabled):hover { filter: brightness(1.06); box-shadow: 0 4px 20px -8px var(--billing-accent); }
.billing-pay-button:not(:disabled):hover svg { transform: translateX(4px); }
.billing-pay-button:disabled { background: var(--billing-card); border-color: var(--billing-border); color: var(--billing-muted); cursor: not-allowed; }
.billing-receipt-note { display: flex; align-items: flex-start; gap: 7px; margin-top: 14px; color: var(--billing-muted); font-size: 11px; line-height: 1.8; }
.billing-receipt-note svg { flex-shrink: 0; margin-top: 2px; width: 13px; height: 13px; }
.billing-plan-panel { container-type: inline-size; }
.billing-plans-heading { display: flex; align-items: baseline; justify-content: space-between; flex-wrap: wrap; gap: 8px 16px; margin-bottom: 22px; }
.billing-plans-heading h3 { font-size: 19px; font-weight: 600; letter-spacing: -.02em; }
.billing-plans-heading > span { color: var(--billing-muted); font-size: 12px; }
.billing-plan-options { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.billing-plan-summary p + p { margin-top: 10px; }
.billing-selected-plan-details { margin-top: 22px; }
.billing-selected-plan-details h4 { margin-bottom: 12px; font-size: 13px; font-weight: 500; }
.billing-subscription-grid { align-items: start; gap: 20px; border: 0; border-radius: 0; background: transparent; box-shadow: none; }
.billing-subscription-grid > .billing-plan-panel { border: 1px solid var(--billing-border); border-radius: 18px; background: var(--billing-surface); padding: 26px; }
.billing-subscription-grid > .billing-checkout { position: sticky; top: 88px; border: 1px solid var(--billing-border); border-radius: 18px; padding: 24px; }
.billing-subscription-grid .billing-receipt { position: static; }
.billing-subscription-grid .billing-credit-summary { margin-top: 18px; padding-bottom: 16px; }
.billing-subscription-grid .billing-credit-summary strong { font-size: 36px; }
.billing-subscription-grid .billing-plan-summary p + p { margin-top: 5px; }
.billing-subscription-grid .billing-selected-plan-details { margin-top: 16px; }
.billing-subscription-grid .billing-selected-plan-details h4 { margin-bottom: 10px; }
.billing-subscription-grid .billing-selected-plan-details :deep(.plan-entitlements) { gap: 10px; }
.billing-subscription-grid .billing-selected-plan-details :deep(.plan-facts) { gap: 8px 16px; }
.billing-subscription-grid .billing-selected-plan-details :deep(.plan-feature-list) { gap: 5px; }
.billing-subscription-grid .billing-breakdown { padding-top: 16px; }
.billing-subscription-grid .billing-methods { margin-top: 18px; }
.billing-subscription-grid .billing-total { margin-top: 18px; padding-top: 16px; }
.billing-subscription-grid .billing-pay-button { margin-top: 14px; }
.billing-subscription-grid .billing-receipt-note { margin-top: 10px; }
.billing-active-subscriptions { margin-top: 26px; }
@container (max-width: 580px) {
  .billing-plan-options { grid-template-columns: minmax(0, 1fr); }
}
.billing-purchase-notes {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(250px, 27%);
  margin-top: 28px;
  padding: 26px 0;
}
.billing-invoice { display: flex; flex-direction: column; align-items: flex-start; gap: 12px; min-width: 0; }
.billing-purchase-notes details + .billing-invoice { border-inline-start: 1px solid var(--billing-border); padding-inline-start: 18px; }
.billing-invoice:only-child { grid-column: 1 / -1; }
.billing-invoice-intro { display: grid; grid-template-columns: 20px minmax(0, 1fr); gap: 12px; }
.billing-invoice-intro > svg { flex-shrink: 0; margin-top: 3px; color: var(--billing-accent); }
.billing-invoice h3 { color: var(--billing-ink); font-size: 13px; line-height: 1.7; font-weight: 500; }
.billing-invoice p { margin-top: 5px; color: var(--billing-muted); font-size: 12px; line-height: 1.9; }
.billing-invoice-contact { display: flex; align-items: center; gap: 12px; min-width: 0; font-size: 16px; }
.billing-contact-icon { width: 20px; height: 21px; flex-shrink: 0; color: #82b1de; }
.billing-invoice-contact strong { color: var(--billing-ink); font-family: 'Gangl Contact Number', var(--experience-ui-font, sans-serif); font-size: inherit; font-weight: 600; line-height: 1.4; font-variant-numeric: tabular-nums; letter-spacing: .02em; user-select: all; }
.billing-purchase-notes details { min-width: 0; padding-inline-end: 16px; }
.billing-purchase-notes summary { display: flex; align-items: center; justify-content: space-between; gap: 12px; cursor: pointer; list-style: none; color: var(--billing-ink); font-size: 13px; font-weight: 500; }
.billing-purchase-notes summary::-webkit-details-marker { display: none; }
.billing-purchase-notes summary > svg { flex-shrink: 0; color: var(--billing-muted); transition: transform .2s; }
.billing-purchase-notes details[open] summary > svg { transform: rotate(180deg); }
.billing-purchase-notes ul { display: grid; gap: 8px; padding: 12px 0 0 15px; list-style: disc; color: var(--billing-muted); font-size: 12px; line-height: 1.8; }
.billing-page > .card { margin-top: 24px; }
.billing-page :is(button, a, summary):focus-visible { outline: 2px solid var(--billing-accent); outline-offset: 4px; }
@media (max-width: 1339px) {
  .billing-recharge-grid { grid-template-columns: minmax(0, 1fr); }
  .billing-checkout { border-left: none; border-top: 1px solid var(--billing-border); border-radius: 0 0 21px 21px; }
  .billing-receipt { position: static; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); column-gap: 32px; }
  .billing-section-heading, .billing-credit-summary, .billing-breakdown { grid-column: 1; }
  .billing-section-heading { align-self: start; }
  .billing-credit-summary { margin-top: 16px; border-bottom: none; padding-bottom: 0; }
  .billing-breakdown { padding-top: 14px; }
  .billing-methods { grid-column: 2; grid-row: 1 / 3; margin-top: 0; }
  .billing-total { grid-column: 2; grid-row: 3; margin-top: 12px; }
  .billing-pay-button { grid-column: 2; grid-row: 4; }
  .billing-receipt-note { grid-column: 2; grid-row: 5; }
  .billing-subscription-grid .billing-receipt { display: flex; flex-direction: column; }
  .billing-subscription-grid > .billing-checkout { position: static; }
}
@media (max-width: 767px) {
  .billing-page { padding-top: 12px; }
  .billing-heading { align-items: flex-start; flex-direction: column; gap: 20px; margin-bottom: 22px; }
  .billing-heading h2 { font-size: 28px; }
  .billing-heading p { font-size: 13px; margin-top: 8px; }
  .billing-heading-actions { width: 100%; justify-content: space-between; }
  .billing-balance { text-align: left; }
  .billing-balance > p:last-child { justify-content: flex-start; }
  .billing-account { font-size: 11px; }
  .billing-recharge-grid { border-radius: 18px; }
  .billing-amount-panel { padding: 22px 18px; }
  .billing-checkout { padding: 24px 20px; border-radius: 0 0 17px 17px; }
  .billing-receipt { display: block; }
  .billing-credit-summary { margin-top: 24px; padding-bottom: 24px; border-bottom: 1px dashed var(--billing-border); }
  .billing-breakdown { padding-top: 20px; }
  .billing-methods { margin-top: 24px; }
  .billing-total { margin-top: 24px; }
  .billing-purchase-notes { grid-template-columns: minmax(0, 1fr); margin-top: 24px; padding: 20px 0; }
  .billing-purchase-notes details { padding-inline-end: 0; }
  .billing-purchase-notes details + .billing-invoice { margin-top: 18px; border-inline-start: 0; border-top: 1px solid var(--billing-border); padding: 18px 0 0; }
  .billing-subscription-grid { gap: 16px; }
  .billing-subscription-grid > .billing-plan-panel, .billing-subscription-grid > .billing-checkout { padding: 20px 16px; }
}
@media (max-width: 380px) {
  .billing-invoice-contact { gap: 10px; font-size: 17px; }
}
@media (prefers-reduced-motion: reduce) {
  .billing-page *, .billing-page :deep(.amount-option), .billing-page :deep(.amount-arrow) { transition: none; }
}
</style>
