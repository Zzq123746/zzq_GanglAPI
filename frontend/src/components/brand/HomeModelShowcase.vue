<template>
  <section id="models" ref="catalogSection" class="home-models" tabindex="-1" :aria-labelledby="`${id}-heading`">
    <header class="models-heading">
      <div class="models-intro">
        <h2 :id="`${id}-heading`">{{ t('homeModels.title') }}</h2>
        <p>{{ t('homeModels.intro') }}</p>
      </div>
      <RouterLink to="/docs/quickstart" class="models-link">
        {{ t('homeModels.integration') }}<Icon name="arrowRight" size="sm" />
      </RouterLink>
    </header>

    <div class="models-toolbar">
      <div class="models-filters" role="group" :aria-label="t('homeModels.filterLabel')">
        <button
          v-for="family in families"
          :key="family"
          type="button"
          :aria-pressed="selectedFamily === family"
          @click="selectFamily(family)"
        >{{ t(`homeModels.families.${family}`) }}</button>
      </div>
      <label class="models-search" :for="`${id}-search`">
        <Icon name="search" size="sm" aria-hidden="true" />
        <input
          :id="`${id}-search`"
          v-model="query"
          type="search"
          :aria-label="t('homeModels.searchLabel')"
          :placeholder="t('homeModels.searchPlaceholder')"
        />
      </label>
    </div>
    <p class="models-count" role="status">{{ t('homeModels.count', { count: cards.length }, cards.length) }}</p>

    <div v-if="cards.length" :key="selectedFamily" ref="cardsGrid" class="models-grid" :class="{ 'cards-dealing': cardsInView }">
      <div v-for="(card, index) in cards" :key="card.key" class="model-card-slot"
        :class="{ 'tier-open': openTier?.model === card.key }"
        :style="{ '--deal-delay': `${Math.min(index * 140, 700)}ms`, '--held-translate': openTier?.model === card.key ? openTier.translate : undefined }">
        <article class="model-card" :class="{ 'deal-settled': settledCards.has(card.key) }" :data-model-id="card.id" :data-model-key="card.key"
          @focusin="settleCard(card.key)" @animationend.self="settleCard(card.key)">
          <div class="model-card-heading">
            <span class="model-mark" :class="`model-mark-${card.family}`" aria-hidden="true">
              <img v-if="card.family === 'gemini'" src="@/assets/gemini-color.svg" alt="" width="28" height="28" />
              <ModelIcon v-else :model="card.id" size="28px" />
            </span>
            <div class="model-identity">
              <h3>{{ card.id }}</h3>
              <span class="model-provider">{{ card.provider }}</span>
            </div>
            <button type="button" class="model-copy" :aria-label="t('homeModels.copyId', { model: card.id })"
              :title="t('homeModels.copyId', { model: card.id })" @click="copyToClipboard(card.id)">
              <Icon name="copy" size="sm" />
            </button>
          </div>
          <div class="model-value-line">
            <span v-if="card.savingsPercent != null" class="model-discount" :title="t('homeModels.comparisonHint')">
              <Icon name="trendingDown" size="sm" aria-hidden="true" />{{ t('homeModels.savingsPercent', { percent: card.savingsPercent }) }}
            </span>
            <span v-else-if="card.quote && !card.hasSitePricing" class="model-price-unlisted">{{ t('homeModels.unlisted') }}</span>
            <span v-else class="model-billing-basis">{{ t('homeModels.payForUsage') }}</span>
          </div>
          <div class="model-price-section">
            <template v-if="card.quote">
              <div class="model-price-heading">
                <span>{{ t('homeModels.priceLabel') }}</span>
                <span class="model-site-heading">{{ t('homeModels.sitePrice') }}</span>
                <span class="model-reference-heading">{{ t('homeModels.officialPrice') }}</span>
              </div>
              <dl class="model-prices" :aria-label="`${card.id} · ${t('homeModels.priceLabel')}`"
                :title="card.quote.comparisonContext && homeModelContextRange(card.quote.comparisonContext.minTokens, card.quote.comparisonContext.maxTokens)">
                <div v-for="row in card.quote.rows" :key="row.key" class="model-price-row">
                  <dt>{{ t(`experience.modelPrice_${row.key}`) }}</dt>
                  <dd>
                    <strong class="model-site-price"><span class="sr-only">{{ t('homeModels.sitePrice') }} </span><span class="price-amount">{{ row.price === '-' ? '—' : row.price }}</span></strong>
                    <span class="model-reference-price" :class="{ 'is-discounted': row.officialRatio != null && row.officialRatio < 1 }">
                      <span class="sr-only">{{ t('homeModels.officialPrice') }} </span><span class="price-amount">{{ row.officialPrice ?? '—' }}</span>
                    </span>
                  </dd>
                </div>
              </dl>
            </template>
            <p v-else class="model-price-pending"><span>{{ t('experience.modelsSitePrice') }}</span><strong>{{ t(priceStateKey) }}</strong></p>
          </div>
          <div class="model-card-footer">
            <div class="model-card-terms">
              <div v-if="card.quote?.notes.length || (card.rate != null && card.rate !== 1)" class="model-billing-tags">
                <template v-for="note in card.quote?.notes" :key="note">
                  <ModelTierPopover v-if="note === 'tiered' && card.quote" :model="card.id" :quote="card.quote" @open-change="onTierOpen(card.key, $event)" />
                  <span v-else class="billing-tag" :title="t(`experience.modelNote_${note}`)">{{ t(`homeModels.billing.${note}`) }}</span>
                </template>
                <span v-if="card.rate != null && card.rate !== 1" class="model-rate" :title="t('homeModels.rateHint')">{{ t('homeModels.rateLabel') }} ×{{ card.rate }}</span>
              </div>
              <span v-if="card.quote" class="model-price-unit">{{ t(`experience.modelUnit_${card.quote.unit}`) }}</span>
            </div>
            <ModelHealthStrip :data="monitoringFor(card.id, card.group, card.platform)" :empty-key="monitorEmptyKeyFor(card.id, card.group, card.platform)" />
          </div>
        </article>
      </div>
    </div>
    <div v-else class="models-empty">
      <Icon name="search" size="lg" aria-hidden="true" />
      <p :role="catalogFailed ? 'alert' : 'status'">{{ t(emptyStateKey) }}</p>
      <button v-if="query" type="button" @click="query = ''">{{ t('homeModels.clearSearch') }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useIntersectionObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import ModelIcon from '@/components/common/ModelIcon.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { getHomeModelPricing, type HomePricingGroup } from '@/api/modelPlaza'
import { homeModelContextRange } from '@/utils/homeModelPricing'
import { buildHomeModelCards, type HomeCardFamily } from '@/utils/homeModelCards'
import { useLiveModelCatalog } from '@/composables/useLiveModelCatalog'
import { useAppStore } from '@/stores/app'
import { list as getMonitorProbes, listPublicHomepage, type UserMonitorView } from '@/api/channelMonitor'
import { getMatrix, type MonitorMatrixResponse } from '@/api/channelMonitorV2'
import { homeModelMonitoring, homeModelMonitoringEmptyKey } from '@/utils/homeModelMonitoring'
import ModelHealthStrip from './ModelHealthStrip.vue'
import ModelTierPopover from './ModelTierPopover.vue'
import { homeModelFamilies } from '@/constants/homeModelCatalog'
import '@/styles/card-fonts.css'

const appStore = useAppStore()
const props = defineProps<{ enabled: boolean; viewerId?: number; loginRequired?: boolean }>()
const { t, locale } = useI18n()
const id = useId()
const { copyToClipboard } = useClipboard()
const query = ref('')
const selectedFamily = ref<HomeCardFamily>('gpt')
const catalogSection = ref<HTMLElement>()
const catalogInView = ref(false)
const cardsGrid = ref<HTMLElement>()
const cardsInView = ref(false)
const settledCards = ref(new Set<string>())
const openTier = ref<{ model: string; translate: string } | null>(null)
function settleCard(model: string) { settledCards.value.add(model) }
function onTierOpen(model: string, open: boolean) {
  if (!open) {
    if (openTier.value?.model === model) openTier.value = null
    return
  }
  settleCard(model)
  const card = Array.from(cardsGrid.value?.querySelectorAll<HTMLElement>('.model-card') || []).find(el => el.dataset.modelKey === model)
  // The popup is teleported out of the card. Keep the current lift while its
  // pointer/focus leaves the card so the anchor cannot move under the popup.
  openTier.value = { model, translate: card ? getComputedStyle(card).translate || 'none' : 'none' }
}
watch(cardsGrid, () => {
  cardsInView.value = false
  settledCards.value = new Set()
  openTier.value = null
}, { flush: 'sync' })
useIntersectionObserver(cardsGrid, entries => {
  const entry = entries.find(item => item.target === cardsGrid.value)
  if (entry) {
    cardsInView.value = entry.isIntersecting
    if (!entry.isIntersecting) settledCards.value = new Set()
  }
}, { threshold: 0, rootMargin: '0px 0px -8% 0px' })

useIntersectionObserver(catalogSection, entries => {
  const entry = entries.find(item => item.target === catalogSection.value)
  if (entry) catalogInView.value = entry.isIntersecting
}, { threshold: 0 })

const { data: homePricing, loading: catalogLoading, failed: catalogFailed } = useLiveModelCatalog(
  signal => getHomeModelPricing({ signal }),
  () => [props.viewerId, locale?.value, props.loginRequired],
  () => props.enabled,
  () => catalogInView.value,
)
const monitorSettings = computed(() => appStore.cachedPublicSettings)
const { data: publicMonitoring, loading: publicMonitorLoading } = useLiveModelCatalog(
  signal => listPublicHomepage({ signal }),
  () => [monitorSettings.value?.channel_monitor_mode],
  () => (props.enabled || props.loginRequired === true) && monitorSettings.value?.channel_monitor_enabled === true
    && monitorSettings.value.channel_monitor_mode !== 'v2',
  () => catalogInView.value,
  30_000,
)
const pricedCatalog = computed(() => {
  const priced = buildHomeModelCards(homePricing.value ?? { groups: [] })
  // Public health remains visible when prices require login. These cards expose
  // only models the administrator explicitly published, with no price payload.
  const groups: HomePricingGroup[] = (props.enabled || props.loginRequired) ? (publicMonitoring.value?.items || []).map(item => ({
    id: 0, name: '', platform: item.provider, rate_multiplier: 1, peak_rate_enabled: false,
    image_rate_independent: false, image_rate_multiplier: 1, video_rate_independent: false, video_rate_multiplier: 1,
    models: [{ name: item.primary_model, platform: item.provider, pricing: null }],
  })) : []
  const keys = new Set(priced.map(card => card.key))
  return [...priced, ...buildHomeModelCards({ groups }).filter(card => !keys.has(card.key))]
})
const catalogIds = computed(() => [...new Set(pricedCatalog.value.map(card => card.id))].sort())
const families = computed<HomeCardFamily[]>(() => pricedCatalog.value.some(card => card.family === 'other')
  ? [...homeModelFamilies, 'other'] : [...homeModelFamilies])
const priceStateKey = computed(() => !props.enabled && props.loginRequired ? 'homeModels.loginForPrices'
  : catalogFailed.value ? 'homeModels.priceError' : catalogLoading.value ? 'homeModels.loadingPrices' : 'homeModels.unlisted')
const emptyStateKey = computed(() => !props.enabled ? (props.loginRequired ? 'homeModels.loginForPrices' : 'homeModels.catalogDisabled')
  : catalogFailed.value ? 'homeModels.priceError' : catalogLoading.value ? 'homeModels.loadingPrices'
  : pricedCatalog.value.length ? 'homeModels.noResults' : 'homeModels.catalogEmpty')

// Deleting the last model in a family selects the next available family.
watch(pricedCatalog, (next, previous) => {
  if (next.length && (!previous.length || previous.some(card => card.family === selectedFamily.value))
    && !next.some(card => card.family === selectedFamily.value)) {
    selectedFamily.value = next[0].family
    query.value = ''
  }
  if (openTier.value && !next.some(card => card.key === openTier.value?.model)) openTier.value = null
})

const { data: monitoring, loading: monitorLoading, failed: monitorFailed } = useLiveModelCatalog<{
  matrix: MonitorMatrixResponse | null; probes: UserMonitorView[]
}>(
  async signal => {
    if (monitorSettings.value?.channel_monitor_mode === 'v2') {
      const matrix = await getMatrix({ range: '24h', platforms: [], groupIds: [], models: catalogIds.value }, 'platform_group_model', false, signal)
      return { matrix, probes: [] }
    }
    const result = await getMonitorProbes({ signal })
    return { matrix: null, probes: result.items }
  },
  () => [props.viewerId, monitorSettings.value?.channel_monitor_mode, JSON.stringify(catalogIds.value)],
  () => !!props.viewerId && props.enabled && !!catalogIds.value.length && monitorSettings.value?.channel_monitor_enabled === true,
  () => catalogInView.value,
  30_000,
)
function monitoringFor(model: string, group: HomePricingGroup | null, platform: string) {
  return homeModelMonitoring(model, group, null, publicMonitoring.value?.items || [], true, platform)
    || homeModelMonitoring(model, group, monitoring.value?.matrix || null, monitoring.value?.probes || [], monitorSettings.value?.channel_monitor_hide_throughput !== false, platform)
}
function monitorEmptyKeyFor(model: string, group: HomePricingGroup | null, platform: string) {
  if (publicMonitorLoading.value && !props.viewerId) return 'homeModels.loadingMonitor'
  if (publicMonitoring.value?.items.some(item => item.primary_model === model && item.provider === platform)) return 'homeModels.monitorAwaitingCheck'
  if (!props.viewerId) return 'homeModels.monitorLogin'
  if (!monitorSettings.value?.channel_monitor_enabled) return 'homeModels.monitorDisabled'
  if (monitorLoading.value) return 'homeModels.loadingMonitor'
  if (monitorFailed.value) return 'homeModels.monitorError'
  return homeModelMonitoringEmptyKey(model, group, monitoring.value?.probes || [], monitorSettings.value?.channel_monitor_mode === 'v2' ? 'v2' : 'v1', platform)
}

function selectFamily(family: HomeCardFamily) {
  if (selectedFamily.value === family) return
  selectedFamily.value = family
  query.value = ''
}

const cards = computed(() => {
  const terms = query.value.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean)
  return pricedCatalog.value.filter(card => {
    if (card.family !== selectedFamily.value) return false
    const text = [card.id, card.provider, card.descriptionKey ? t(card.descriptionKey) : '', ...card.tagKeys.map(key => t(key))].join(' ').toLocaleLowerCase()
    return terms.every(term => text.includes(term))
  })
})
</script>

<style scoped>
@font-face {
  font-family: 'Gangl UI Latin';
  src: url('/fonts/manrope-latin.woff2') format('woff2');
  font-style: normal;
  font-weight: 200 800;
  font-display: swap;
}
.home-models { padding: var(--landing-section-space, 96px) 0; scroll-margin-top: 120px; }
.models-heading { display: flex; align-items: end; justify-content: space-between; gap: 24px; margin-bottom: 28px; }
.models-intro { min-width: 0; }
.models-heading h2 { font-size: clamp(28px, 3.5vw, 44px); font-weight: 550; letter-spacing: -.035em; line-height: 1.3; text-wrap: balance; }
.models-heading p { max-width: 620px; margin-top: 14px; color: var(--landing-muted); font-size: 14px; line-height: 1.8; }
.models-link { display: inline-flex; align-items: center; gap: 8px; flex-shrink: 0; font-size: 13px; color: var(--landing-accent); }
.models-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 20px; margin-bottom: 16px; }
.models-filters { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); gap: 6px; }
.models-filters button { min-height: 44px; padding: 8px 14px; border: 1px solid transparent; border-radius: 8px; font-size: 13px; color: var(--landing-muted); transition: color .18s, background .18s; }
.models-filters button[aria-pressed='true'] { color: var(--landing-accent); background: var(--landing-soft); border-color: var(--landing-line); }
.models-filters button:hover { color: var(--landing-ink); background: var(--landing-soft); }
.models-search { display: flex; align-items: center; gap: 9px; min-width: 0; width: 280px; max-width: 100%; margin-left: auto; padding: 9px 12px; border-radius: 8px; border: 1px solid var(--landing-line); background: var(--landing-surface); color: var(--landing-muted); }
.models-search svg { flex-shrink: 0; }
.models-search input { background: transparent; color: var(--landing-ink); font-size: 13px; min-width: 0; width: 100%; border: 0; padding: 0; }
.models-search input::placeholder { color: var(--landing-muted); opacity: .8; }
.models-count { margin-bottom: 18px; text-align: right; color: var(--landing-muted); font-size: 13px; line-height: 1.75; }
.models-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 20px; max-width: 1320px; margin-inline: auto; }
/* The grid slot owns hover; only the inner card moves so its edges cannot retrigger hover. */
.model-card-slot { display: flex; min-width: 0; width: 100%; }
.model-card {
  --card-ui-font: 'Gangl Rounded UI', var(--landing-label-font);
  --card-numeral-font: 'Gangl Rounded Numerals';
  font-family: var(--card-numeral-font), var(--card-ui-font);
  font-synthesis: none;
  flex: 1;
  --card-paper: #fff;
  --card-ink: #192e49;
  --card-body: #3e526c;
  --card-rule: #d6e0ec;
  --card-badge: #edf3fb;
  --card-reference: #5d6e84;
  --card-discount-bg: #dcfce7;
  --card-discount-ink: #12632d;
  --card-discount-border: #86dba0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 0;
  color: var(--card-ink);
  background-color: var(--card-paper);
  border: 1px solid var(--card-rule);
  border-radius: 16px;
  transition: translate .32s cubic-bezier(.22, 1, .36, 1), border-color .24s ease, box-shadow .24s ease;
}
.model-card:focus-within {
  border-color: var(--landing-accent);
  box-shadow: 0 14px 32px -18px #02091670;
}
@media (hover: hover) and (pointer: fine) {
  .model-card-slot:hover .model-card {
    translate: 0 -10px;
    border-color: var(--landing-accent);
    box-shadow: 0 24px 42px -16px #02091699;
  }
}
@media (prefers-reduced-motion: no-preference) {
  .cards-dealing .model-card {
    transform-origin: left bottom;
    animation: model-deal .8s cubic-bezier(.2, .7, .25, 1) var(--deal-delay) backwards;
  }
  /* Keep completion latched for this viewport visit. A :focus-within override
     would remove/re-add the animation every time focus crosses the popup. */
  .cards-dealing .model-card.deal-settled { animation: none; }
}
.model-card-slot.tier-open .model-card { translate: var(--held-translate, none); }
@keyframes model-deal {
  from { opacity: 0; transform: translate(-36px, 54px) rotate(-4deg) scale(.9); }
  to { opacity: 1; transform: translate(0, 0) rotate(0deg) scale(1); }
}
.dark .model-card {
  --card-paper: #101b2d;
  --card-ink: #f4f7fc;
  --card-body: #b2bfd3;
  --card-rule: #293a52;
  --card-badge: #15253b;
  --card-reference: #8e9fbf;
  --card-discount-bg: #094b2a;
  --card-discount-ink: #63f59a;
  --card-discount-border: #208349;
}
.model-card-heading { display: flex; align-items: center; gap: 12px; padding: 22px 24px 0; }
.model-mark { display: grid; place-items: center; flex-shrink: 0; width: 32px; }
.dark .model-mark-gpt :deep(path) { fill: #fff; }
.model-mark-claude :deep(path) { fill: #d97757; }
.model-identity { min-width: 0; flex: 1; }
.model-card h3 { font-family: var(--card-numeral-font); font-weight: 700; font-size: 21px; line-height: 1.35; letter-spacing: -.01em; overflow-wrap: anywhere; }
.model-provider { display: block; margin-top: 4px; color: var(--card-body); font-size: 13px; line-height: 1.5; }
.model-copy { display: grid; align-self: flex-start; place-items: center; width: 32px; height: 32px; flex-shrink: 0; border-radius: 8px; color: var(--card-reference); }
.model-copy:hover { color: var(--card-ink); background: var(--card-badge); }
.model-value-line { display: flex; align-items: center; min-height: 28px; margin: 12px 24px 0; font-size: 12px; line-height: 1.5; }
.model-discount { display: inline-flex; align-items: center; gap: 6px; padding: 4px 10px; border: 1px solid var(--card-discount-border); border-radius: 999px; color: var(--card-discount-ink); background: var(--card-discount-bg); font-weight: 550; white-space: nowrap; }
.model-discount svg { width: 18px; height: 18px; stroke-width: 2; }
.model-billing-basis { color: var(--card-body); }
.model-price-section { --price-columns: minmax(0, .65fr) minmax(0, 1fr) minmax(0, .85fr); min-width: 0; padding: 18px 24px 10px; }
.model-price-heading { display: grid; grid-template-columns: var(--price-columns); gap: 14px; margin-bottom: 7px; color: var(--card-reference); font-size: 12px; line-height: 1.5; }
.model-site-heading, .model-reference-heading { text-align: right; white-space: nowrap; }
.model-site-heading { color: var(--card-body); }
.model-price-unit { margin-left: auto; color: var(--card-reference); font-size: 11px; white-space: nowrap; }
.model-prices { display: grid; margin: 0; font-variant-numeric: tabular-nums; }
.model-price-row { display: grid; grid-template-columns: var(--price-columns); align-items: baseline; gap: 14px; padding: 8px 0; min-width: 0; }
.model-price-row dt { color: var(--card-body); font-size: 14px; line-height: 1.5; }
.model-price-row dd { display: grid; grid-column: 2 / -1; grid-template-columns: minmax(0, 1fr) minmax(0, .85fr); align-items: baseline; gap: 14px; min-width: 0; margin: 0; text-align: right; overflow-wrap: anywhere; }
.model-site-price { max-width: 100%; color: var(--card-ink); font: 600 27px/1.3 var(--card-numeral-font); letter-spacing: -.01em; }
.model-reference-price { color: var(--card-reference); font: 450 13px/1.6 var(--landing-label-font); }
.model-reference-price .price-amount { font-family: var(--card-numeral-font); font-weight: 500; }
.model-reference-price.is-discounted .price-amount { text-decoration: line-through; text-decoration-thickness: 1px; }
.model-price-unlisted { color: var(--card-body); font: 450 12px/1.5 var(--landing-label-font); }
.model-price-pending { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; color: var(--card-body); font-size: 13px; }
.model-price-pending strong { font-weight: 450; }
.model-card-footer { display: grid; container-type: inline-size; align-content: start; gap: 10px; padding: 0 24px 18px; }
.model-card-terms { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; min-height: 28px; }
.model-billing-tags { display: flex; flex-wrap: wrap; align-items: center; gap: 5px 8px; }
.billing-tag { padding: 3px 8px; border: 1px solid var(--card-rule); border-radius: 6px; color: var(--card-body); font-size: 12px; line-height: 1.6; }
.model-billing-tags :deep(.tier-trigger) { border-radius: 6px; padding: 4px 9px; color: var(--card-body); font: 450 12px/1.6 var(--landing-label-font); }
.model-rate { margin-left: auto; color: var(--card-body); font-size: 12px; }
.model-card :deep(.model-health) { margin: 0; border-top: 1px solid var(--card-rule); padding-top: 10px; }
.model-card :deep(.model-health-empty) { font-size: 11px; color: var(--card-reference); }
.model-card :is(.model-price-heading, .model-price-row dt, .model-price-unit, .model-billing-tags, .model-rate, .model-discount, .model-reference-price) { font-family: var(--card-numeral-font), var(--card-ui-font); font-style: normal; }
.models-empty { display: grid; justify-items: center; gap: 16px; padding: 64px 24px; border: 1px dashed var(--landing-line); border-radius: 16px; color: var(--landing-muted); font-size: 14px; }
.models-empty button { color: var(--landing-accent); padding: 8px 16px; text-decoration: underline; text-underline-offset: 4px; }
.models-count, .models-filters button, .models-link, .models-search input, .model-provider,
.model-value-line, .model-price-heading, .model-price-row dt, .model-price-pending,
.billing-tag, .model-rate, .model-price-unit {
  font-family: var(--landing-label-font);
  font-weight: 450;
  font-style: normal;
  letter-spacing: 0;
  font-synthesis: none;
}
.home-models :focus-visible { outline: 2px solid var(--landing-accent); outline-offset: 3px; }
@supports (grid-template-rows: subgrid) {
  @media (min-width: 641px) {
    .model-card-slot, .model-card { display: grid; grid-row: span 4; grid-template-rows: subgrid; row-gap: 0; }
  }
}
@media (min-width: 1360px) {
  .models-grid { width: calc(100% + 64px); max-width: 1384px; margin-inline: -32px; }
}
@media (max-width: 1359px) {
  .models-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); max-width: 1200px; }
}
@media (max-width: 1040px) {
  .models-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); max-width: 792px; }
}
@media (max-width: 700px) {
  .models-grid { grid-template-columns: minmax(0, 1fr); max-width: 384px; gap: 20px; }
}
@media (max-width: 640px) {
  .home-models { scroll-margin-top: 140px; }
  .models-heading { align-items: flex-start; flex-direction: column; gap: 16px; }
  .models-heading h2 { font-size: 28px; }
  .models-heading p { margin-top: 12px; }
  .models-filters { width: 100%; gap: 4px; }
  .models-filters button { padding-inline: 4px; }
  .models-search { width: 100%; }
  .models-search input { font-size: 16px; }
  .model-card-heading { padding: 20px 20px 0; }
  .model-value-line { margin-inline: 20px; }
  .model-price-section { padding: 18px 20px 10px; }
  .model-card-footer { padding: 0 20px 18px; }
}
@media (prefers-reduced-motion: reduce) {
  .model-card, .models-filters button { transition: none; }
  .model-card-slot:hover .model-card { translate: none; }
}
@media (max-width: 380px) {
  .model-site-price { font-size: 23px; }
}
</style>
