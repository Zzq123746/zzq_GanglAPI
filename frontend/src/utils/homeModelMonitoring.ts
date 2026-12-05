import type { ModelPlazaGroup } from '@/api/modelPlaza'
import type { UserMonitorView } from '@/api/channelMonitor'
import type { MonitorMatrixResponse, MonitorMetric, MonitorHealth } from '@/api/channelMonitorV2'

export interface HomeModelMonitoring {
  latency: number | null
  throughput: number | null
  outputSpeed?: number | null
  speedTestEnabled?: boolean
  successRate: number | null
  kind: 'requests' | 'probes'
  updatedAt: string
  points: Array<{ time: string; state: 'healthy' | 'warning' | 'critical' | 'unknown' }>
}

const numberOrNull = (value: unknown) => typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : null
const modelID = (value: string) => value.trim().toLowerCase()
type MonitoringGroup = Pick<ModelPlazaGroup, 'id' | 'name' | 'platform'>

function matchingProbes(model: string, group: MonitoringGroup, probes: UserMonitorView[], platform: string) {
  const matching = probes.filter(item => modelID(item.primary_model) === modelID(model) && item.provider === platform
    && (item.public_on_homepage === true || (item.visible_group_ids !== undefined ? item.visible_group_ids.includes(group.id)
      : item.share_with_subscription_groups === true || item.group_name.trim() === group.name.trim())))
  // Prefer a group's dedicated probe over a shared pool probe if both exist.
  const dedicated = matching.filter(item => !item.share_with_subscription_groups && !item.public_on_homepage)
  return dedicated.length ? dedicated : matching
}
function hasSamples(metrics: MonitorMetric, health: MonitorHealth): boolean {
  return metrics.request_count > 0 || metrics.rpm > 0 || metrics.tpm > 0 || (health.overall !== 'unknown' && health.overall != null)
}

/** Keep monitoring scoped to the very same public group used to quote the price. */
export function homeModelMonitoring(
  model: string, group: MonitoringGroup | null, matrix: MonitorMatrixResponse | null,
  probes: UserMonitorView[], hideThroughput = true, modelPlatform?: string,
): HomeModelMonitoring | null {
  if (!group) return null
  const platform = modelPlatform || group.platform
  const row = matrix?.items.find(item => item.group_id === group.id && modelID(item.model || '') === modelID(model) && item.platform === platform)
  if (row && hasSamples(row.metrics, row.health)) {
    const error = numberOrNull(row.metrics.error_rate)
    const tpm = numberOrNull(row.metrics.tpm)
    return {
      latency: numberOrNull(row.metrics.ttft?.p50_ms),
      throughput: !hideThroughput && tpm != null ? tpm / 60 : null,
      successRate: error != null && error <= 1 ? (1 - error) * 100 : null,
      kind: 'requests',
      updatedAt: matrix?.coverage.data_through || '',
      points: [...row.buckets].sort((a, b) => a.bucket_start.localeCompare(b.bucket_start)).slice(-24).map(bucket => ({
        time: bucket.bucket_start, state: hasSamples(bucket.metrics, bucket.health) ? bucket.health.overall : 'unknown',
      })),
    }
  }
  const matches = matchingProbes(model, group, probes, platform)
  // Name-only matching is ambiguous when more than one probe monitors the same group/model.
  if (matches.length !== 1 || !matches[0].timeline?.length) return null
  const probe = matches[0]
  const points = [...probe.timeline].sort((a, b) => a.checked_at.localeCompare(b.checked_at)).slice(-24)
  const rate = numberOrNull(probe.availability_7d)
  return {
    latency: numberOrNull(probe.primary_latency_ms), throughput: null,
    speedTestEnabled: probe.speed_test_enabled === true,
    outputSpeed: probe.speed_test_enabled === true && probe.output_speed
      && Date.parse(probe.output_speed.expires_at) > Date.now()
      && probe.output_speed.sample_count > 0
      && numberOrNull(probe.output_speed.tokens_per_second) !== null && probe.output_speed.tokens_per_second > 0
      ? probe.output_speed.tokens_per_second : null,
    successRate: rate != null && rate <= 100 ? rate : null, kind: 'probes',
    updatedAt: points.at(-1)?.checked_at || '',
    points: points.map(point => ({ time: point.checked_at, state: point.status === 'operational' ? 'healthy' : point.status === 'degraded' ? 'warning' : point.status === 'failed' || point.status === 'error' ? 'critical' : 'unknown' })),
  }
}

/** Explain missing samples without borrowing another group's/model's health. */
export function homeModelMonitoringEmptyKey(
  model: string, group: MonitoringGroup | null, probes: UserMonitorView[],
  mode: 'v1' | 'v2', modelPlatform?: string,
): string {
  if (mode === 'v2') return 'homeModels.monitorAwaitingTraffic'
  if (!group) return 'homeModels.noMonitorData'
  if (!probes.length) return 'homeModels.monitorNotConfigured'
  const platform = modelPlatform || group.platform
  const matches = matchingProbes(model, group, probes, platform)
  if (matches.length > 1) return 'homeModels.monitorAmbiguous'
  if (matches.length === 1) return 'homeModels.monitorAwaitingCheck'
  if (probes.some(item => item.provider === platform && modelID(item.primary_model) === modelID(model))) {
    return 'homeModels.monitorGroupMismatch'
  }
  if (probes.some(item => item.provider === platform && item.group_name.trim() === group.name.trim()
    && item.extra_models?.some(extra => modelID(extra.model) === modelID(model)))) {
    return 'homeModels.monitorExtraModel'
  }
  return 'homeModels.monitorModelNotConfigured'
}
