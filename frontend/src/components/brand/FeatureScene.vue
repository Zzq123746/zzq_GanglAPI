<template>
  <div ref="panel" class="usage-panel" :class="{ 'usage-in-view': inView }">
    <header class="panel-meta">
      <span>{{ t(viewerId ? 'experience.usagePersonal' : 'experience.usageDemo') }}</span>
      <span>{{ t('dashboard.last7Days') }}</span>
    </header>
    <div v-if="status === 'loading'" class="notice" role="status">{{ t('common.loading') }}</div>
    <div v-else-if="status === 'error'" class="notice" role="status">
      {{ t('experience.usageLoadFailed') }}
      <button type="button" @click="attempt++">{{ t('experience.usageRetry') }}</button>
    </div>
    <template v-else>
      <div class="usage-overview">
        <section class="usage-models" :aria-label="t('experience.usageShare')">
          <h3>{{ t('experience.usageShare') }}</h3>
          <div v-if="totalRequests" class="distribution">
            <div class="usage-ring">
              <svg viewBox="0 0 120 120" fill="none" stroke-width="10" aria-hidden="true">
                <circle class="ring-track" cx="60" cy="60" r="51" stroke="var(--landing-surface)" />
                <circle v-for="item in segments" :key="item.key" cx="60" cy="60" r="51"
                  :stroke="item.color" pathLength="100"
                  :stroke-dasharray="Math.max(0, item.percent - (segments.length > 1 ? Math.min(1, item.percent / 3) : 0)) + ' 100'"
                  :stroke-dashoffset="-item.start" transform="rotate(-90 60 60)" />
              </svg>
              <div class="ring-label"><strong>{{ compact(totalRequests) }}</strong><small>{{ t('dashboard.requests') }}</small></div>
            </div>
            <ul class="legend">
              <li v-for="(item, index) in segments" :key="item.key" :style="{ '--item-delay': `${300 + index * 140}ms` }">
                <div class="legend-label">
                  <span class="legend-name"><i :style="{ backgroundColor: item.color }"></i><span class="model-name" :title="item.name">{{ item.name }}</span></span>
                  <strong>{{ percentFormat.format(item.percent / 100) }}</strong>
                </div>
                <span class="legend-track" aria-hidden="true"><span :style="{ width: `${item.percent}%`, backgroundColor: item.color }"></span></span>
              </li>
            </ul>
          </div>
          <div v-else class="empty">{{ t('dashboard.noUsageRecords') }}</div>
        </section>
        <section class="trend" :data-metric="metric" :aria-label="t('dashboard.tokenUsageTrend')">
          <header><h3>{{ t('dashboard.tokenUsageTrend') }}</h3><strong>{{ compact(seriesTotal) }}</strong></header>
          <div class="metric-picker" role="group" :aria-label="t('dashboard.tokenUsageTrend')">
            <button v-for="key in metrics" :key="key" type="button" :data-metric="key" :aria-pressed="metric === key"
              @click="metric = key"><i aria-hidden="true"></i>{{ t('dashboard.' + key) }}</button>
          </div>
          <div :key="metric" class="plot" :aria-label="t('dashboard.' + metric)">
            <svg viewBox="0 0 700 100" preserveAspectRatio="none" aria-hidden="true">
              <path class="grid-line" d="M0 11H700 M0 51H700 M0 91H700" />
              <g class="trace">
                <polyline pathLength="1" :points="points" fill="none" stroke="currentColor" stroke-width="2" vector-effect="non-scaling-stroke" />
              </g>
            </svg>
            <div v-for="(day, index) in series" :key="day.date" class="day" :style="{ '--day-delay': `${280 + index * 110}ms` }">
              <span class="bar" aria-hidden="true" :style="{ height: (day.value / peak * 80) + '%' }"></span>
              <span class="value">{{ compact(day.value) }}</span>
              <time :datetime="day.date">{{ day.date.slice(5).replace('-', '/') }}</time>
            </div>
          </div>
        </section>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useIntersectionObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { getDashboardSnapshotV2, type UsageDashboardSnapshotV2Response } from '@/api/usage'
import { formatDateLocalInput } from '@/utils/format'

const props = defineProps<{ viewerId?: number }>()
const { t, locale } = useI18n()
const panel = ref<HTMLElement>()
const inView = ref(false)
useIntersectionObserver(panel, ([entry]) => {
  inView.value = !!entry?.isIntersecting
}, { threshold: 0.15 })
const metrics = ['input', 'output', 'cache'] as const
const metric = ref<typeof metrics[number]>('input')
const attempt = ref(0)
const status = ref<'ready' | 'loading' | 'error'>('ready')
const snapshot = shallowRef<UsageDashboardSnapshotV2Response>()
const days = ref<string[]>([])
const sampleModels = [
  { model: 'gpt-6-astra', requests: 648 },
  { model: 'claude-sonnet-5-5', requests: 288 },
  { model: 'gemini-4-carbon', requests: 144 },
]
const sample = {
  input: [34000, 51000, 47000, 73000, 68000, 81000, 96000],
  output: [9000, 12000, 11000, 21000, 16000, 25000, 23000],
  cache: [28000, 33000, 21000, 47000, 52000, 39000, 68000],
}

watch([() => props.viewerId, attempt], async ([viewer], _, onCleanup) => {
  const today = new Date()
  days.value = Array.from({ length: 7 }, (_, i) => {
    const day = new Date(today)
    day.setDate(day.getDate() - 6 + i)
    return formatDateLocalInput(day)
  })
  snapshot.value = undefined
  if (!viewer) { status.value = 'ready'; return }
  let current = true
  onCleanup(() => { current = false })
  status.value = 'loading'
  try {
    const result = await getDashboardSnapshotV2({
      start_date: days.value[0], end_date: days.value[6], granularity: 'day',
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone, include_group_stats: false,
    })
    if (current) { snapshot.value = result; status.value = 'ready' }
  } catch {
    if (current) status.value = 'error'
  }
}, { immediate: true })

const models = computed(() => props.viewerId ? snapshot.value?.models ?? [] : sampleModels)
const totalRequests = computed(() => models.value.reduce((sum, item) => sum + item.requests, 0))
const segments = computed(() => {
  const sorted = [...models.value].filter(row => row.requests > 0).sort((a, b) => b.requests - a.requests)
  const rows = sorted.slice(0, 5).map(row => ({ key: 'model-' + row.model, name: row.model, requests: row.requests }))
  const rest = sorted.slice(5).reduce((sum, row) => sum + row.requests, 0)
  if (rest) rows.push({ key: 'others', name: t('dashboard.platformOther'), requests: rest })
  let start = 0
  return rows.map((row, i) => {
    const percent = row.requests / totalRequests.value * 100
    const item = { ...row, percent, start, color: 'var(--series-' + i + ')' }
    start += percent
    return item
  })
})
const series = computed(() => {
  const byDay = new Map((snapshot.value?.trend ?? []).map(day => [day.date, day]))
  return days.value.map((date, i) => {
    if (!props.viewerId) return { date, value: sample[metric.value][i] }
    const day = byDay.get(date)
    const value = day ? { input: day.input_tokens, output: day.output_tokens, cache: day.cache_read_tokens + day.cache_creation_tokens }[metric.value] : 0
    return { date, value }
  })
})
const peak = computed(() => Math.max(1, ...series.value.map(day => day.value)))
const seriesTotal = computed(() => series.value.reduce((sum, day) => sum + day.value, 0))
const points = computed(() => series.value.map((day, i) => (i * 100 + 50) + ',' + (91 - 80 * day.value / peak.value)).join(' '))
const countFormat = computed(() => new Intl.NumberFormat(locale?.value, { notation: 'compact', maximumFractionDigits: 1 }))
const percentFormat = computed(() => new Intl.NumberFormat(locale?.value, { style: 'percent', maximumFractionDigits: 1 }))
const compact = (n: number) => countFormat.value.format(n)
</script>

<style scoped>
.usage-panel {
  position: relative;
  --series-0: #2358bd;
  --series-1: #b43d26;
  --series-2: #865c00;
  --series-3: #7844aa;
  --series-4: #366c3f;
  --series-5: #52647a;
  min-width: 0; padding: clamp(20px, 3vw, 32px); color: var(--landing-ink);
  border: 1px solid var(--landing-line); border-radius: 18px; background: var(--landing-surface);
  box-shadow: 0 14px 38px -32px #0a1d40; font-variant-numeric: tabular-nums;
}
.dark .usage-panel {
  --series-0: #538fff;
  --series-1: #ff7858;
  --series-2: #ffd34e;
  --series-3: #bb92f3;
  --series-4: #91d383;
  --series-5: #92a3ba;
}
.panel-meta, .trend header { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.panel-meta { color: var(--landing-muted); font-size: 13px; margin-bottom: 28px; }
.usage-overview { display: grid; grid-template-columns: minmax(0, .9fr) minmax(0, 1.1fr); gap: 36px; align-items: start; }
.usage-models, .trend { min-width: 0; }
h3 { font-size: 17px; font-weight: 550; }
.distribution { display: grid; grid-template-columns: 150px minmax(0, 1fr); align-items: center; gap: clamp(24px, 2.5vw, 36px); margin-top: 30px; }
.usage-ring { position: relative; width: 100%; max-width: 150px; }
.usage-ring svg { display: block; width: 100%; }
.ring-label { position: absolute; inset: 0; display: grid; align-content: center; text-align: center; }
.ring-label strong, .trend strong { font-size: clamp(18px, 2vw, 25px); line-height: 1.2; }
.ring-label small { margin-top: 5px; font-size: 13px; }
small, time, .empty, .notice { color: var(--landing-muted); }
.legend { display: grid; gap: 18px; min-width: 0; }
.legend li { display: grid; gap: 9px; min-width: 0; font-size: 13px; line-height: 1.6; }
.legend-label { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-width: 0; }
.legend-name { display: inline-flex; align-items: center; gap: 9px; min-width: 0; }
.legend-label strong { flex-shrink: 0; min-width: 4.2ch; text-align: right; color: var(--landing-ink); font-size: 13px; font-weight: 450; font-variant-numeric: tabular-nums; }
.legend i { width: 8px; height: 8px; flex: 0 0 auto; border-radius: 50%; }
.legend-track { display: block; margin-left: 17px; height: 3px; overflow: hidden; border-radius: 4px; background: color-mix(in srgb, var(--landing-line) 40%, transparent); }
.legend-track > span { display: block; height: 100%; border-radius: inherit; transform-origin: left; }
.model-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trend { border-left: 1px solid var(--landing-line); padding-left: 36px; }
[data-metric='input'] { --metric-color: var(--series-0); }
[data-metric='output'] { --metric-color: var(--series-1); }
[data-metric='cache'] { --metric-color: var(--series-2); }
.metric-picker { display: flex; flex-wrap: wrap; gap: 4px; margin: 14px 0 18px; }
.metric-picker button, .notice button { padding: 6px 10px; border-radius: 6px; color: var(--landing-muted); font-size: 13px; }
.metric-picker button { display: inline-flex; align-items: center; gap: 7px; transition: background .2s, color .2s; }
.metric-picker i { width: 6px; height: 6px; border-radius: 50%; background: var(--metric-color); }
.metric-picker button:hover { color: var(--landing-ink); }
.metric-picker button[aria-pressed=true] { background: color-mix(in srgb, var(--metric-color) 14%, transparent); color: var(--metric-color); }
.notice button { background: var(--landing-soft); color: var(--landing-accent); }
.plot { position: relative; display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); padding-bottom: 22px; }
.plot svg { position: absolute; left: 0; top: 18px; width: 100%; height: 132px; color: var(--metric-color); }
.grid-line { stroke: var(--landing-line); stroke-dasharray: 4 5; vector-effect: non-scaling-stroke; }
.day { position: relative; height: 132px; margin-top: 18px; text-align: center; font-size: 12px; }
.value, time { position: absolute; left: 0; right: 0; white-space: nowrap; }
.value { bottom: 100%; } time { top: 100%; }
.bar { position: absolute; bottom: 9%; left: 33%; width: 34%; border-radius: 3px 3px 0 0; background: var(--metric-color); opacity: .22; transform-origin: bottom; }
.panel-meta, .legend, .metric-picker, .ring-label small, .day, .notice {
  font-family: var(--landing-label-font);
  font-weight: 450;
  font-style: normal;
  font-synthesis: none;
  letter-spacing: 0;
}
.notice, .empty { padding: 20px 0; font-size: 14px; }
@media (prefers-reduced-motion: no-preference) {
  .usage-in-view::before {
    content: ''; position: absolute; top: -1px; left: 18px; right: 18px; height: 1px; pointer-events: none;
    background: linear-gradient(90deg, transparent, var(--landing-accent), transparent);
    transform-origin: left; opacity: 0;
    animation: usage-edge 1.8s ease-out;
  }
  .usage-in-view .panel-meta { animation: usage-arrive .8s ease-out backwards; }
  .usage-in-view .usage-models > h3 { animation: usage-arrive .9s ease-out .08s backwards; }
  .usage-in-view .trend > header, .usage-in-view .metric-picker { animation: usage-arrive .9s ease-out .16s backwards; }
  .usage-in-view .empty, .usage-in-view .notice { animation: usage-arrive 1s ease-out .22s backwards; }
  .usage-in-view .usage-ring svg { animation: usage-ring-reveal 1.6s cubic-bezier(.2, .7, .25, 1) .18s backwards; }
  .usage-in-view .ring-label { animation: usage-arrive .85s ease-out .35s backwards; }
  .usage-in-view .legend li { animation: usage-arrive .9s ease-out var(--item-delay) backwards; }
  .usage-in-view .legend-track > span { animation: usage-share 1.1s cubic-bezier(.22, 1, .36, 1) var(--item-delay) backwards; }
  .usage-in-view .trace polyline { stroke-dasharray: 1; animation: usage-draw 1.9s cubic-bezier(.4, 0, .2, 1) .18s backwards; }
  .usage-in-view .bar { animation: usage-grow 1.2s cubic-bezier(.2, .7, .25, 1) var(--day-delay) backwards; }
  .usage-in-view .value, .usage-in-view time { animation: usage-arrive .8s ease-out var(--day-delay) backwards; }
}
@keyframes usage-arrive { from { opacity: 0; translate: 0 24px; } to { opacity: 1; translate: 0 0; } }
@keyframes usage-grow { from { transform: scaleY(0); } to { transform: scaleY(1); } }
@keyframes usage-share { from { transform: scaleX(0); } to { transform: scaleX(1); } }
@keyframes usage-draw { from { stroke-dashoffset: 1; } to { stroke-dashoffset: 0; } }
@keyframes usage-ring-reveal { from { opacity: 0; transform: rotate(-110deg) scale(.65); } to { opacity: 1; transform: rotate(0) scale(1); } }
@keyframes usage-edge { from { opacity: 0; transform: scaleX(0); } 40% { opacity: .8; } to { opacity: 0; transform: scaleX(1); } }
@media (prefers-reduced-motion: reduce) { .metric-picker button { transition: none; } }
@media (max-width: 900px) {
  .usage-overview { grid-template-columns: 1fr; gap: 28px; }
  .trend { padding-left: 0; border-left: 0; border-top: 1px solid var(--landing-line); padding-top: 24px; }
  .distribution { grid-template-columns: 130px minmax(0, 1fr); gap: 28px; }
}
@media (max-width: 600px) {
  .distribution { grid-template-columns: 88px minmax(0, 1fr); gap: 18px; margin-top: 24px; }
  .legend { gap: 16px; }
  .legend li { font-size: 12px; gap: 7px; }
  .legend-label { gap: 8px; }
  .legend-name { gap: 6px; }
  .legend-label strong { font-size: 12px; }
  .legend-track { margin-left: 14px; }
  .ring-label strong { font-size: 21px; }
  .ring-label small { font-size: 11px; }
  .day { font-size: 11px; }
}
@media (max-width: 360px) {
  .distribution { grid-template-columns: minmax(0, 1fr); gap: 22px; }
  .usage-ring { width: 112px; justify-self: center; }
}
</style>
