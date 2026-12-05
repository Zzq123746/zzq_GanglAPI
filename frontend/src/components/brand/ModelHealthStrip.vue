<template>
  <footer class="model-health">
    <template v-if="data">
      <div class="model-health-history">
        <strong class="model-health-rate" :class="`rate-${rateState}`" :title="rateTitle" :aria-label="rateTitle">
          <template v-if="rate != null">{{ rateLabel.slice(0, -1) }}<small>%</small></template>
          <template v-else>—</template>
        </strong>
        <div class="model-health-bars" :aria-label="t('homeModels.monitorHistory')" role="img">
          <span v-for="(point, index) in data.points" :key="index" :class="`health-${point.state}`" :title="`${formatTime(point.time)} · ${t(`homeModels.health.${point.state}`)}`"></span>
        </div>
      </div>
      <div class="model-metrics">
        <span v-if="data.speedTestEnabled" class="model-output-speed" :title="t('homeModels.outputSpeedHint')" :aria-label="`${t('homeModels.outputSpeed')}: ${data.outputSpeed == null ? '—' : data.outputSpeed.toFixed(1) + ' tok/s'}`">
          <Icon name="trendingUp" size="sm" :stroke-width="1.8" aria-hidden="true" />
          <strong>{{ data.outputSpeed == null ? '—' : data.outputSpeed.toFixed(1) }}<small v-if="data.outputSpeed != null"> tok/s</small></strong>
        </span>
        <span v-if="data.throughput != null" class="model-throughput" :title="t('homeModels.throughputHint')">
          <Icon name="chart" size="sm" aria-hidden="true" /><strong>{{ data.throughput.toFixed(1) }}<small> t/s</small></strong>
        </span>
        <span class="model-latency" :title="t(data.kind === 'requests' ? 'homeModels.ttftHint' : 'homeModels.probeHint')" :aria-label="`${t(data.kind === 'requests' ? 'homeModels.ttft' : 'homeModels.latency')}: ${data.latency == null ? '—' : (data.latency / 1000).toFixed(2) + ' s'}`">
          <Icon name="clock" size="sm" :stroke-width="1.6" aria-hidden="true" />
          <strong>{{ data.latency == null ? '—' : (data.latency / 1000).toFixed(2) }}<small v-if="data.latency != null"> s</small></strong>
        </span>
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
function formatTime(value: string) {
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return ''
  return new Intl.DateTimeFormat(locale?.value || 'zh-CN', {
    month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
  }).format(date)
}
const rate = computed(() => {
  const value = props.data?.successRate
  return value != null && Number.isFinite(value) && value >= 0 && value <= 100 ? value : null
})
const rateState = computed(() => rate.value == null ? 'unknown' : rate.value >= 90 ? 'healthy' : rate.value >= 80 ? 'warning' : 'critical')
// Truncate at one decimal so 89.99 does not read 90.0 while still using warning.
const rateLabel = computed(() => rate.value == null ? '—' : (Math.floor(rate.value * 10 + 1e-9) / 10).toFixed(1) + '%')
const rateTitle = computed(() => `${t(props.data?.kind === 'requests' ? 'homeModels.success24h' : 'homeModels.availability7d')} · ${rateLabel.value}`)
</script>

<style scoped>
@font-face {
  font-family: 'Gangl Health Numerals';
  src: url('/fonts/manrope-latin.woff2') format('woff2');
  font-weight: 200 800;
  font-style: normal;
  font-display: swap;
}
.model-health {
  --health-green: #087f5b;
  --health-amber: #98600c;
  --health-red: #bd3a50;
  --health-muted: #71829b;
  --health-speed: #315c94;
  margin-top: auto;
  padding-top: 12px;
  border-top: 1px solid var(--card-rule);
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  font-family: 'Gangl Health Numerals', var(--card-ui-font, sans-serif);
  font-style: normal;
  font-variant-numeric: tabular-nums;
  font-synthesis: none;
  line-height: 1.4;
}
.dark .model-health {
  --health-green: #20d49c;
  --health-amber: #e2ac56;
  --health-red: #f07981;
  --health-muted: #8495af;
  --health-speed: #b7d4ff;
}
.model-health-history { display: flex; align-items: center; gap: 8px; flex: 1; min-width: 0; white-space: nowrap; }
.model-health-rate {
  display: inline-flex;
  align-items: baseline;
  justify-content: center;
  gap: 1px;
  flex: 0 0 auto;
  min-width: 48px;
  padding: 5px 7px;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 700;
  letter-spacing: -.025em;
  color: var(--health-green);
  background: color-mix(in srgb, currentColor 14%, transparent);
}
.model-health-rate small { font-size: 9px; font-weight: 550; letter-spacing: 0; }
.rate-warning { color: var(--health-amber); }
.rate-critical { color: var(--health-red); }
.rate-unknown { color: var(--health-muted); }
.model-health-bars { display: flex; align-items: center; flex: 1; gap: 2px; min-width: 28px; max-width: 110px; height: 18px; }
.model-health-bars > span { flex: 1; min-width: 0; max-width: 4px; height: 13px; border-radius: 1.5px; background: var(--health-green); }
.model-health-bars > .health-warning { background: var(--health-amber); }
.model-health-bars > .health-critical { background: var(--health-red); }
.model-health-bars > .health-unknown { height: 3px; background: var(--health-muted); opacity: .55; }
.model-metrics { display: inline-flex; align-items: center; flex: 0 0 auto; gap: 12px; padding-left: 12px; border-left: 1px solid var(--card-rule); white-space: nowrap; }
.model-metrics > span { display: inline-flex; align-items: center; gap: 4px; }
.model-metrics svg { width: 12px; height: 12px; flex: 0 0 auto; color: var(--card-reference, var(--card-body)); }
.model-metrics strong { display: inline-flex; align-items: baseline; gap: 2px; color: var(--card-ink); font-size: 12px; font-weight: 600; letter-spacing: -.015em; }
.model-metrics small { color: var(--card-reference, var(--card-body)); font-size: 8px; font-weight: 500; letter-spacing: 0; }
.model-output-speed strong, .model-output-speed svg { color: var(--health-speed); }
.model-health-empty { display: flex; align-items: center; gap: 7px; color: var(--card-body); font-family: var(--card-ui-font, var(--landing-label-font)); font-size: 11px; min-height: 24px; }
.model-health-empty > svg { width: 14px; height: 14px; flex-shrink: 0; }
@container (max-width: 400px) { .model-throughput { display: none !important; } }
@container (max-width: 360px) {
  .model-health { gap: 8px; }
  .model-health-history { gap: 7px; }
  .model-health-rate { padding: 5px 6px; font-size: 12px; }
  .model-health-bars { gap: 1.5px; }
  .model-metrics { gap: 8px; padding-left: 8px; }
  .model-metrics > span { gap: 3px; }
  .model-metrics strong { font-size: 11px; }
  .model-metrics svg { width: 11px; height: 11px; }
}
@container (max-width: 260px) {
  .model-health, .model-metrics { gap: 6px; }
  .model-health-history { gap: 5px; }
  .model-health-bars { gap: 1px; min-width: 24px; }
  .model-health-rate { min-width: 44px; padding-inline: 5px; }
  .model-metrics { padding-left: 6px; }
}
@container (max-width: 230px) { .model-metrics svg { display: none; } }
</style>
