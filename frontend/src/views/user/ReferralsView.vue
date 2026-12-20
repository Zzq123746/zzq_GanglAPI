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
        <section v-else-if="data.enabled" class="referral-hero" :class="{ 'referral-hero-waiting': !link }">
          <div v-if="link" class="qr-ticket" :aria-label="t('referrals.qr')">
            <div class="qr-ticket-paper">
              <img v-if="qr" :src="qr" :alt="t('referrals.qr')" width="176" height="176" />
              <div v-else class="qr-ticket-placeholder" aria-hidden="true"></div>
              <button type="button" class="qr-save" :disabled="!qr" @click="downloadQr">
                <Icon name="download" size="sm" />{{ t('referrals.saveQr') }}
              </button>
            </div>
          </div>
          <div class="referral-hero-main">
            <h2>
              <span>{{ t('referrals.headlineLead') }}</span>
              <span class="hero-accent">{{ t('referrals.headlineAccent') }}</span>
            </h2>
            <template v-if="!link">
              <p class="hero-waiting-copy">{{ t('referrals.inviteEligibility') }}</p>
              <button type="button" class="referral-rules-link mt-4" aria-haspopup="dialog" @click="rules = true">
                {{ t('referrals.rules') }} <Icon name="arrowUpRight" size="xs" />
              </button>
            </template>
            <template v-else>
              <div class="referral-code-row">
                <span>{{ t('referrals.code') }}</span>
                <button type="button" class="referral-code-copy" :aria-label="t('referrals.copyCode')" @click="copy(data.code || '')">
                  <strong>{{ data.code }}</strong><Icon name="copy" size="sm" />
                </button>
                <span class="referral-code-divider" aria-hidden="true"></span>
                <button type="button" class="referral-rules-link" aria-haspopup="dialog" @click="rules = true">
                  {{ t('referrals.rules') }} <Icon name="arrowUpRight" size="xs" />
                </button>
              </div>
              <div class="referral-actions">
                <div class="referral-link-group">
                  <button type="button" @click="copy(link)"><Icon name="link" size="sm" />{{ t('referrals.copyLink') }}</button>
                  <a :href="link" target="_blank" rel="noopener noreferrer">{{ t('referrals.viewInvite') }}</a>
                </div>
                <button type="button" class="referral-copy-text" @click="copy(t('referrals.share', { site: app.siteName, link }))">
                  <Icon name="document" size="sm" />{{ t('referrals.copyText') }}
                </button>
              </div>
            </template>
          </div>
          <div v-if="link" class="reward-art" aria-hidden="true">
            <span class="reward-art-spark reward-art-spark-one">✦</span>
            <span class="reward-art-spark reward-art-spark-two">✦</span>
            <span class="reward-art-orbit reward-art-orbit-one"></span>
            <span class="reward-art-orbit reward-art-orbit-two"></span>
            <img class="reward-art-image" :src="rewardArtUrl" alt="" />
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
      <div class="reward-rules">
        <section>
          <h4>{{ t('referrals.rewardRules.rewardTitle') }}</h4>
          <div>
            <article class="rule-callout">
              <p v-html="ruleHtml('referrals.rewardRules.rewardLead')"></p>
              <small v-html="ruleHtml('referrals.rewardRules.rewardNote')"></small>
            </article>
            <dl>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.awardFrequencyTitle') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.awardFrequency')"></dd>
              </div>
            </dl>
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
              <div class="rule-row binding-limit-row">
                <dt>{{ t('referrals.rewardRules.bindingLimitTitle') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.restrictions')"></dd>
              </div>
            </dl>
          </div>
        </section>
        <section>
          <h4>{{ t('referrals.rewardRules.timingTitle') }}</h4>
          <div>
            <dl>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.purchaseTitle') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.purchase')"></dd>
              </div>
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
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.expiryTitle') }}</dt>
                <dd>
                  <p v-html="ruleHtml('referrals.rewardRules.expiry')"></p>
                  <aside class="rule-example tabular-nums" v-html="ruleHtml('referrals.rewardRules.example')"></aside>
                </dd>
              </div>
            </dl>
          </div>
        </section>
        <section>
          <h4>{{ t('referrals.rewardRules.refundTitle') }}</h4>
          <div>
            <dl>
              <div class="rule-row">
                <dt>{{ t('referrals.rewardRules.eligibilityTitle') }}</dt>
                <dd v-html="ruleHtml('referrals.rewardRules.eligibility')"></dd>
              </div>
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
function downloadQr() {
  if (!qr.value || !data.value?.code) return
  const anchor = document.createElement('a')
  anchor.href = qr.value
  anchor.download = `${app.siteName || 'referral'}-${data.value.code}.png`
  anchor.click()
}
watch(link, async url => {
  qr.value = url ? await QRCode.toDataURL(url, { margin: 3, width: 280, color: { dark: '#142b45' } }) : ''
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
:global(.modal-content:has(.reward-rules)) { width: min(100%, 1000px); max-width: 1000px; max-height: 94vh; padding: 0; overflow: hidden; background: #1d293b; color: #ced8e6; border: 1px solid #37475d; border-radius: 18px; box-shadow: 0 22px 70px rgb(6 13 25 / 44%); font-family: var(--experience-font, "Microsoft YaHei UI", sans-serif); }
:global(.modal-content:has(.reward-rules) .modal-header) { padding: 17px 30px; border-color: #36465c; background: transparent; }
:global(.modal-content:has(.reward-rules) .modal-title) { color: #f6f9ff; font-size: 21px; }
:global(.modal-content:has(.reward-rules) .modal-header button) { color: #adbed3; background: transparent; }
:global(.modal-content:has(.reward-rules) .modal-header button:hover) { color: #fff; background: rgb(255 255 255 / 8%); }
:global(.modal-content:has(.reward-rules) .modal-body) { min-height: 0; max-height: calc(94vh - 76px); padding: 0; overflow-y: auto; scrollbar-color: #485970 transparent; scrollbar-width: thin; }
.reward-rules { min-width: 0; color: #ced8e6; font-size: 15px; line-height: 1.75; }
.reward-rules section { display: grid; grid-template-columns: 15% minmax(0, 1fr); column-gap: 20px; padding: 23px 30px; }
.reward-rules section + section { border-top: 1px solid #344359; }
.reward-rules h4 { margin: 0; color: #f6f9ff; font-size: 17px; line-height: 26px; font-weight: 700; }
.reward-rules section:first-child h4 { padding-top: 11px; }
.reward-rules section > div { min-width: 0; }
.reward-rules p { margin: 0; }
.reward-rules dl { display: grid; grid-template-columns: minmax(0, 1fr); row-gap: 12px; column-gap: 16px; margin: 0; }
.reward-rules .rule-row { display: grid; grid-template-columns: 6em minmax(0, 1fr); grid-column: 1 / -1; column-gap: 16px; align-items: start; }
.reward-rules dt { color: #b5cae6; font-weight: 600; }
.reward-rules dd { min-width: 0; color: #ced8e6; overflow-wrap: anywhere; text-wrap: pretty; }
.reward-rules strong { color: #8ee6d1; font-weight: 700; }
.reward-rules dd p + p { margin-top: 6px; }
.reward-rules .rule-callout { margin-bottom: 15px; padding: 10px 16px; border-left: 3px solid #74dcc6; border-radius: 4px 9px 9px 4px; color: #edf7fa; background: #233b46; font-size: 16px; }
.reward-rules .rule-callout strong { font-family: Arial, sans-serif; font-size: 24px; vertical-align: -2px; }
.reward-rules small { display: block; color: #adbed2; font-size: 14px; }
.reward-rules .rule-example { margin-top: 9px; padding: 10px 14px; border-radius: 8px; color: #b9c9de; background: #162235; font-size: 14px; font-variant-numeric: tabular-nums; }
.referral-refresh-button { justify-content: center; }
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
.referral-hero { --hero-text: #f4f7ff; --hero-muted: #a1b1c7; --hero-border: #31445f; --hero-accent: #acd3fb; display: grid; grid-template-columns: minmax(10.5rem, 13rem) minmax(0, 1fr) minmax(17rem, .82fr); min-height: 20rem; overflow: hidden; border: 1px solid var(--hero-border); border-radius: 1.45rem; color: var(--hero-text); background: radial-gradient(ellipse at 86% 20%, #263b5d 0%, transparent 42%), linear-gradient(135deg, #18263d 0%, #111d31 100%); box-shadow: 0 1.25rem 3rem rgb(5 14 29 / 0.18); }
.referral-hero-waiting { grid-template-columns: minmax(0, 1fr); }
.referral-hero-main { min-width: 0; align-self: center; padding: clamp(2rem, 4vw, 3.75rem) 0; }
.referral-hero h2 { display: flex; flex-wrap: wrap; gap: .3em; font-size: clamp(2rem, 3.7vw, 3.7rem); font-weight: 800; letter-spacing: -.045em; line-height: 1.12; }
.hero-accent { color: var(--hero-accent); }
.hero-waiting-copy { max-width: 42rem; margin-top: 1.25rem; color: var(--hero-muted); font-size: 1rem; line-height: 1.75; }
.referral-code-row { display: flex; flex-wrap: wrap; align-items: center; gap: .65rem; margin-top: 1.7rem; color: var(--hero-muted); font-size: 1rem; }
.referral-code-copy { display: inline-flex; align-items: center; gap: .45rem; color: var(--hero-text); transition: color .15s ease; }
.referral-code-copy:hover, .referral-rules-link:hover { color: var(--hero-accent); }
.referral-code-copy strong { color: var(--hero-text); letter-spacing: .04em; }
.referral-code-divider { width: 1px; height: 1.25rem; margin: 0 .35rem; background: var(--hero-border); }
.referral-rules-link { display: inline-flex; align-items: center; gap: .25rem; color: var(--hero-muted); transition: color .15s ease; }
.referral-actions { display: flex; flex-wrap: wrap; align-items: center; gap: .75rem; margin-top: 1.8rem; }
.referral-link-group { display: inline-flex; align-items: stretch; overflow: hidden; border: 1px solid color-mix(in srgb, var(--reward-accent) 22%, transparent); border-radius: .7rem; background: var(--reward-accent); color: #10243d; box-shadow: 0 .6rem 1.4rem rgb(87 143 197 / 0.18); }
.referral-link-group button, .referral-link-group a { display: inline-flex; align-items: center; gap: .55rem; min-height: 3rem; padding: .7rem 1.1rem; font-size: .94rem; font-weight: 700; }
.referral-link-group button { border-right: 1px solid rgb(16 36 61 / 0.22); }
.referral-link-group button:hover, .referral-link-group a:hover { background: rgb(255 255 255 / 0.18); }
.referral-copy-text { display: inline-flex; align-items: center; gap: .55rem; min-height: 3rem; padding: .7rem 1.1rem; border: 1px solid var(--hero-border); border-radius: .7rem; color: var(--hero-text); background: rgb(10 20 36 / 0.32); font-size: .94rem; font-weight: 700; }
.referral-copy-text:hover { border-color: var(--hero-accent); color: var(--hero-accent); }
.qr-ticket { display: flex; align-items: center; justify-content: center; padding: 1.5rem; }
.qr-ticket-paper { position: relative; display: flex; width: min(100%, 12.5rem); flex-direction: column; align-items: center; gap: .75rem; padding: 1.15rem 1rem .9rem; border-radius: .6rem; background: #f1f6fd; color: #18304d; box-shadow: .7rem .8rem 0 rgb(112 163 216 / 0.62), 0 1.3rem 2.4rem rgb(4 14 28 / 0.25); transform: rotate(-2deg); }
.qr-ticket-paper::before, .qr-ticket-paper::after { position: absolute; right: .55rem; left: .55rem; height: .4rem; background: radial-gradient(circle, #182b45 0 .11rem, transparent .13rem) 0 50% / .7rem .4rem repeat-x; content: ''; opacity: .8; }
.qr-ticket-paper::before { top: -.2rem; }
.qr-ticket-paper::after { bottom: -.2rem; }
.qr-ticket-paper img, .qr-ticket-placeholder { width: 100%; max-width: 11rem; aspect-ratio: 1; border-radius: .15rem; background: white; object-fit: contain; }
.qr-ticket-placeholder { background: linear-gradient(135deg, #dce9f7, #fff); }
.qr-save { display: inline-flex; align-items: center; gap: .45rem; color: #18304d; font-size: .86rem; font-weight: 700; }
.qr-save:hover:enabled { color: #376d9f; }
.qr-save:disabled { cursor: wait; opacity: .55; }
.reward-art { position: relative; min-height: 20rem; overflow: hidden; }
.reward-art-image { position: absolute; z-index: 2; top: 50%; left: 50%; width: min(100%, 34rem); max-width: none; transform: translate(-50%, -50%) rotate(-3deg); filter: drop-shadow(.08rem .16rem .05rem rgb(3 14 29 / .5)); }
.reward-art-orbit { position: absolute; z-index: 1; top: 52%; left: 50%; width: 125%; height: 46%; border: 1px solid rgb(156 201 244 / .48); border-radius: 50%; transform: translate(-50%, -50%) rotate(-22deg); }
.reward-art-orbit-two { width: 105%; height: 62%; border-color: rgb(156 201 244 / .24); transform: translate(-50%, -50%) rotate(-35deg); }
.reward-art-spark { position: absolute; z-index: 3; color: #e5f3ff; font-size: 2rem; text-shadow: 0 0 .8rem rgb(160 208 255 / .9); }
.reward-art-spark-one { top: 13%; left: 16%; }
.reward-art-spark-two { right: 13%; bottom: 18%; font-size: 1.55rem; }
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
  .referral-hero { grid-template-columns: 10rem minmax(0, 1fr) 15rem; }
  .qr-ticket { padding: 1rem; }
}
@media(max-width: 780px) {
  .referral-hero { grid-template-columns: minmax(0, 1fr); }
  .qr-ticket { justify-content: flex-start; padding: 1.25rem 1.25rem 0; }
  .qr-ticket-paper { width: 11rem; }
  .referral-hero-main { padding: 1.5rem 1.25rem 2.25rem; }
  .referral-hero h2 { font-size: clamp(2rem, 9vw, 3rem); }
  .referral-code-row { margin-top: 1.25rem; }
  .referral-actions { margin-top: 1.25rem; }
  .reward-art { display: none; }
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
  :global(.modal-content:has(.reward-rules)) { width: calc(100% - .5rem); max-height: 95vh; border-radius: 14px; }
  :global(.modal-content:has(.reward-rules) .modal-header) { padding: 14px 17px; }
  :global(.modal-content:has(.reward-rules) .modal-title) { font-size: 19px; }
  .reward-rules section { display: block; padding: 18px 17px; }
  .reward-rules h4 { margin-bottom: 12px; }
  .reward-rules section:first-child h4 { padding-top: 0; }
  .reward-rules .rule-row { grid-template-columns: 5em minmax(0, 1fr); column-gap: 10px; }
  .reward-rules .rule-callout { font-size: 14px; }
  .reward-rules small, .reward-rules .rule-example { font-size: 13px; }
}
</style>
