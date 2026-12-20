<template>
  <AppLayout>
    <div class="referrals mx-auto max-w-6xl space-y-5 text-gray-900 dark:text-white">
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
        <section v-else-if="data.enabled" class="pass" :class="{ 'pass-waiting': !link }">
          <div class="pass-main">
            <h2>{{ t('referrals.headline') }}</h2>
            <p class="pass-summary mt-3 leading-6">{{ t(link ? 'referrals.summary' : 'referrals.inviteEligibility') }}</p>
            <div v-if="link" class="link-bar">
              <input readonly :aria-label="t('referrals.copyLink')" :value="link" @focus="($event.target as HTMLInputElement).select()" />
              <button @click="copy(link)"><Icon name="copy" size="sm" />{{ t('referrals.copyLink') }}</button>
            </div>
            <div class="mt-3.5 flex flex-wrap gap-x-6 gap-y-2 text-sm">
              <button v-if="link" class="pass-tool" @click="copy(t('referrals.share', { site: app.siteName, link }))">{{ t('referrals.copyText') }}</button>
              <button class="pass-tool" aria-haspopup="dialog" @click="rules = true">{{ t('referrals.rules') }}</button>
            </div>
          </div>
          <div v-if="link" class="stub">
            <img v-if="qr" :src="qr" :alt="t('referrals.qr')" width="112" height="112" />
            <div>
              <span>{{ t('referrals.code') }}</span>
              <button :aria-label="t('referrals.copyCode')" @click="copy(data.code || '')">
                {{ data.code }} <Icon name="copy" size="sm" />
              </button>
            </div>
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
              class="btn btn-secondary btn-sm referral-refresh-button"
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
    <BaseDialog :show="rules" :title="t('referrals.rules')" width="wide" @close="rules = false">
      <div class="reward-rules divide-y divide-gray-200 text-sm leading-6 text-gray-700 dark:divide-dark-700 dark:text-gray-300">
        <section>
          <h4>{{ t('referrals.rewardRules.rewardTitle') }}</h4>
          <div>
            <p v-html="ruleHtml('referrals.rewardRules.reward')"></p>
            <p v-html="ruleHtml('referrals.rewardRules.scope')"></p>
          </div>
        </section>
        <section>
          <h4>{{ t('referrals.rewardRules.bindingTitle') }}</h4>
          <div>
            <dl>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.inviter') }}</dt>
                <dd>
                  <p v-html="ruleHtml('referrals.rewardRules.qualify')"></p>
                  <p v-html="ruleHtml('referrals.rewardRules.refundEligibility')"></p>
                </dd>
              </div>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.friend') }}</dt>
                <dd>
                  <p v-html="ruleHtml('referrals.rewardRules.binding')"></p>
                  <p v-html="ruleHtml('referrals.rewardRules.bindingLimit')"></p>
                </dd>
              </div>
            </dl>
            <p v-html="ruleHtml('referrals.rewardRules.restrictions')"></p>
          </div>
        </section>
        <section>
          <h4>{{ t('referrals.rewardRules.timingTitle') }}</h4>
          <div>
            <p v-html="ruleHtml('referrals.rewardRules.purchase')"></p>
            <dl>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.used') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.firstUse')"></dd>
              </div>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.unused') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.afterWeek')"></dd>
              </div>
            </dl>
          </div>
        </section>
        <section>
          <h4>{{ t('referrals.rewardRules.claimTitle') }}</h4>
          <div>
            <p v-html="ruleHtml('referrals.rewardRules.deadline')"></p>
            <dl>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.single') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.automatic')"></dd>
              </div>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.multiple') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.choose')"></dd>
              </div>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.none') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.renew')"></dd>
              </div>
            </dl>
            <p v-html="ruleHtml('referrals.rewardRules.expiry')"></p>
            <p class="rule-example tabular-nums" v-html="ruleHtml('referrals.rewardRules.example')"></p>
          </div>
        </section>
        <section>
          <h4>{{ t('referrals.rewardRules.refundTitle') }}</h4>
          <div>
            <p v-html="ruleHtml('referrals.rewardRules.eligibility')"></p>
            <dl>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.friendRefundTitle') }}</dt>
                <dd>
                  <p v-html="ruleHtml('referrals.rewardRules.friendRefund')"></p>
                  <p v-html="ruleHtml('referrals.rewardRules.repurchase')"></p>
                </dd>
              </div>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.ownRefundTitle') }}</dt>
                <dd>
                  <p v-html="ruleHtml('referrals.rewardRules.ownRefund')"></p>
                  <p v-html="ruleHtml('referrals.rewardRules.reclaim')"></p>
                </dd>
              </div>
            </dl>
          </div>
        </section>
      </div>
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
const data = ref<ReferralDashboard>()
const page = ref(1)
const busy = ref(false)
const search = ref('')
const qr = ref('')
const code = ref('')
const rules = ref(false)
const claiming = ref<ReferralEntry | null>(null)
const selected = ref<number>()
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
watch(link, async url => {
  qr.value = url ? await QRCode.toDataURL(url, { margin: 3, width: 280, color: { dark: '#112b30' } }) : ''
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
.reward-rules section { @apply grid gap-2 py-5 first:pt-0 last:pb-0 md:grid-cols-[8rem_minmax(0,1fr)] md:gap-6; }
.reward-rules h4 { @apply text-base font-semibold text-gray-900 dark:text-white; }
.reward-rules section > div { @apply space-y-3; }
.reward-rules dl { @apply space-y-2; }
.reward-rules .rule-row { @apply grid items-start gap-x-5 border-t border-gray-200/80 py-2.5 first:border-t-0 first:pt-0 dark:border-dark-700/80 sm:grid-cols-[7rem_minmax(0,1fr)]; }
.reward-rules dt { @apply font-semibold; color: var(--rule-accent); }
.reward-rules dd { @apply min-w-0 space-y-1 text-gray-700 dark:text-gray-200; }
.reward-rules strong { @apply font-bold; color: var(--rule-accent); }
.reward-rules dd p + p { @apply mt-1.5; }
.reward-rules .rule-example { @apply text-gray-500 dark:text-gray-400; }
.referral-refresh-button { @apply h-10 w-10 justify-center p-0; color: var(--reward-accent); border-color: color-mix(in srgb, var(--reward-accent) 48%, var(--line)); background: color-mix(in srgb, var(--reward-accent) 7%, transparent); }
.referral-refresh-button:hover:enabled { background: color-mix(in srgb, var(--reward-accent) 15%, transparent); border-color: var(--reward-accent); }
.referrals, .choice, .referral-confirm { --reward-accent: #5b8fc5; --rule-accent: #4d82b9; }
.dark .referrals, .dark .choice, .dark .referral-confirm { --reward-accent: #acd3fb; --rule-accent: #acd3fb; }
.referrals {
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
.pass { display: grid; grid-template-columns: 1fr 15rem; overflow: hidden; border-radius: 1.25rem; color: var(--pass-text); background: var(--pass-surface); border: 1px solid var(--pass-border); }
.pass-waiting { grid-template-columns: minmax(0, 1fr); }
.pass-main { min-width: 0; padding: clamp(1.25rem, 3vw, 2.25rem); background: radial-gradient(ellipse at top right, var(--pass-panel), transparent 70%); }
.pass h2 { font-size: clamp(1.24rem, 2vw, 1.7rem); font-weight: 700; line-height: 1.4; }
.link-bar { display: flex; gap: .5rem; padding: .35rem; border: 1px solid color-mix(in srgb, var(--pass-border) 75%, transparent); border-radius: .85rem; background: var(--pass-link-bg); margin: 1.45rem 0 .9rem; }
.link-bar input { text-overflow: ellipsis; flex: 1; min-width: 0; padding: 0 .5rem; color: var(--pass-text); font-size: .94rem; background: transparent; border: none; }
.link-bar button, .stub button { display: inline-flex; align-items: center; gap: .5rem; font-weight: 600; }
.link-bar button { padding: .65rem 1rem; border: 1px solid color-mix(in srgb, var(--reward-accent) 55%, var(--pass-border)); border-radius: .6rem; color: #10243d; background: var(--reward-accent); font-size: .88rem; }
.link-bar button:hover { background: color-mix(in srgb, var(--reward-accent) 82%, white); }
.pass-summary { color: var(--pass-muted); }
.pass-tool, .stub button { color: var(--reward-accent); }
.pass-tool:hover, .stub button:hover { color: var(--reward-accent); }
.pass-tool:hover, .stub button:hover { text-decoration: underline; text-underline-offset: .28rem; }
.stub { display: flex; align-items: center; justify-content: center; flex-direction: column; gap: 1rem; background: var(--pass-panel); border-left: 2px dashed var(--pass-border); padding: 1.25rem; color: var(--pass-text); text-align: center; }
.stub img { border-radius: .6rem; }
.stub span { display: block; font-size: .8rem; color: var(--pass-muted); }
.stub button { max-width: 100%; overflow-wrap: anywhere; margin-top: .35rem; letter-spacing: .05em; }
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
@media(max-width: 780px) {
  .pass { grid-template-columns: minmax(0, 1fr); }
  .stub { flex-direction: row-reverse; border: 0; border-top: 2px dashed var(--pass-border); justify-content: space-between; text-align: left; }
  .stub img { width: 82px; }
  .metrics div { padding: 0 .75rem; }
  .metrics dd { font-size: 1.03rem; }
  table:not(.audit) thead { display: none; }
  table:not(.audit) tr { display: grid; grid-template-columns: 1fr auto; padding: 1rem; border-top: 1px solid var(--line); gap: .45rem; }
  table:not(.audit) td { padding: 0; border: 0; white-space: normal; overflow-wrap: anywhere; }
  table:not(.audit) td:nth-child(2) { grid-column: 1; grid-row: 2; }
  table:not(.audit) td:nth-child(3),table:not(.audit) td:nth-child(4) { text-align: right; }
  table:not(.audit) td:last-child { grid-column: 1/-1; }
}
@media(max-width: 640px) {
  .reward-rules .rule-row { display: block; padding-block: .6rem; }
  .reward-rules dt { margin-bottom: .2rem; }
}
</style>
