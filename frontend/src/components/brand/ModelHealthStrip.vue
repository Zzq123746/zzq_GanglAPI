<template>
  <footer class="model-health">
    <template v-if="data">
      <div class="model-metrics">
        <span v-if="data.throughput != null" :title="t('homeModels.throughputHint')"><Icon name="chart" size="sm" />{{ t('homeModels.throughput') }}<strong>{{ data.throughput.toFixed(1) }} <small>t/s</small></strong></span>
        <span :title="t(data.kind === 'requests' ? 'homeModels.ttftHint' : 'homeModels.probeHint')"><Icon name="clock" size="sm" />{{ t(data.kind === 'requests' ? 'homeModels.ttft' : 'homeModels.latency') }}<strong>{{ data.latency == null ? '—' : (data.latency / 1000).toFixed(2) + ' s' }}</strong></span>
        <time v-if="formattedTime" :datetime="data.updatedAt" :title="data.updatedAt">{{ formattedTime }}</time>
      </div>
      <div class="model-health-history">
        <span class="model-health-window">{{ t(data.kind === 'requests' ? 'homeModels.success24h' : 'homeModels.availability7d') }}</span>
        <div class="model-health-bars" :aria-label="t('homeModels.monitorHistory')" role="img">
          <span v-for="(point, index) in data.points" :key="index" :class="`health-${point.state}`" :title="`${formatTime(point.time)} · ${t(`homeModels.health.${point.state}`)}`"></span>
        </div>
        <strong :class="{ 'health-rate-warning': data.successRate != null && data.successRate < 99 }">{{ data.successRate == null ? '—' : data.successRate.toFixed(1) + '%' }}</strong>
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
  return new Intl.DateTimeFormat(locale?.value || 'zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }).format(date)
}
const formattedTime = computed(() => formatTime(props.data?.updatedAt || ''))
</script>

<style scoped>
.model-health { margin-top: auto; padding-top: 12px; border-top: 1px solid var(--card-rule); font-family: var(--landing-label-font, var(--experience-caption-font)); font-weight: 450; font-style: normal; letter-spacing: 0; }
.model-metrics { display: flex; align-items: center; flex-wrap: wrap; gap: 8px 18px; color: var(--card-body); font-size: 12px; }
.model-metrics > span { display: inline-flex; align-items: center; gap: 6px; }
.model-metrics svg { color: var(--landing-accent); width: 15px; height: 15px; }
.model-metrics strong { color: var(--card-ink); font-size: 13px; font-weight: 500; font-variant-numeric: tabular-nums; }
.model-metrics small { font-size: 12px; }
.model-metrics time { margin-left: auto; font-size: 12px; }
.model-health-history { display: flex; align-items: center; gap: 12px; margin-top: 12px; }
.model-health-window { color: var(--card-body); font-size: 12px; }
.model-health-bars { flex: 1; min-width: 0; height: 22px; display: flex; align-items: center; gap: 3px; }
.model-health-bars > span { flex: 1; max-width: 8px; height: 20px; border-radius: 3px; background: #1b9d78; }
.model-health-bars > .health-warning { background: #c6943b; }
.model-health-bars > .health-critical { background: #d46470; }
.model-health-bars > .health-unknown { height: 4px; background: var(--card-rule); }
.model-health-history > strong { color: #199571; font-size: 15px; font-weight: 600; font-variant-numeric: tabular-nums; }
.dark .model-health-history > strong { color: #55c9a5; }
.model-health-history > .health-rate-warning, .dark .model-health-history > .health-rate-warning { color: #c6943b; }
.model-health-empty { display: flex; align-items: center; gap: 7px; color: var(--card-body); font-size: 12px; min-height: 24px; }
.model-health-empty > svg { width: 15px; height: 15px; flex-shrink: 0; }
@container (max-width: 350px) { .model-metrics time { width: 100%; margin-left: 0; } }
</style>
