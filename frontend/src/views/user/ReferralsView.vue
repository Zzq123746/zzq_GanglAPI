<template>
  <AppLayout>
    <div class="referrals mx-auto max-w-[1440px] space-y-5 text-gray-900 dark:text-white">
      <template v-if="data">
        <div v-if="admin" class="card flex flex-wrap items-center justify-between gap-4 p-5">
          <div>
            <label class="flex items-center gap-2 font-medium">
              <input type="checkbox" :checked="data.enabled" :disabled="busy" @change="toggle" />
              {{ t('referrals.enabled') }}
            </label>
            <p class="muted mt-2">{{ t('referrals.switchHint') }}</p>
          </div>
          <form class="flex w-full max-w-sm gap-2" @submit.prevent="load(1)">
            <input v-model.trim="search" type="search" class="input min-w-0 flex-1" :placeholder="t('referrals.search')" />
            <button class="btn btn-primary shrink-0 whitespace-nowrap" :disabled="busy">{{ t('common.search') }}</button>
          </form>
        </div>
        <section v-else-if="data.enabled" class="referral-metal" :class="{ 'referral-metal-waiting': !link }" :aria-label="t('referrals.headline')">
          <div class="referral-shape" aria-hidden="true"></div>
          <div v-if="link" class="referral-sculpt" aria-hidden="true">
            <svg class="referral-stars" viewBox="0 0 780 340" fill="none">
              <path d="M140 250C-83 460 901 98 678 31C529 -15 79 209 99 292" stroke="#a5c9ef" stroke-opacity=".32" stroke-width="1.4" />
              <path d="M152 221C-70 437 936 100 698 51C496 26 158 200 137 270" stroke="#a6c6e4" stroke-opacity=".14" stroke-width="1.1" />
              <circle cx="570" cy="36" r="4.5" fill="#d9eaff" />
              <circle cx="404" cy="213" r="3" fill="#a5c9ef" />
            </svg>
            <img class="referral-metal-art reward-art-image" :src="rewardArtUrl" alt="" />
            <svg v-for="spark in sparks" :key="spark" class="referral-spark" :class="'referral-spark-' + spark" viewBox="0 0 40 40">
              <path fill="currentColor" d="M20 0C22 16 24 18 40 20C24 22 22 24 20 40C18 24 16 22 0 20C16 18 18 16 20 0Z" />
            </svg>
          </div>
          <div class="referral-details">
            <h1 class="referral-title">
              <span>{{ headlineLead }}</span><span><b class="referral-title-separator">{{ headlineSeparator }}</b>{{ headlineAccent }}</span>
            </h1>
            <template v-if="!link">
              <p class="referral-waiting-copy">{{ t('referrals.inviteEligibility') }}</p>
              <button type="button" class="referral-rules-link mt-4" aria-haspopup="dialog" @click="rules = true">
                {{ t('referrals.rules') }} <Icon name="arrowUpRight" size="xs" />
              </button>
            </template>
            <template v-else>
              <div class="referral-codebar referral-code-row">
                <span>{{ t('referrals.code') }}</span>
                <button type="button" class="referral-code-copy" :aria-label="t('referrals.copyCode')" @click="copy(data.code || '')">
                  <strong>{{ data.code }}</strong><Icon name="copy" size="sm" />
                </button>
                <button type="button" class="referral-rules-link" aria-haspopup="dialog" @click="rules = true">
                  {{ t('referrals.rules') }} <Icon name="arrowUpRight" size="xs" />
                </button>
              </div>
              <div class="referral-cta">
                <div class="referral-link-group">
                  <button type="button" class="referral-action referral-primary" @click="copy(link)"><Icon name="link" size="sm" />{{ t('referrals.copyLink') }}</button>
                  <a class="referral-show-link" :href="link" target="_blank" rel="noopener noreferrer" :aria-label="t('referrals.viewInvite')">{{ t('referrals.viewInvite') }}</a>
                </div>
                <button type="button" class="referral-action referral-copy-text" @click="copy(t('referrals.share', { site: app.siteName, link }))">
                  <Icon name="document" size="sm" />{{ t('referrals.copyText') }}
                </button>
              </div>
            </template>
          </div>
          <div v-if="link" class="referral-stamp qr-ticket" :aria-label="t('referrals.qr')">
            <div class="referral-qr">
              <img v-if="qr" :src="qr" :alt="t('referrals.qr')" width="176" height="176" />
              <div v-else class="referral-qr-placeholder" aria-hidden="true"></div>
            </div>
            <button type="button" class="referral-save" :disabled="!qr" @click="downloadQr">
              <Icon name="download" size="sm" /><span>{{ t('referrals.saveQr') }}</span>
            </button>
          </div>
        </section>
        <div v-else class="card p-5">{{ t('referrals.disabled') }}</div>

        <section v-if="!admin && data.enabled && data.can_bind" class="card p-5">
          <h2 class="font-semibold">{{ t('referrals.bind') }}</h2>
          <p class="muted my-3">{{ t('referrals.bindHint') }}</p>
          <form class="flex max-w-lg gap-2" @submit.prevent="bind">
            <input v-model.trim="code" class="input min-w-0" maxlength="32" required :aria-label="t('referrals.input')" :placeholder="t('referrals.input')" />
            <button class="btn btn-primary shrink-0" :disabled="busy || !code">{{ t('referrals.bind') }}</button>
          </form>
        </section>

        <section class="card overflow-hidden">
          <dl class="metrics">
            <div v-for="key in stats" :key="key">
              <dt class="muted">{{ t('referrals.' + key) }}</dt>
              <dd :class="{ highlight: key === 'ready' || key === 'claimed' }">
                {{ ['ready', 'claimed', 'pending'].includes(key) ? money(data[key]) : data[key] }}
              </dd>
            </div>
          </dl>
          <div v-if="!admin && data.ready && !data.packs.length" class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-200 p-4 text-sm dark:border-dark-700">
            {{ t('referrals.noPlan') }}
            <RouterLink class="btn btn-primary" to="/purchase">{{ t('referrals.renew') }}</RouterLink>
          </div>
        </section>

        <section class="card overflow-hidden">
          <div class="flex items-center justify-between gap-3 px-5 py-4">
            <h2 class="font-semibold">{{ t('referrals.records') }}</h2>
            <button
              type="button"
              class="btn btn-secondary referral-refresh-button"
              :disabled="busy"
              :aria-label="t('common.refresh')"
              :title="t('common.refresh')"
              @click="load(page)"
            >
              <Icon name="refresh" size="md" :class="{ 'animate-spin': busy }" />
            </button>
          </div>
          <div v-if="!data.items.length" class="px-4 pb-10 pt-5 text-center">
            <Icon name="users" size="xl" class="mx-auto mb-3 text-gray-400" />
            <p>{{ t('referrals.noItems') }}</p>
            <p v-if="link" class="muted mt-2">{{ t('referrals.noItemsHint') }}</p>
          </div>
          <div v-else class="overflow-x-auto">
            <table class="w-full text-left text-sm" :class="{ audit: admin }">
              <thead>
                <tr>
                  <th v-if="admin">{{ t('referrals.inviter') }}</th>
                  <th>{{ t('referrals.email') }}</th>
                  <th>{{ t('referrals.joined') }}</th>
                  <th v-if="admin">{{ t('referrals.source') }}</th>
                  <th>{{ t('referrals.state') }}</th>
                  <th>{{ t('referrals.reward') }}</th>
                  <th>{{ t('referrals.progress') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in data.items" :key="row.invitee_id">
                  <td v-if="admin">{{ row.inviter }}<small v-if="row.flagged" class="block text-amber-600">{{ t('referrals.flagged') }}</small></td>
                  <td>{{ row.email }}</td>
                  <td class="muted">{{ date(row.bound_at) }}</td>
                  <td v-if="admin">
                    <template v-if="row.order_id">
                      <span>#{{ row.order_id }} · {{ row.currency }} {{ row.paid?.toFixed(2) }}</span>
                      <small v-if="row.source_plan" class="muted block">{{ row.source_plan }}</small>
                    </template>
                    <span v-else class="muted">—</span>
                    <small v-if="row.first_use_at" class="muted block">{{ t('referrals.usage') }} {{ date(row.first_use_at) }}</small>
                    <small v-if="row.earned_at" class="muted block">{{ t('referrals.earned') }} {{ date(row.earned_at) }}</small>
                  </td>
                  <td><span class="status" :class="row.status">{{ t('referrals.states.' + row.status) }}</span></td>
                  <td class="tabular-nums" :class="{ highlight: row.status === 'claimed' }">
                    {{ row.status === 'claimed' ? '+$10.00' : ['ready', 'pending', 'frozen'].includes(row.status) ? '$10.00' : '—' }}
                  </td>
                  <td>
                    <div v-if="row.status === 'ready'" class="flex flex-wrap items-center gap-2">
                      <button v-if="!admin && data.packs.length" class="btn btn-primary btn-sm" :disabled="busy" @click="openClaim(row)">
                        {{ t('referrals.claim') }}
                      </button>
                      <small class="muted">{{ t('referrals.deadline', { date: date(row.expires_at) }) }}</small>
                    </div>
                    <span v-else-if="row.status === 'pending'" class="muted">{{ t('referrals.scheduled', { date: date(row.due_at) }) }}</span>
                    <template v-else-if="row.status === 'claimed'">
                      {{ row.plan || t('referrals.target') }} #{{ row.target }} <small class="muted block">{{ date(row.claimed_at) }}</small>
                    </template>
                    <span v-else class="muted">—</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <Pagination v-if="data.total > 20" :page="page" :page-size="20" :total="data.total" :show-page-size-selector="false" @update:page="load" />
        </section>
      </template>
      <div v-else class="card p-12 text-center">
        <button
          v-if="!busy"
          type="button"
          class="btn btn-secondary referral-refresh-button"
          :aria-label="t('common.refresh')"
          :title="t('common.refresh')"
          @click="load(1)"
        >
          <Icon name="refresh" size="md" />
        </button>
        <Icon v-else name="refresh" class="mx-auto animate-spin" />
      </div>
    </div>
    <BaseDialog :show="rules" :title="t('referrals.rules')" width="extra-wide" @close="rules = false">
      <main class="reward-rules" tabindex="0">
        <section>
          <h2>{{ t('referrals.rewardRules.rewardTitle') }}</h2>
          <div>
            <article class="rule-callout">
              <span v-html="ruleHtml('referrals.rewardRules.rewardLead')"></span>
              <small v-html="ruleHtml('referrals.rewardRules.rewardNote')"></small>
            </article>
            <dl>
              <dt>{{ t('referrals.rewardRules.awardFrequencyTitle') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.awardFrequency')"></dd>
            </dl>
          </div>
        </section>
        <section>
          <h2>{{ t('referrals.rewardRules.bindingTitle') }}</h2>
          <div>
            <dl>
              <dt>{{ t('referrals.rewardRules.inviter') }}</dt>
              <dd>
                <p v-html="ruleHtml('referrals.rewardRules.qualify')"></p>
                <p v-html="ruleHtml('referrals.rewardRules.refundEligibility')"></p>
              </dd>
              <dt>{{ t('referrals.rewardRules.friend') }}</dt>
              <dd>
                <p v-html="ruleHtml('referrals.rewardRules.binding')"></p>
                <p v-html="ruleHtml('referrals.rewardRules.bindingLimit')"></p>
              </dd>
              <dt>{{ t('referrals.rewardRules.bindingLimitTitle') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.restrictions')"></dd>
            </dl>
          </div>
        </section>
        <section>
          <h2>{{ t('referrals.rewardRules.timingTitle') }}</h2>
          <div>
            <dl>
              <dt>{{ t('referrals.rewardRules.purchaseTitle') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.purchase')"></dd>
              <dt>{{ t('referrals.rewardRules.used') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.firstUse')"></dd>
              <dt>{{ t('referrals.rewardRules.unused') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.afterWeek')"></dd>
            </dl>
          </div>
        </section>
        <section>
          <h2>{{ t('referrals.rewardRules.claimTitle') }}</h2>
          <div>
            <dl>
              <dt>{{ t('referrals.rewardRules.deadlineTitle') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.deadline')"></dd>
              <dt>{{ t('referrals.rewardRules.single') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.automatic')"></dd>
              <dt>{{ t('referrals.rewardRules.multiple') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.choose')"></dd>
              <dt>{{ t('referrals.rewardRules.none') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.renew')"></dd>
              <dt>{{ t('referrals.rewardRules.expiryTitle') }}</dt>
              <dd>
                <span v-html="ruleHtml('referrals.rewardRules.expiry')"></span>
                <aside class="rule-example tabular-nums" v-html="ruleHtml('referrals.rewardRules.example')"></aside>
              </dd>
            </dl>
          </div>
        </section>
        <section>
          <h2>{{ t('referrals.rewardRules.refundTitle') }}</h2>
          <div>
            <dl>
              <dt>{{ t('referrals.rewardRules.eligibilityTitle') }}</dt>
              <dd v-html="ruleHtml('referrals.rewardRules.eligibility')"></dd>
              <dt>{{ t('referrals.rewardRules.friendRefundTitle') }}</dt>
              <dd>
                <p v-html="ruleHtml('referrals.rewardRules.friendRefund')"></p>
                <p v-html="ruleHtml('referrals.rewardRules.repurchase')"></p>
              </dd>
              <dt>{{ t('referrals.rewardRules.ownRefundTitle') }}</dt>
              <dd>
                <p v-html="ruleHtml('referrals.rewardRules.ownRefund')"></p>
                <p v-html="ruleHtml('referrals.rewardRules.reclaim')"></p>
              </dd>
            </dl>
          </div>
        </section>
      </main>
    </BaseDialog>
    <BaseDialog :show="!!claiming" :title="t('referrals.select')" @close="claiming = null">
      <p class="mb-4 text-sm text-gray-600 dark:text-gray-300">{{ t('referrals.claimNote') }}</p>
      <div class="space-y-3">
        <label v-for="p in data?.packs" :key="p.order_id" class="choice" :class="{ selected: selected === p.order_id }">
          <input v-model="selected" type="radio" name="pack" :value="p.order_id" />
          <span class="min-w-0 flex-1">
            <strong>{{ p.name }}</strong> <small class="muted">#{{ p.order_id }}</small>
            <small class="muted mt-1 block">{{ t('referrals.expires', { date: date(p.expires_at) }) }}</small>
            <span class="mt-2 block text-sm tabular-nums">{{ t('referrals.remaining') }} {{ money(p.remaining) }} <span class="mx-1">→</span> <b class="highlight">{{ t('referrals.after') }} {{ money(p.remaining + 10) }}</b></span>
          </span>
        </label>
      </div>
      <template #footer>
        <button class="btn btn-secondary" @click="claiming = null">{{ t('common.cancel') }}</button>
        <button :disabled="!selected || busy" class="btn btn-primary referral-confirm" @click="claim">{{ t('referrals.confirm') }}</button>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import rewardArtUrl from '@/assets/referral-reward-10.png'
import { referrals, type ReferralDashboard, type ReferralEntry } from '@/api/referrals'
import { useAppStore } from '@/stores/app'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { useClipboard } from '@/composables/useClipboard'
import { formatDateTimeToMinute as date } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ admin?: boolean }>()
const app = useAppStore()
const subscriptions = useSubscriptionStore()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const stats = ['total', 'paid', 'success', 'pending', 'ready', 'claimed'] as const
const sparks = ['one', 'two', 'three', 'four', 'five'] as const
const data = ref<ReferralDashboard>()
const page = ref(1)
const busy = ref(false)
const search = ref('')
const qr = ref('')
const code = ref('')
const rules = ref(false)
const claiming = ref<ReferralEntry | null>(null)
const selected = ref<number>()
const headlineLead = computed(() => t('referrals.headlineLead').replace(/[，,]\s*$/, ''))
const headlineSeparator = computed(() => t('referrals.headlineLead').includes('，') ? '，' : ',')
const headlineAccent = computed(() => t('referrals.headlineAccent'))
const link = computed(() => {
  const d = data.value
  if (props.admin || !d?.enabled || !d.can_invite || !d.code) return ''
  return new URL('/register?aff=' + encodeURIComponent(d.code), window.location.origin).href
})
const money = (amount: number) => '$' + amount.toFixed(2)
const copy = (text: string) => copyToClipboard(text, t('referrals.copied'))
const ruleHtml = (key: string) => t(key)
  .replace(/&/g, '&amp;')
  .replace(/</g, '&lt;')
  .replace(/>/g, '&gt;')
  .replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
  .replace(/__(.+?)__/g, '<b>$1</b>')
  .replace(/\n/g, '<br>')
function downloadQr() {
  if (!qr.value || !data.value?.code) return
  const anchor = document.createElement('a')
  anchor.href = qr.value
  anchor.download = `${app.siteName || 'referral'}-${data.value.code}.png`
  anchor.click()
}
watch(link, async url => {
  qr.value = url ? await QRCode.toDataURL(url, { margin: 4, width: 280, color: { dark: '#101e31', light: '#f1f6fb' } }) : ''
})

async function load(n: number) {
  const admin = !!props.admin
  busy.value = true
  try {
    const result = await referrals.list(admin, n, search.value)
    if (admin === !!props.admin) {
      page.value = n
      data.value = result
    }
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('common.error')))
  } finally { busy.value = false }
}

async function update(action: () => Promise<unknown>, message: string) {
  if (busy.value) return
  busy.value = true
  try {
    await action()
    app.showSuccess(message)
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('common.error')))
  } finally { await load(page.value) }
}
function openClaim(item: ReferralEntry) {
  selected.value = undefined
  claiming.value = item
}
async function claim() {
  const id = claiming.value?.invitee_id
  const order = selected.value
  if (!id || !order) return
  await update(async () => {
    await referrals.claim(id, order)
    void subscriptions.fetchActiveSubscriptions(true).catch(() => undefined)
  }, t('referrals.claimedToast'))
  claiming.value = null
}
function toggle() {
  return update(async () => {
    await referrals.setEnabled(!data.value?.enabled)
    await app.fetchPublicSettings(true)
  }, t('common.success'))
}
function bind() {
  return update(() => referrals.bind(code.value), t('referrals.bound'))
}
watch(() => props.admin, () => {
  data.value = undefined
  claiming.value = null
  search.value = ''
  void load(1)
})
onMounted(() => load(1))
</script>

<style scoped>
:global(.modal-content:has(.reward-rules)) { display: block; width: min(100%, 1000px); max-width: 1000px; max-height: 94dvh; padding: 0; overflow: hidden; background: #1d293b; color: #ced8e6; border: 1px solid #37475d; border-radius: 18px; box-shadow: 0 22px 70px rgb(6 13 25 / 44%); font: 15px/1.75 "Microsoft YaHei UI", "Microsoft YaHei", "PingFang SC", "Gangl Sans SC", sans-serif; }
:global(.modal-content:has(.reward-rules) .modal-header) { padding: 17px 30px; border-color: #36465c; background: transparent; }
:global(.modal-content:has(.reward-rules) .modal-title) { margin: 0; color: #f6f9ff; font-size: 21px; font-weight: 700; line-height: 1.75; }
:global(.modal-content:has(.reward-rules) .modal-header button) { width: auto; height: auto; margin: 0; padding: 1px 6px; color: #adbed3; background: transparent; border: 0; border-radius: 0; font-size: 25px; line-height: normal; }
:global(.modal-content:has(.reward-rules) .modal-header button:hover) { color: #fff; background: rgb(255 255 255 / 8%); }
:global(.modal-content:has(.reward-rules) .modal-header button svg) { width: 21px; height: 21px; }
:global(.modal-content:has(.reward-rules) .modal-body) { flex: none; min-height: 0; max-height: none; padding: 0; overflow: visible; }
.reward-rules { min-width: 0; max-height: calc(94dvh - 76px); padding: 0 30px; overflow-y: auto; color: #ced8e6; font-size: 15px; line-height: 1.75; scrollbar-color: #485970 transparent; scrollbar-width: thin; }
.reward-rules section { display: grid; grid-template-columns: 15% minmax(0, 1fr); padding: 23px 0; }
.reward-rules section + section { border-top: 1px solid #344359; }
.reward-rules h2 { margin: 0; color: #f6f9ff; font-size: 17px; line-height: 26px; font-weight: 700; }
.reward-rules h2:has(+ div article) { padding-top: 11px; }
.reward-rules section > div { min-width: 0; }
.reward-rules p { margin: 0; }
.reward-rules dl { display: grid; grid-template-columns: 6em minmax(0, 1fr); gap: 12px 16px; margin: 0; }
.reward-rules dt { color: #b5cae6; font-weight: 600; }
.reward-rules dd { min-width: 0; margin: 0; color: #ced8e6; text-wrap: pretty; }
/* Emphasis is rendered through v-html, so these nodes need deep selectors. */
.reward-rules :deep(b) { color: #f6f9ff; font-weight: 700; }
.reward-rules :deep(strong) { color: #8ee6d1; font-weight: 700; }
.reward-rules dd p + p { margin-top: 6px; }
.reward-rules .rule-callout { margin-bottom: 15px; padding: 10px 16px; border-left: 3px solid #74dcc6; border-radius: 4px 9px 9px 4px; color: #edf7fa; background: #233b46; font-size: 16px; }
.reward-rules .rule-callout :deep(strong) { font: 700 24px Arial, sans-serif; vertical-align: -2px; }
.reward-rules small { display: block; color: #adbed2; font-size: 14px; }
.reward-rules .rule-example { margin-top: 9px; padding: 10px 14px; border-radius: 8px; color: #b9c9de; background: #162235; font-size: 14px; font-variant-numeric: tabular-nums; }
.referral-refresh-button { width: 46px; height: 36px; padding: 0; justify-content: center; border: 1px solid #aac6ed; border-radius: .65rem; background: transparent !important; color: #47617e; box-shadow: none; }
.referral-refresh-button:hover { border-color: #8fa9c6; background: transparent !important; color: #294866; }
.referral-refresh-button :deep(svg) { width: 1.25rem; height: 1.25rem; }
.dark .referral-refresh-button { border-color: #4b5d76; background: transparent !important; color: #e7eef8; }
.dark .referral-refresh-button:hover { border-color: #6b82a0; background: transparent !important; color: #fff; }
.referrals, .choice, .referral-confirm { --reward-accent: #5b8fc5; --rule-accent: #4d82b9; }
.dark .referrals, .dark .choice, .dark .referral-confirm { --reward-accent: #a5c9ef; --rule-accent: #a5c9ef; }
.referrals {
  width: 100%;
  max-width: 1440px;
  margin-inline: auto;
  container: referral / inline-size;
  --line: var(--experience-border, #e3e9ee);
  --soft: var(--experience-muted, #64748b);
  --pass-surface: #f2f6ff;
  --pass-panel: #e6edff;
  --pass-border: #c5d3ef;
  --pass-text: #172746;
  --pass-muted: #536b91;
  --pass-link-bg: #f9fbff;
  --pass-control: #ffffff;
  --pass-control-hover: #f2f5fb;
  --pass-control-text: #172746;
}
.dark .referrals {
  --line: var(--experience-border, #314157);
  --soft: var(--experience-muted, #a1b1c7);
  --pass-surface: #151e30;
  --pass-panel: #1d2a42;
  --pass-border: #2c3950;
  --pass-text: #f4f7ff;
  --pass-muted: #a1b1c7;
  --pass-link-bg: #0e1729cc;
  --pass-control: #15171e;
  --pass-control-hover: #1d2130;
  --pass-control-text: #edeef3;
}
.referral-metal { --sub: #536b91; position: relative; isolation: isolate; overflow: hidden; min-width: 0; height: min(24.25cqw, 329px); min-height: 235px; display: grid; grid-template-columns: 14.5cqw 40.5cqw minmax(0, 1fr); gap: 3.25cqw; align-items: center; padding: 0 4.4cqw; border-radius: 24px; color: #172746; background: radial-gradient(ellipse 42% 160% at 90% 135%, #c5ddfb, transparent 78%), radial-gradient(ellipse 61% 202% at 96% 42%, #e4efff 0%, #dceaff 42%, #eef5ff 68%, transparent 89%), linear-gradient(115deg, #f3f8ff, #e6f0ff 58%, #dcecff); }
.dark .referral-metal { --sub: #a9b9cc; color: #f4f7ff; background: radial-gradient(ellipse 42% 160% at 90% 135%, #2c4662, transparent 78%), radial-gradient(ellipse 61% 202% at 96% 42%, #24354e 0%, #1d2a42 42%, #19263b 68%, transparent 89%), linear-gradient(115deg, #151e30, #161f31 58%, #1b283c); }
.referral-metal::after { content: ''; position: absolute; z-index: 6; inset: 0; pointer-events: none; border: 1px solid #aac6ed; border-radius: inherit; }
.dark .referral-metal::after { border-color: #2c3950; }
.referral-shape { position: absolute; z-index: -1; inset: 0; isolation: isolate; pointer-events: none; }
.referral-shape::before { content: ''; position: absolute; inset: 0; clip-path: polygon(61% 100%, 77% 0, 100% 0, 100% 100%); background: linear-gradient(99deg, transparent 56%, #6d9ed230 88%); }
.referral-shape::after { content: ''; position: absolute; top: 0; right: 0; bottom: 0; width: 39%; background: radial-gradient(#4f83ba38 .65px, transparent .95px) 0 0 / 10px 10px; mask-image: linear-gradient(140deg, transparent 57%, #111 110%); }
.dark .referral-shape::before { background: linear-gradient(99deg, transparent 56%, #90b8e313 88%); }
.dark .referral-shape::after { background: radial-gradient(#b8d9ff51 .65px, transparent .95px) 0 0 / 10px 10px; }
.referral-sculpt { position: absolute; z-index: -1; inset: 0 0 0 auto; width: 43%; isolation: isolate; pointer-events: none; }
.referral-stars { position: absolute; z-index: -1; top: -7%; left: -21%; width: 140%; height: 115%; pointer-events: none; }
.referral-metal-art { position: absolute; z-index: 0; top: 50.5%; left: calc(45.9% - min(44.5%, 260px)); width: min(89%, 520px); max-width: none; transform: translateY(-50%) rotate(-6deg); filter: drop-shadow(4px 14px 12px #567ba044); }
.dark .referral-metal-art { filter: drop-shadow(4px 14px 12px #09111f80); }
.referral-spark { position: absolute; z-index: 2; fill: currentColor; filter: drop-shadow(0 1px 5px #5b8fc555); pointer-events: none; }
.referral-spark-one { top: 9%; left: 13%; width: 3.3cqw; height: 3.3cqw; color: #4f78a5; }
.referral-spark-two { top: 19%; left: 10%; width: 1.1cqw; height: 1.1cqw; color: #6d9ed2; }
.referral-spark-three { right: 3%; bottom: 24%; width: 2.5cqw; height: 2.5cqw; color: #416b9b; }
.referral-spark-four { right: 14%; bottom: 9%; width: 1cqw; height: 1cqw; color: #416b9b; }
.referral-spark-five { bottom: 9%; left: 8%; width: 1.45cqw; height: 1.45cqw; color: #6d9ed2; }
.dark .referral-spark { filter: drop-shadow(0 1px 5px #91c2f766); }
.dark .referral-spark-one { color: #e7f3ff; }
.dark .referral-spark-two { color: #a5c9ef; }
.dark .referral-spark-three, .dark .referral-spark-four { color: #fff; }
.dark .referral-spark-five { color: #bbdafa; }
.referral-stamp { grid-column: 1; grid-row: 1; position: relative; z-index: 1; display: flex; min-width: 0; flex-direction: column; align-items: center; justify-content: center; gap: .36cqw; padding-top: .35cqw; isolation: isolate; }
.referral-stamp::before, .referral-stamp::after { content: ''; position: absolute; z-index: -1; inset: -.55cqw 0; border-radius: 7px; }
.referral-stamp::before { background: #658cb5; transform: rotate(-8deg); opacity: .86; box-shadow: 0 14px 26px #080f1c66; }
.referral-stamp::after { background: #f1f6fb; -webkit-mask: radial-gradient(3.5px at 50% 0, #0000 90%, #000) 0 0 / 12px 55% repeat-x, radial-gradient(3.5px at 50% 100%, #0000 90%, #000) 0 100% / 12px 55% repeat-x; mask: radial-gradient(3.5px at 50% 0, #0000 90%, #000) 0 0 / 12px 55% repeat-x, radial-gradient(3.5px at 50% 100%, #0000 90%, #000) 0 100% / 12px 55% repeat-x; }
.referral-qr { width: 90%; max-width: 100%; overflow: hidden; border-radius: 0; }
.referral-qr img, .referral-qr-placeholder { display: block; width: 100%; aspect-ratio: 1; object-fit: contain; background: #fff; }
.referral-qr-placeholder { background: linear-gradient(135deg, #dce9f7, #fff); }
.referral-save { display: inline-flex; flex-shrink: 0; align-items: center; justify-content: center; min-height: 29px; height: 2.6cqw; padding: 0; margin-bottom: .3cqw; border: 0; background: transparent; color: #142943; font-size: clamp(13px, 1.12cqw, 17px); font-weight: 700; gap: .5em; line-height: 1.25; white-space: nowrap; }
.referral-save :deep(svg) { flex-shrink: 0; width: 1.08em; height: 1.08em; }
.referral-save:hover:enabled { color: #315e91; }
.referral-save:disabled { cursor: wait; opacity: .55; }
.referral-details { grid-column: 2; grid-row: 1; position: relative; z-index: 1; display: flex; min-width: 0; flex-direction: column; align-items: flex-start; justify-content: center; gap: 1.5cqw; }
.referral-title { margin: 0 0 0 -.06em; color: #172746; font-size: 3.65cqw; font-weight: 800; letter-spacing: -.043em; line-height: 1.2; white-space: nowrap; transform: skew(-5deg); }
.dark .referral-title { color: #f4f7ff; }
.referral-title > span:last-child { color: var(--reward-accent); }
.referral-title-separator { color: inherit; font-weight: inherit; }
.referral-waiting-copy { max-width: 42rem; margin-top: 1.25rem; color: #536b91; font-size: 1rem; line-height: 1.75; }
.dark .referral-waiting-copy { color: #a9b9cc; }
.referral-codebar, .referral-cta { display: flex; align-items: center; }
.referral-codebar { gap: 1.45cqw; white-space: nowrap; color: var(--sub); }
.referral-code-copy { display: inline-flex; align-items: center; gap: .78cqw; min-height: 40px; color: #172746; font-size: 1.4cqw; font-weight: 700; }
.referral-code-copy strong { color: #172746; letter-spacing: .045em; }
.dark .referral-code-copy, .dark .referral-code-copy strong { color: #f4f7ff; }
.referral-code-copy:hover strong { text-decoration: underline; text-decoration-thickness: 1px; text-underline-offset: 4px; }
.referral-code-copy :deep(svg) { color: var(--reward-accent); width: 1.05em; height: 1.05em; }
.referral-rules-link { display: inline-flex; align-items: center; min-height: 40px; gap: .28em; color: #536b91; font-size: 1.16cqw; font-weight: 700; }
.referral-rules-link::before { content: ''; width: 1px; height: 1.12em; margin-right: 1.1cqw; background: #aac6ed; }
.referral-rules-link:hover { color: #172746; }
.dark .referral-rules-link { color: #b4c5dc; }
.dark .referral-rules-link::before { background: #40536b; }
.dark .referral-rules-link:hover { color: #fff; }
.referral-rules-link :deep(svg) { width: 1em; height: 1em; }
.referral-cta { gap: 1.15cqw; margin-top: .45cqw; }
.referral-link-group { --referral-split-padding: 1.15cqw; display: flex; align-items: center; }
.referral-action { display: inline-flex; align-items: center; justify-content: center; height: 3.85cqw; min-height: 41px; padding: 0 1.6cqw; border-radius: 12px; gap: 10px; font-size: 1.22cqw; font-weight: 700; }
.referral-link-group .referral-primary { padding-right: calc(var(--referral-split-padding) * 2); }
.referral-primary { background: var(--reward-accent); color: #0e2137; }
.referral-primary:hover { background: #c5dff9; box-shadow: 0 0 18px #c5d9ff30; }
.referral-link-group .referral-show-link { position: relative; display: inline-flex; align-items: center; justify-content: center; height: max(41px, 3.85cqw); min-width: 0; margin-left: calc(var(--referral-split-padding) * -1); padding: 0 var(--referral-split-padding); border-radius: 0 12px 12px 0; background: var(--reward-accent); color: #0e2137; font-size: 1.15cqw; font-weight: 700; }
.referral-show-link::before { content: ''; position: absolute; left: 0; width: 1px; height: 48%; background: #668cb4; }
.referral-show-link:hover { background: #c5dff9; }
.referral-copy-text { border: 1px solid #8faed3; background: #ffffff66; color: #172746; gap: .55em; }
.referral-copy-text:hover { background: #fff; }
.dark .referral-copy-text { border-color: #40526b; background: #b5d0ef0a; color: #eef5ff; }
.dark .referral-copy-text:hover { background: #a5c9ef1c; }
.referral-metal-waiting { grid-template-columns: minmax(0, 1fr); }
.referral-metal-waiting .referral-details { grid-column: 1; padding-inline: 4.4cqw; }
.metrics { display: grid; grid-template-columns: repeat(6, 1fr); padding: 1.35rem 0; row-gap: 1.25rem; }
.metrics div { padding: 0 1.25rem; border-left: 1px solid var(--line); }
.metrics div:first-child { border: none; }
.metrics dd { margin-top: .35rem; font-size: clamp(1.15rem,1.6vw,1.48rem); font-weight: 650; font-variant-numeric: tabular-nums; }
.muted { color: var(--soft, #64748b); font-size: .83rem; }
.highlight { color: var(--reward-accent); }
th, td { padding: .92rem 1.25rem; white-space: nowrap; border-top: 1px solid var(--line); }
th { color: var(--soft); font-weight: 500; font-size: .81rem; }
.status { font-size: .8rem; font-weight: 550; color: var(--soft); display: inline-flex; align-items: center; gap: .45rem; }
.status::before { content: ''; background: currentColor; width: .45rem; height: .45rem; border-radius: 50%; }
.ready,.claimed { color: var(--reward-accent); }
.pending,.frozen { color: #b57918; }
.choice { display: flex; align-items: center; gap: 1rem; padding: 1rem; cursor: pointer; border: 1px solid #8495a55e; border-radius: .85rem; }
.choice.selected { background: color-mix(in srgb, var(--reward-accent) 10%, transparent); border-color: var(--reward-accent); }
.choice input, .referrals input[type="checkbox"] { accent-color: var(--reward-accent); }
.referrals .btn-primary, .btn.referral-confirm { background: var(--reward-accent); color: white; box-shadow: none; }
.dark .referrals .btn-primary, .dark .btn.referral-confirm { color: #101e32; }
.referrals .btn-primary:hover:enabled, .btn.referral-confirm:hover:enabled { filter: brightness(1.08); }
.dark .choice { color: #eef6ff; --soft: #a2b3ca; }
@media(max-width: 1150px) {
  .metrics { grid-template-columns: repeat(3, 1fr); }
  .metrics div:nth-child(4) { border: none; }
}
@container referral (width > 765px) {
  .referral-primary { border-top-right-radius: 0; border-bottom-right-radius: 0; }
}
@container referral (width > 765px) and (max-width: 1150px) {
  .referral-cta .referral-show-link { height: max(41px, 4.1cqw); font-size: 1.35cqw; }
}
@container referral (width > 765px) and (max-width: 926px) {
  .referral-cta .referral-show-link { height: 43px; font-size: 13px; }
  .referral-action, .referral-copy-text { padding-inline: 1.25cqw; }
}
@container referral (max-width: 1150px) {
  .referral-metal { grid-template-columns: 15cqw 43cqw minmax(0, 1fr); gap: 3cqw; padding-inline: 3.35cqw; height: 26cqw; }
  .referral-sculpt { width: 40.5%; }
  .referral-details { gap: 1.2cqw; }
  .referral-rules-link { font-size: 1.4cqw; }
  .referral-action, .referral-copy-text { height: 4.1cqw; padding-inline: 1.4cqw; font-size: 1.4cqw; gap: .45em; }
  .referral-show-link { font-size: 1.8cqw; }
  .referral-code-copy { font-size: 1.55cqw; }
}
@container referral (max-width: 926px) {
  .referral-metal { grid-template-columns: 17.8cqw minmax(0, 1fr); gap: 3.4cqw; padding-inline: 3.6cqw; height: 29.4cqw; }
  .referral-sculpt { width: 35.6%; }
  .referral-stamp { padding-top: .6cqw; }
  .referral-stamp::after { -webkit-mask-size: 10px 55%; mask-size: 10px 55%; }
  .referral-action, .referral-copy-text { height: 43px; padding-inline: 1.35cqw; font-size: clamp(13px, 1.56cqw, 15px); }
  .referral-details { gap: 1cqw; }
  .referral-codebar { gap: 1.3cqw; }
  .referral-rules-link { font-size: 1.5cqw; }
  .referral-code-copy { font-size: 1.76cqw; }
  .referral-show-link { min-width: 28px; font-size: 2cqw; }
}
@container referral (max-width: 765px) {
  .referral-metal { min-height: 0; height: auto; padding: 22px 5.3cqw clamp(23px, 5.6cqw, 36px); grid-template-columns: minmax(0, 1fr) 29cqw; gap: 0; grid-template-areas: "head head" "code code" "cta stamp"; border-radius: 20px; background: radial-gradient(ellipse 70% 55% at 103% 0, #d5e7ff 0%, #e8f2ff 54%, transparent 93%), linear-gradient(148deg, #f3f8ff, #eaf3ff 72%); }
  .dark .referral-metal { background: radial-gradient(ellipse 70% 55% at 103% 0, #293f59 0%, #1d2c45 54%, transparent 93%), linear-gradient(148deg, #151e30, #151e30 72%); }
  .referral-shape { inset: 0 0 43% 0; mask-image: linear-gradient(black 50%, transparent 98%); }
  .referral-shape::before { clip-path: polygon(48% 100%, 73% 0, 100% 0, 100% 100%); opacity: .7; }
  .referral-sculpt { top: 6cqw; right: 1cqw; width: 51cqw; height: 33cqw; }
  .referral-metal-art { top: 50.5%; left: 4%; width: 90%; }
  .referral-spark-one { top: 5%; left: 19%; width: 5cqw; height: 5cqw; }
  .referral-spark-two { top: 17%; left: 16%; width: 2cqw; height: 2cqw; }
  .referral-spark-three { width: 4cqw; height: 4cqw; }
  .referral-spark-four { right: 18%; bottom: 1%; width: 2cqw; height: 2cqw; }
  .referral-spark-five { bottom: 2%; left: 7%; width: 2cqw; height: 2cqw; }
  .referral-stamp { grid-area: stamp; width: 27cqw; max-width: 152px; justify-self: center; align-self: center; gap: 0; }
  .referral-stamp::before, .referral-stamp::after { inset: -1.1cqw -1cqw; }
  .referral-stamp::before { box-shadow: none; }
  .referral-save { min-height: 27px; margin: 0; font-size: clamp(11px, 3.1cqw, 14px); }
  .referral-details { display: contents; }
  .referral-title { grid-area: head; display: flex; width: 100%; height: 34cqw; flex-direction: column; align-items: flex-start; justify-content: center; gap: .12em; font-size: 6.8cqw; white-space: normal; }
  .referral-title > span:last-child { font-size: 1.1em; }
  .referral-title-separator { display: none; }
  .referral-codebar { grid-area: code; justify-content: space-between; gap: 3px; padding: 13px 0 19px; }
  .referral-code-copy { gap: 1.6cqw; font-size: clamp(14px, 4.2cqw, 21px); }
  .referral-codebar > span { font-size: clamp(13px, 3.4cqw, 18px); }
  .referral-rules-link { font-size: clamp(13px, 3.4cqw, 17px); }
  .referral-rules-link::before { display: none; }
  .referral-cta { grid-area: cta; display: flex; flex-direction: column; align-items: stretch; gap: 8px; margin: 0 6cqw 0 0; }
  .referral-action, .referral-copy-text { height: clamp(43px, 10.5cqw, 54px); min-height: 43px; padding: 0 10px; border-radius: 11px; font-size: clamp(14px, 3.65cqw, 17px); gap: .62em; }
  .referral-link-group { display: flex; min-width: 0; align-items: stretch; }
  .referral-primary { order: 0; min-width: 0; flex: 1 1 auto; border-radius: 11px 0 0 11px; }
  .referral-copy-text { order: 1; }
  .referral-link-group .referral-primary { padding-right: 10px; }
  .referral-link-group .referral-show-link { order: 0; flex: 0 0 auto; width: auto; height: clamp(43px, 10.5cqw, 54px); min-width: 0; min-height: 43px; margin-left: 0; padding-inline: 10px; border-radius: 0 11px 11px 0; background: var(--reward-accent); color: #0e2137; font-size: clamp(13px, 3.25cqw, 15px); }
  .referral-show-link::before { display: block; height: 48%; background: #668cb4; }
  .referral-show-link:hover { background: #c5dff9; color: #0e2137; }
  .referral-metal.referral-metal-waiting { display: block; }
  .referral-metal-waiting .referral-details { display: flex; grid-column: auto; padding: 0; }
  .referral-metal-waiting .referral-title { height: auto; min-height: 34cqw; }
  .referral-metal-waiting .referral-waiting-copy { margin-top: 0; }
  .referral-metal-waiting .referral-rules-link { margin-top: 0 !important; }
}
@container referral (max-width: 354px) {
  .referral-metal { padding-inline: 4.5cqw; }
  .referral-code-copy { font-size: 13px; }
  .referral-codebar > span, .referral-rules-link { font-size: 12px; }
  .referral-save { font-size: 11px; gap: .2em; }
}
@container referral (width > 765px) {
  .referral-metal.referral-metal-waiting { grid-template-columns: minmax(0, 1fr); }
  .referral-metal.referral-metal-waiting .referral-details { grid-column: 1; padding-inline: 4.4cqw; }
}
@media(max-width: 780px) {
  .metrics div { padding: 0 .75rem; }
  .metrics dd { font-size: 1.03rem; }
  table:not(.audit) thead { display: none; }
  table:not(.audit) tr { display: grid; grid-template-columns: 1fr auto; padding: 1rem; border-top: 1px solid var(--line); gap: .45rem; }
  table:not(.audit) td { padding: 0; border: 0; white-space: normal; overflow-wrap: anywhere; }
  table:not(.audit) td:nth-child(2) { grid-column: 1; grid-row: 2; }
  table:not(.audit) td:nth-child(3),table:not(.audit) td:nth-child(4) { text-align: right; }
  table:not(.audit) td:last-child { grid-column: 1/-1; }
}
@media(max-width: 760px) {
  :global(.modal-overlay:has(.reward-rules)) { padding: 3vh 2vw; }
  :global(.modal-content:has(.reward-rules)) { max-height: 94dvh; border-radius: 18px; }
  :global(.modal-content:has(.reward-rules) .modal-header) { min-height: 0; padding: 14px 17px; }
  :global(.modal-content:has(.reward-rules) .modal-title) { font-size: 21px; }
  .reward-rules { padding: 0 17px; font-size: 14px; }
  .reward-rules section { display: block; padding: 18px 0; }
  .reward-rules h2 { margin-bottom: 12px; padding: 0 !important; }
  .reward-rules dl { grid-template-columns: 5em minmax(0, 1fr); gap: 12px 10px; }
  .reward-rules .rule-callout { font-size: 14px; }
  .reward-rules small, .reward-rules .rule-example { font-size: 13px; }
}
</style>
