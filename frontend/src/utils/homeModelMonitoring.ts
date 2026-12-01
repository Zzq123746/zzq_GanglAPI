import type { ModelPlazaGroup } from '@/api/modelPlaza'
import type { UserMonitorView } from '@/api/channelMonitor'
import type { MonitorMatrixResponse, MonitorMetric, MonitorHealth } from '@/api/channelMonitorV2'

export interface HomeModelMonitoring {
  latency: number | null
  throughput: number | null
  successRate: number | null
  kind: 'requests' | 'probes'
  updatedAt: string
  points: Array<{ time: string; state: 'healthy' | 'warning' | 'critical' | 'unknown' }>
}

const numberOrNull = (value: unknown) => typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : null
function hasSamples(metrics: MonitorMetric, health: MonitorHealth): boolean {
  return metrics.request_count > 0 || metrics.rpm > 0 || metrics.tpm > 0 || (health.overall !== 'unknown' && health.overall != null)
}

/** Keep monitoring scoped to the very same public group used to quote the price. */
export function homeModelMonitoring(
  model: string, group: Pick<ModelPlazaGroup, 'id' | 'name' | 'platform'> | null, matrix: MonitorMatrixResponse | null,
  probes: UserMonitorView[], hideThroughput = true,
): HomeModelMonitoring | null {
  if (!group) return null
  const row = matrix?.items.find(item => item.group_id === group.id && item.model?.toLowerCase() === model.toLowerCase() && item.platform === group.platform)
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
  const matches = probes.filter(item => item.primary_model.toLowerCase() === model.toLowerCase() && item.group_name === group.name && item.provider === group.platform)
  // Name-only matching is ambiguous when more than one probe monitors the same group/model.
  if (matches.length !== 1 || !matches[0].timeline?.length) return null
  const probe = matches[0]
  const points = [...probe.timeline].sort((a, b) => a.checked_at.localeCompare(b.checked_at)).slice(-24)
  const rate = numberOrNull(probe.availability_7d)
  return {
    latency: numberOrNull(probe.primary_latency_ms), throughput: null,
    successRate: rate != null && rate <= 100 ? rate : null, kind: 'probes',
    updatedAt: points.at(-1)?.checked_at || '',
    points: points.map(point => ({ time: point.checked_at, state: point.status === 'operational' ? 'healthy' : point.status === 'degraded' ? 'warning' : point.status === 'failed' || point.status === 'error' ? 'critical' : 'unknown' })),
  }
}
