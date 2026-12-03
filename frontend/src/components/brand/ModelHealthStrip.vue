<template>
  <footer class="model-health" :class="{ 'has-throughput': data?.throughput != null }">
    <template v-if="data">
      <div class="model-metrics">
        <span v-if="data.throughput != null" class="model-throughput" :title="t('homeModels.throughputHint')"><Icon name="chart" size="sm" /><strong>{{ data.throughput.toFixed(1) }} <small>t/s</small></strong></span>
        <span :title="t(data.kind === 'requests' ? 'homeModels.ttftHint' : 'homeModels.probeHint')"><Icon name="clock" size="sm" /><span class="model-latency-label">{{ t(data.kind === 'requests' ? 'homeModels.ttft' : 'homeModels.latency') }}</span><strong>{{ data.latency == null ? '—' : (data.latency / 1000).toFixed(2) + ' s' }}</strong></span>
      </div>
      <div class="model-health-history">
        <time v-if="formattedTime" :datetime="data.updatedAt" :title="formattedTime" class="model-health-time"><span class="time-full">{{ formattedTime }}</span><span class="time-short" aria-hidden="true">{{ shortTime }}</span></time>
        <div class="model-health-bars" :aria-label="t('homeModels.monitorHistory')" role="img">
          <span v-for="(point, index) in data.points" :key="index" :class="`health-${point.state}`" :title="`${formatTime(point.time)} · ${t(`homeModels.health.${point.state}`)}`"></span>
        </div>
        <strong class="model-health-rate" :class="`rate-${rateState}`" :title="rateTitle" :aria-label="rateTitle">{{ rateLabel }}</strong>
      </div>
    </template>
    <div v-else class="model-health-empty"><Icon name="chart" size="sm" /><span>{{ t(emptyKey) }}</span></div>
  </footer>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { HomeModelMonitoring } from '@/utils/homeModelMonitoring'
const props = defineProps<{ data: HomeModelMonitoring | null; emptyKey: string }>()
const { t, locale } = useI18n()
function formatTime(value: string, short = false) {
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return ''
  return new Intl.DateTimeFormat(locale?.value || 'zh-CN', {
    ...(short ? {} : { month: '2-digit', day: '2-digit' } as const),
    hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
  }).format(date)
}
const formattedTime = computed(() => formatTime(props.data?.updatedAt || ''))
const shortTime = computed(() => formatTime(props.data?.updatedAt || '', true))
const rate = computed(() => {
  const value = props.data?.successRate
  return value != null && Number.isFinite(value) && value >= 0 && value <= 100 ? value : null
})
const rateState = computed(() => rate.value == null ? 'unknown' : rate.value >= 95 ? 'healthy' : rate.value >= 80 ? 'warning' : 'critical')
// Truncate at one decimal so 94.99 does not read 95.0 while still using warning.
const rateLabel = computed(() => rate.value == null ? '—' : (Math.floor(rate.value * 10 + 1e-9) / 10).toFixed(1) + '%')
const rateTitle = computed(() => `${t(props.data?.kind === 'requests' ? 'homeModels.success24h' : 'homeModels.availability7d')} · ${rateLabel.value}`)
</script>

<style scoped>
.model-health { --health-green: #087f5b; --health-amber: #98600c; --health-red: #bd3a50; --health-muted: #71829b; margin-top: auto; padding-top: 12px; border-top: 1px solid var(--card-rule); display: flex; align-items: center; gap: 10px; min-width: 0; font-family: var(--card-ui-font, var(--landing-label-font)); font-weight: 400; font-style: normal; letter-spacing: 0; }
.dark .model-health { --health-green: #20d49c; --health-amber: #e2ac56; --health-red: #f07981; --health-muted: #8495af; }
.model-metrics { display: inline-flex; align-items: center; flex: 0 0 auto; gap: 10px; color: var(--card-body); font-size: 11px; white-space: nowrap; }
.model-metrics > span { display: inline-flex; align-items: center; gap: 5px; }
.model-metrics svg { color: var(--landing-accent); width: 13px; height: 13px; flex: 0 0 auto; }
.model-metrics strong { color: var(--card-ink); font-family: var(--card-numeral-font, var(--experience-ui-font)); font-size: 12px; font-weight: 600; font-variant-numeric: tabular-nums; }
.model-metrics small { font-size: 10px; }
.model-health-history { display: flex; align-items: center; justify-content: flex-end; gap: 7px; flex: 1; min-width: 0; margin-left: auto; white-space: nowrap; }
.model-health-time { margin-left: auto; color: var(--card-reference, var(--card-body)); font: 400 10.5px/1.2 Arial, 'Helvetica Neue', sans-serif; font-style: normal; font-variant-numeric: tabular-nums; letter-spacing: .02em; flex: 0 0 auto; }
.time-short { display: none; }
.model-health-bars { flex: 0 1 110px; min-width: 20px; height: 20px; display: flex; align-items: center; gap: 2px; }
.model-health-bars > span { flex: 1 1 0; min-width: 1px; max-width: 4px; height: 17px; border-radius: 3px; background: var(--health-green); }
.model-health-bars > .health-warning { background: var(--health-amber); }
.model-health-bars > .health-critical { background: var(--health-red); }
.model-health-bars > .health-unknown { height: 3px; background: var(--health-muted); opacity: .55; }
.model-health-rate { flex: 0 0 auto; min-width: 43px; text-align: right; color: var(--health-green); font-family: var(--card-numeral-font, var(--experience-ui-font)); font-size: 13px; font-weight: 750; font-variant-numeric: tabular-nums; }
.rate-warning { color: var(--health-amber); }
.rate-critical { color: var(--health-red); }
.rate-unknown { color: var(--health-muted); }
.model-health-empty { display: flex; align-items: center; gap: 7px; color: var(--card-body); font-size: 11px; min-height: 24px; }
.model-health-empty > svg { width: 14px; height: 14px; flex-shrink: 0; }
@container (max-width: 400px) { .model-throughput { display: none !important; } }
@container (max-width: 320px) { .model-latency-label { display: none; } .model-health { gap: 7px; } .model-health-bars { gap: 1.5px; } }
@container (max-width: 260px) { .time-full { display: none; } .time-short { display: inline; } .model-health-history { gap: 5px; } }
</style>
