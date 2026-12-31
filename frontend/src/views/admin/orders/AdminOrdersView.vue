<template>
  <AppLayout>
    <div class="space-y-4">
      <!-- Filters -->
      <div class="card p-4">
        <div class="flex flex-wrap items-center gap-3">
          <div class="flex-1 sm:max-w-64">
            <input v-model="orderSearch" type="text" :placeholder="t('payment.admin.searchOrders')" class="input" @input="debounceLoadOrders" />
          </div>
          <Select v-model="orderFilters.status" :options="statusFilterOptions" class="w-36" @change="reloadOrders" />
          <Select v-model="orderFilters.payment_type" :options="paymentTypeFilterOptions" class="w-40" @change="reloadOrders" />
          <Select v-model="orderFilters.order_type" :options="orderTypeFilterOptions" class="w-36" @change="reloadOrders" />
          <div class="flex flex-1 flex-wrap items-center justify-end gap-2">
            <button @click="loadOrders" :disabled="ordersLoading" class="btn btn-secondary" :title="t('common.refresh')">
              <Icon name="refresh" size="md" :class="ordersLoading ? 'animate-spin' : ''" />
            </button>
          </div>
        </div>
      </div>

      <!-- Table -->
      <ListLoadError v-if="ordersError" list="orders" :failure="ordersError" @retry="loadOrders" />
      <OrderTable v-else :orders="orders" :loading="ordersLoading" show-user>
        <template #actions="{ row }">
          <div class="flex items-center gap-1">
            <button @click="showOrderDetail(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-gray-600 hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-600">
              <Icon name="eye" size="sm" />
              {{ t('common.view') }}
            </button>
            <button v-if="row.manual_payment && !row.paid_at && ['PENDING', 'EXPIRED', 'CANCELLED'].includes(row.status)" class="btn btn-primary btn-sm" @click="openManualReceipt(row)">{{ t('manualPayment.confirmReceipt') }}</button>
            <button v-if="row.status === 'PENDING'" @click="handleCancelOrder(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-yellow-600 hover:bg-yellow-50 dark:text-yellow-400 dark:hover:bg-yellow-900/20">
              <Icon name="x" size="sm" />
              {{ t('payment.orders.cancel') }}
            </button>
            <button v-if="row.needs_offer_review || row.status === 'FAILED' || (row.manual_payment && ['PAID', 'RECHARGING'].includes(row.status))" @click="handleRetryOrder(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-blue-600 hover:bg-blue-50 dark:text-blue-400 dark:hover:bg-blue-900/20">
              <Icon name="refresh" size="sm" />
              {{ t(row.needs_offer_review ? 'payment.offer.review' : 'payment.admin.retry') }}
            </button>
            <template v-if="row.status === 'REFUND_REQUESTED'">
              <span v-if="row.refund_amount" class="rounded-full bg-purple-100 px-1.5 py-0.5 text-xs font-medium text-purple-700 dark:bg-purple-900/30 dark:text-purple-300">{{ creditedAmountSymbol }}{{ row.refund_amount.toFixed(2) }}</span>
              <button v-if="row.manual_payment && row.order_type === 'subscription'" class="btn btn-secondary btn-sm" @click="resolveTarget = row; resolveAction = 'offline'; receipt = ''">{{ t('referrals.offline') }}</button>
              <button v-else @click="openRefundDialog(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-purple-600 hover:bg-purple-50 dark:text-purple-400 dark:hover:bg-purple-900/20">
                <Icon name="check" size="sm" />
                {{ t('payment.admin.approveRefund') }}
              </button>
            </template>
            <button v-else-if="row.status === 'REFUND_FAILED'" @click="openRefundDialog(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-purple-600 hover:bg-purple-50 dark:text-purple-400 dark:hover:bg-purple-900/20">
              <Icon name="refresh" size="sm" />
              {{ t('payment.admin.retryRefund') }}
            </button>
            <button v-else-if="row.status === 'REFUND_PENDING'" :disabled="refundQueryingIds.has(row.id)" @click="handleQueryRefund(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-orange-600 hover:bg-orange-50 disabled:opacity-60 dark:text-orange-400 dark:hover:bg-orange-900/20">
              <Icon name="refresh" size="sm" :class="refundQueryingIds.has(row.id) ? 'animate-spin' : ''" />
              {{ t('payment.admin.queryRefundStatus') }}
            </button>
            <button v-else-if="!row.manual_payment && (row.status === 'COMPLETED' || row.status === 'PARTIALLY_REFUNDED')" @click="openRefundDialog(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-red-600 hover:bg-red-50 dark:text-red-400 dark:hover:bg-red-900/20">
              <Icon name="dollar" size="sm" />
              {{ t('payment.admin.refund') }}
            </button>
            <button v-if="row.order_type === 'subscription' && ['REFUND_REQUESTED', 'REFUND_FAILED'].includes(row.status)" class="btn btn-secondary btn-sm" @click="resolveTarget = row; resolveAction = 'reject'; receipt = ''">{{ t('referrals.reject') }}</button>
          </div>
        </template>
      </OrderTable>
      <Pagination v-if="orderPagination.total > 0" :page="orderPagination.page" :total="orderPagination.total" :page-size="orderPagination.page_size" @update:page="handleOrderPageChange" @update:pageSize="handleOrderPageSizeChange" />
    </div>

    <!-- Order Detail Dialog -->
    <BaseDialog :show="showDetailDialog" :title="t('payment.admin.orderDetail')" width="wide" @close="showDetailDialog = false">
      <div v-if="selectedOrder" class="space-y-4">
        <div class="grid grid-cols-2 gap-4">
          <OrderBuyer :order="selectedOrder" show-label class="col-span-2" />
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.orders.orderId') }}</p><p class="font-mono text-sm font-medium text-gray-900 dark:text-white">#{{ selectedOrder.id }}</p></div>
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.orders.orderNo') }}</p><p class="text-sm font-medium text-gray-900 dark:text-white">{{ selectedOrder.out_trade_no }}</p></div>
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.orders.status') }}</p><OrderStatusBadge :status="selectedOrder.status" /></div>
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.orders.amount') }}</p><p class="text-sm font-medium text-gray-900 dark:text-white">{{ creditedAmountSymbol }}{{ selectedOrder.amount.toFixed(2) }}</p></div>
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.orders.payAmount') }}</p><p class="text-sm font-medium text-gray-900 dark:text-white">{{ paymentAmountSymbol(selectedOrder) }}{{ selectedOrder.pay_amount.toFixed(2) }}</p></div>
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.orders.paymentMethod') }}</p><p class="text-sm text-gray-700 dark:text-gray-300">{{ t('payment.methods.' + selectedOrder.payment_type, selectedOrder.payment_type) }}</p></div>
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.feeRate') }}</p><p class="text-sm text-gray-700 dark:text-gray-300">{{ selectedOrder.fee_rate }}%</p></div>
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.orders.createdAt') }}</p><p class="text-sm text-gray-700 dark:text-gray-300">{{ formatDateTime(selectedOrder.created_at) }}</p></div>
          <div><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.expiresAt') }}</p><p class="text-sm text-gray-700 dark:text-gray-300">{{ formatDateTime(selectedOrder.expires_at) }}</p></div>
          <div v-if="selectedOrder.order_offer" class="col-span-2 space-y-1 text-sm">
            <p>{{ t('payment.offer.discount') }} · {{ selectedOrder.order_offer.standard_rate }}× → {{ selectedOrder.order_offer.rate }}×</p>
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ formatDateTime(selectedOrder.order_offer.starts_at) }} – {{ formatDateTime(selectedOrder.order_offer.ends_at) }}</p>
            <p v-if="selectedOrder.order_offer.verified === false">{{ t('payment.offer.standard') }}</p>
          </div>
          <div v-if="selectedOrder.paid_at"><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.paidAt') }}</p><p class="text-sm text-gray-700 dark:text-gray-300">{{ formatDateTime(selectedOrder.paid_at) }}</p></div>
          <div v-if="selectedOrder.refund_amount"><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.refundAmount') }}</p><p class="text-sm font-medium text-red-600 dark:text-red-400">{{ creditedAmountSymbol }}{{ selectedOrder.refund_amount.toFixed(2) }}</p></div>
          <div v-if="selectedOrder.refund_reason" class="col-span-2"><p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.refundReason') }}</p><p class="text-sm text-gray-700 dark:text-gray-300">{{ selectedOrder.refund_reason }}</p></div>
          <!-- Refund request info -->
          <div v-if="selectedOrder.refund_requested_at" class="col-span-2 border-t border-gray-200 pt-3 dark:border-dark-600">
            <p class="mb-2 text-xs font-medium text-purple-600 dark:text-purple-400">{{ t('payment.admin.refundRequestInfo') }}</p>
            <div class="grid grid-cols-2 gap-4">
              <div>
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.refundRequestedAt') }}</p>
                <p class="text-sm text-gray-700 dark:text-gray-300">{{ formatDateTime(selectedOrder.refund_requested_at) }}</p>
              </div>
              <div>
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.refundRequestedBy') }}</p>
                <p class="text-sm text-gray-700 dark:text-gray-300">#{{ selectedOrder.refund_requested_by }}</p>
              </div>
              <div class="col-span-2">
                <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.refundRequestReason') }}</p>
                <p class="text-sm text-gray-700 dark:text-gray-300">{{ selectedOrder.refund_request_reason }}</p>
              </div>
            </div>
          </div>
        </div>
        <!-- Audit Logs -->
        <div v-if="orderAuditLogs.length > 0" class="border-t border-gray-200 pt-4 dark:border-dark-600">
          <p class="mb-2 text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('payment.admin.auditLogs') }}</p>
          <div class="max-h-48 space-y-2 overflow-y-auto">
            <div v-for="log in orderAuditLogs" :key="log.id" class="rounded-lg border border-gray-100 bg-gray-50 p-2.5 dark:border-dark-600 dark:bg-dark-800">
              <div class="flex items-center justify-between">
                <span class="text-xs font-medium text-gray-700 dark:text-gray-300">{{ log.action }}</span>
                <span class="text-xs text-gray-400">{{ formatDateTime(log.created_at) }}</span>
              </div>
              <div v-if="log.detail" class="mt-1 break-all text-xs text-gray-500 dark:text-gray-400">{{ log.detail }}</div>
              <div v-if="log.operator" class="mt-1 text-xs text-gray-400">{{ t('payment.admin.operator') }}: {{ log.operator }}</div>
            </div>
          </div>
        </div>
      </div>
    </BaseDialog>

    <BaseDialog :show="!!resolveTarget" :title="t('referrals.' + resolveAction)" @close="resolveTarget = null">
      <p class="mb-4 text-sm dark:text-gray-200">#{{ resolveTarget?.id }} · {{ t(resolveAction === 'offline' ? 'referrals.receipt' : 'referrals.rejectConfirm') }}</p>
      <input v-if="resolveAction === 'offline'" v-model.trim="receipt" class="input" maxlength="128" :aria-label="t('referrals.receipt')" />
      <template #footer>
        <button class="btn btn-secondary" @click="resolveTarget = null">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" :disabled="refundSubmitting || (resolveAction === 'offline' && receipt.length < 6)" @click="resolveRefund">{{ t('referrals.' + resolveAction) }}</button>
      </template>
    </BaseDialog>

    <BaseDialog :show="!!reviewOrder" :title="t('payment.offer.review')" @close="reviewOrder = null">
      <div v-if="reviewOrder" class="space-y-4 text-sm">
        <p class="font-mono">{{ reviewOrder.out_trade_no }} · {{ paymentAmountSymbol(reviewOrder) }}{{ reviewOrder.pay_amount.toFixed(2) }}</p>
        <p>{{ t('payment.offer.reviewHelp', { end: formatDateTime(reviewOrder.expires_at) }) }}</p>
        <div class="flex flex-wrap gap-3">
          <button class="btn btn-primary" :disabled="reviewing" @click="handleRetryOrder(reviewOrder, true)">{{ t('payment.offer.onTime', { rate: reviewOrder.order_offer?.rate }) }}</button>
          <button class="btn btn-secondary" :disabled="reviewing" @click="handleRetryOrder(reviewOrder, false)">{{ t('payment.offer.late') }}</button>
        </div>
      </div>
    </BaseDialog>
    <BaseDialog :show="!!manualOrder" :title="t('manualPayment.confirmTitle')" @close="manualOrder = null">
      <form v-if="manualOrder" class="space-y-4" @submit.prevent="confirmManualReceipt">
        <p class="text-sm text-gray-500 dark:text-gray-300">{{ t('manualPayment.confirmHelp') }}</p>
        <OrderBuyer :order="manualOrder" show-label />
        <p class="font-mono text-sm">{{ manualOrder.out_trade_no }} · {{ paymentAmountSymbol(manualOrder) }}{{ manualOrder.pay_amount.toFixed(2) }}</p>
        <label class="block"><span class="input-label">{{ t('manualPayment.tradeNo') }}</span><input v-model="manualTradeNo" class="input" required minlength="6" maxlength="128" autocomplete="off" /></label>
        <label class="block"><span class="input-label">{{ t('manualPayment.receivedAmount') }}</span><input v-model.number="manualAmount" class="input" type="number" min="0.01" step="0.01" required /></label>
        <button class="btn btn-primary w-full" type="submit" :disabled="manualConfirming">{{ t('manualPayment.confirmAction') }}</button>
      </form>
    </BaseDialog>
    <AdminRefundDialog :show="showRefundDialog" :order="selectedOrder" :submitting="refundSubmitting" :require-force="refundRequireForce" :warning="refundWarning" @confirm="handleRefund" @cancel="closeRefundDialog" />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import ListLoadError from '@/components/admin/ListLoadError.vue'
import { listFailure } from '@/api/admin/listRead'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminPaymentAPI } from '@/api/admin/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatOrderDateTime } from '@/components/payment/orderUtils'
import type { PaymentOrder } from '@/types/payment'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import AdminRefundDialog from '@/components/admin/payment/AdminRefundDialog.vue'
import OrderBuyer from '@/components/payment/OrderBuyer.vue'
import OrderStatusBadge from '@/components/payment/OrderStatusBadge.vue'
import OrderTable from '@/components/payment/OrderTable.vue'
import { currencySymbol } from '@/components/payment/currency'

interface AuditLog {
  id: number
  action: string
  detail: string | null
  operator: string | null
  created_at: string
}

const { t } = useI18n()
const appStore = useAppStore()

const ordersLoading = ref(false)
const ordersError = ref<ReturnType<typeof listFailure> | null>(null)
const orders = ref<PaymentOrder[]>([])
const orderSearch = ref('')
const orderFilters = reactive({ status: '', payment_type: '', order_type: '' })
const orderPagination = reactive({ page: 1, page_size: 20, total: 0 })
const selectedOrder = ref<PaymentOrder | null>(null)
const showDetailDialog = ref(false)
const showRefundDialog = ref(false)
const refundSubmitting = ref(false)
const resolveTarget = ref<PaymentOrder | null>(null)
const resolveAction = ref<'offline' | 'reject'>('reject')
const receipt = ref('')

async function resolveRefund() {
  if (!resolveTarget.value || refundSubmitting.value) return
  refundSubmitting.value = true
  try {
    await adminPaymentAPI.resolvePackRefund(resolveTarget.value.id, resolveAction.value, receipt.value)
    resolveTarget.value = null
    appStore.showSuccess(t('common.success'))
    await loadOrders()
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally { refundSubmitting.value = false }
}
const refundRequireForce = ref(false)
const refundWarning = ref('')
const refundQueryingIds = ref(new Set<number>())
const orderAuditLogs = ref<AuditLog[]>([])
const creditedAmountSymbol = currencySymbol('USD')

function paymentAmountSymbol(order: PaymentOrder | null | undefined): string {
  return currencySymbol(order?.currency)
}

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let currentRead: AbortController | undefined
let disposed = false

function cancelRead() {
  if (debounceTimer !== null) clearTimeout(debounceTimer)
  debounceTimer = null
  currentRead?.abort()
}

onUnmounted(() => {
  disposed = true
  cancelRead()
})

function debounceLoadOrders() {
  cancelRead()
  orderPagination.page = 1
  ordersLoading.value = true
  debounceTimer = setTimeout(loadOrders, 300)
}

function reloadOrders() {
  orderPagination.page = 1
  return loadOrders()
}

async function loadOrders(): Promise<void> {
  if (disposed) return
  cancelRead()
  const controller = new AbortController()
  currentRead = controller
  ordersError.value = null
  ordersLoading.value = true
  try {
    const res = await adminPaymentAPI.getOrders({
      page: orderPagination.page, page_size: orderPagination.page_size,
      keyword: orderSearch.value || undefined, status: orderFilters.status || undefined,
      payment_type: orderFilters.payment_type || undefined, order_type: orderFilters.order_type || undefined,
    }, controller.signal)
    if (controller.signal.aborted) return
    const lastPage = Math.max(1, Math.ceil(res.data.total / orderPagination.page_size))
    if (orderPagination.page > lastPage) {
      orderPagination.page = lastPage
      return loadOrders()
    }
    orders.value = res.data.items || []
    orderPagination.total = res.data.total || 0
  } catch (err: unknown) {
    if (controller.signal.aborted) return
    ordersError.value = listFailure(err)
    orderPagination.total = 0
  } finally {
    if (!controller.signal.aborted) ordersLoading.value = false
  }
}

function handleOrderPageChange(page: number) { orderPagination.page = page; loadOrders() }
function handleOrderPageSizeChange(size: number) { orderPagination.page_size = size; orderPagination.page = 1; loadOrders() }

const statusFilterOptions = computed(() => [
  { value: '', label: t('payment.admin.allStatuses') },
  { value: 'PENDING', label: t('payment.status.pending') },
  { value: 'PAID', label: t('payment.status.paid') },
  { value: 'COMPLETED', label: t('payment.status.completed') },
  { value: 'EXPIRED', label: t('payment.status.expired') },
  { value: 'CANCELLED', label: t('payment.status.cancelled') },
  { value: 'FAILED', label: t('payment.status.failed') },
  { value: 'REFUNDED', label: t('payment.status.refunded') },
  { value: 'REFUND_REQUESTED', label: t('payment.status.refund_requested') },
  { value: 'REFUND_PENDING', label: t('payment.status.refund_pending') },
  { value: 'REFUND_FAILED', label: t('payment.status.refund_failed') },
])

const paymentTypeFilterOptions = computed(() => [
  { value: '', label: t('payment.admin.allPaymentTypes') },
  { value: 'alipay', label: t('payment.methods.alipay') },
  { value: 'wxpay', label: t('payment.methods.wxpay') },
  { value: 'stripe', label: t('payment.methods.stripe') },
  { value: 'airwallex', label: t('payment.methods.airwallex') },
])

const orderTypeFilterOptions = computed(() => [
  { value: '', label: t('payment.admin.allOrderTypes') },
  { value: 'balance', label: t('payment.admin.balanceOrder') },
  { value: 'subscription', label: t('payment.admin.subscriptionOrder') },
])

const manualOrder = ref<PaymentOrder | null>(null)
const manualTradeNo = ref('')
const manualAmount = ref<number | ''>('')
const manualConfirming = ref(false)
function openManualReceipt(order: PaymentOrder) {
  manualOrder.value = order
  manualTradeNo.value = ''
  manualAmount.value = ''
}
async function confirmManualReceipt() {
  if (!manualOrder.value || !manualAmount.value || manualConfirming.value) return
  manualConfirming.value = true
  try {
    await adminPaymentAPI.confirmManualPayment(manualOrder.value.id, { trade_no: manualTradeNo.value.trim(), amount: manualAmount.value })
    appStore.showSuccess(t('manualPayment.confirmed'))
    manualOrder.value = null
    await loadOrders()
  } catch (error) {
    appStore.showError(extractI18nErrorMessage(error, t, 'payment.errors', t('common.error')))
  } finally { manualConfirming.value = false }
}

let detailRevision = 0
async function showOrderDetail(order: PaymentOrder) {
  const revision = ++detailRevision
  selectedOrder.value = order
  orderAuditLogs.value = []
  showDetailDialog.value = true
  try {
    const res = await adminPaymentAPI.getOrder(order.id)
    if (disposed || revision !== detailRevision || !showDetailDialog.value || selectedOrder.value?.id !== order.id) return
    const data = res.data as unknown as Record<string, unknown>
    if (data.order) selectedOrder.value = data.order as PaymentOrder
    orderAuditLogs.value = ((data.auditLogs || data.audit_logs || []) as unknown) as AuditLog[]
  } catch (_err: unknown) { /* keep cached order data */ }
}

async function handleCancelOrder(order: PaymentOrder) {
  try { await adminPaymentAPI.cancelOrder(order.id); appStore.showSuccess(t('payment.admin.orderCancelled')); loadOrders() }
  catch (err: unknown) { appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))) }
}

const reviewOrder = ref<PaymentOrder | null>(null)
const reviewing = ref(false)
async function handleRetryOrder(order: PaymentOrder, paidOnTime?: boolean) {
  if (order.needs_offer_review && paidOnTime === undefined) {
    reviewOrder.value = order
    return
  }
  if (reviewing.value) return
  reviewing.value = true
  try {
    await adminPaymentAPI.retryRecharge(order.id, paidOnTime)
    appStore.showSuccess(t('payment.admin.retrySuccess'))
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    reviewOrder.value = null
    reviewing.value = false
    await loadOrders()
  }
}

function openRefundDialog(order: PaymentOrder) {
  detailRevision++
  selectedOrder.value = order
  refundRequireForce.value = false
  refundWarning.value = ''
  showRefundDialog.value = true
}

function closeRefundDialog() {
  showRefundDialog.value = false
  refundRequireForce.value = false
  refundWarning.value = ''
}

function isRefundPendingWarning(warning: string | undefined): boolean {
  return /pending|处理中|待/.test(String(warning || '').toLowerCase())
}

async function handleRefund(data: { amount: number; reason: string; deduct_balance: boolean; force: boolean }) {
  if (!selectedOrder.value) return
  refundSubmitting.value = true
  try {
    const res = await adminPaymentAPI.refundOrder(selectedOrder.value.id, { amount: data.amount, reason: data.reason, deduct_balance: data.deduct_balance, force: data.force })
    if (res.data.success) {
      appStore.showSuccess(t('payment.admin.refundSuccess'))
      closeRefundDialog()
      loadOrders()
      return
    }
    if (isRefundPendingWarning(res.data.warning)) {
      appStore.showSuccess(t('payment.admin.refundPending'))
      closeRefundDialog()
      loadOrders()
      return
    }
    if (res.data.require_force) {
      // Backend needs an explicit force confirmation (e.g. the user spent their
      // balance after requesting the refund). Keep the dialog open and surface
      // the force checkbox instead of dropping the admin back to the list.
      refundRequireForce.value = true
      refundWarning.value = res.data.warning || ''
      return
    }
    appStore.showError(res.data.warning || t('common.error'))
  } catch (err: unknown) { appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))) }
  finally { refundSubmitting.value = false }
}

async function handleQueryRefund(order: PaymentOrder) {
  refundQueryingIds.value = new Set(refundQueryingIds.value).add(order.id)
  try {
    const res = await adminPaymentAPI.queryRefund(order.id)
    if (res.data.success) {
      appStore.showSuccess(t('payment.admin.refundSuccess'))
    } else if (isRefundPendingWarning(res.data.warning)) {
      appStore.showSuccess(t('payment.admin.refundPending'))
    } else {
      appStore.showError(res.data.warning || t('common.error'))
    }
    loadOrders()
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    const next = new Set(refundQueryingIds.value)
    next.delete(order.id)
    refundQueryingIds.value = next
  }
}

function formatDateTime(dateStr: string): string { return formatOrderDateTime(dateStr) }

onMounted(() => loadOrders())
</script>
