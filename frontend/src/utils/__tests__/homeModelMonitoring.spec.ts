import { describe, expect, it } from 'vitest'
import type { ModelPlazaGroup } from '@/api/modelPlaza'
import type { MonitorMatrixResponse } from '@/api/channelMonitorV2'
import type { UserMonitorView } from '@/api/channelMonitor'
import { homeModelMonitoring, homeModelMonitoringEmptyKey } from '../homeModelMonitoring'

const group = { id: 1, name: 'Standard', platform: 'openai' } as ModelPlazaGroup
function matrix() {
  const metrics = { request_count: 0, rpm: 0, tpm: 600, error_rate: .02, ttft: { p50_ms: 1200 } }
  return { coverage: { data_through: '2026-11-25T10:00:00Z' }, items: [{ group_id: 1, model: 'gpt-6-astra', platform: 'openai', metrics, health: { overall: 'healthy' }, buckets: [
    { bucket_start: '2026-11-25T10:00:00Z', metrics, health: { overall: 'healthy' } },
    { bucket_start: '2026-11-25T09:00:00Z', metrics: { ...metrics, tpm: 0 }, health: { overall: 'unknown' } },
  ] }] } as unknown as MonitorMatrixResponse
}

describe('homepage model monitoring', () => {
  it('uses fresh measured output speed without exposing traffic scale or changing probe results', () => {
    const probe = { provider: 'openai', primary_model: 'gpt-6-astra', group_name: 'Standard', availability_7d: 91,
      primary_latency_ms: 5000, speed_test_enabled: true,
      output_speed: { tokens_per_second: 40, sample_count: 3, measured_at: new Date().toISOString(), expires_at: new Date(Date.now() + 9 * 3600_000).toISOString() },
      timeline: [{ checked_at: new Date().toISOString(), status: 'degraded' }] } as UserMonitorView
    const data = homeModelMonitoring('gpt-6-astra', group, null, [probe], true)!
    expect(data.outputSpeed).toBe(40)
    expect(data.throughput).toBeNull()
    expect(data.latency).toBe(5000)
    expect(data.successRate).toBe(91)
    expect(data.points[0].state).toBe('warning')
    expect(homeModelMonitoring('gpt-6-astra', { ...group, name: 'Other' }, null, [probe])).toBeNull()
    expect(homeModelMonitoring('gpt-6-astra', group, null, [{ ...probe, speed_test_enabled: false }])?.outputSpeed).toBeNull()
    probe.output_speed!.expires_at = new Date(Date.now() - 1).toISOString()
    expect(homeModelMonitoring('gpt-6-astra', group, null, [probe])?.outputSpeed).toBeNull()
  })
  it('shares the same probe only with group IDs authorized by the server and prefers dedicated probes', () => {
    const shared = { primary_model: 'gpt-6-astra', group_name: 'Source pool', provider: 'openai', share_with_subscription_groups: true,
      visible_group_ids: [1, 2], availability_7d: 98, primary_latency_ms: 500, timeline: [{ checked_at: '2026-12-03T10:00:00Z', status: 'operational' }] } as UserMonitorView
    expect(homeModelMonitoring('gpt-6-astra', group, null, [shared])?.successRate).toBe(98)
    expect(homeModelMonitoring('gpt-6-astra', { ...group, id: 2, name: 'Plan 200' }, null, [shared])?.latency).toBe(500)
    expect(homeModelMonitoring('gpt-6-astra', { ...group, id: 3 }, null, [shared])).toBeNull()
    expect(homeModelMonitoring('gpt-6-astra', { ...group, platform: 'anthropic' }, null, [shared])).toBeNull()
    const dedicated = { ...shared, share_with_subscription_groups: false, group_name: 'Standard', availability_7d: 99 }
    expect(homeModelMonitoring('gpt-6-astra', group, null, [shared, dedicated])?.successRate).toBe(99)
    expect(homeModelMonitoring('gpt-6-astra', group, null, [{ ...shared, visible_group_ids: [] }])).toBeNull()
  })
  it('uses the model platform inside a composite group for both monitoring modes', () => {
    const composite = { ...group, platform: 'composite' }
    const probes = [{ primary_model: ' gpt-6-astra ', provider: 'openai', group_name: ' Standard ', availability_7d: 99,
      primary_latency_ms: 300, timeline: [{ checked_at: '2026-12-03T00:00:00Z', status: 'operational' }] }] as UserMonitorView[]
    expect(homeModelMonitoring('gpt-6-astra', composite, matrix(), [], true, 'openai')?.successRate).toBe(98)
    expect(homeModelMonitoring('gpt-6-astra', composite, null, probes, true, 'openai')?.successRate).toBe(99)
    expect(homeModelMonitoring('gpt-6-astra', composite, matrix(), probes, true, 'anthropic')).toBeNull()
    expect(homeModelMonitoring('gpt-6-astra', { ...composite, name: 'Other' }, null, probes, true, 'openai')).toBeNull()
  })

  it('distinguishes configuration, group matching and missing samples', () => {
    const probe = { primary_model: 'gpt-6-astra', group_name: 'Standard', provider: 'openai', timeline: [], extra_models: [] } as unknown as UserMonitorView
    expect(homeModelMonitoringEmptyKey('gpt-6-astra', group, [], 'v1')).toBe('homeModels.monitorNotConfigured')
    expect(homeModelMonitoringEmptyKey('gpt-6-astra', group, [probe], 'v1')).toBe('homeModels.monitorAwaitingCheck')
    expect(homeModelMonitoringEmptyKey('gpt-6-astra', group, [probe, probe], 'v1')).toBe('homeModels.monitorAmbiguous')
    expect(homeModelMonitoringEmptyKey('gpt-6-astra', group, [{ ...probe, group_name: 'Other' }], 'v1')).toBe('homeModels.monitorGroupMismatch')
    expect(homeModelMonitoringEmptyKey('gpt-6-astra', group, [{ ...probe, provider: 'anthropic' }], 'v1')).toBe('homeModels.monitorModelNotConfigured')
    expect(homeModelMonitoringEmptyKey('gpt-6-luna', group, [{ ...probe, extra_models: [{ model: 'gpt-6-luna' }] as UserMonitorView['extra_models'] }], 'v1')).toBe('homeModels.monitorExtraModel')
    expect(homeModelMonitoringEmptyKey('gpt-6-astra', group, [], 'v2')).toBe('homeModels.monitorAwaitingTraffic')
  })
  it('matches the priced group and model, respecting hidden throughput even when the payload contains it', () => {
    const data = homeModelMonitoring('gpt-6-astra', group, matrix(), [])!
    expect(data.latency).toBe(1200)
    expect(data.successRate).toBe(98)
    expect(data.throughput).toBeNull()
    expect(data.points.map(point => point.state)).toEqual(['unknown', 'healthy'])
    expect(homeModelMonitoring('gpt-6-astra', group, matrix(), [], false)?.throughput).toBe(10)
    expect(homeModelMonitoring('gpt-6-astra', { ...group, id: 2 }, matrix(), [])).toBeNull()
    expect(homeModelMonitoring('gpt-other', group, matrix(), [])).toBeNull()
    expect(homeModelMonitoring('gpt-6-astra', { ...group, platform: 'anthropic' }, matrix(), [])).toBeNull()
  })
  it('does not report 100% success for empty samples or invalid percentages', () => {
    const empty = matrix()
    empty.items[0].metrics.tpm = 0
    empty.items[0].health.overall = 'unknown'
    empty.items[0].metrics.error_rate = 0
    expect(homeModelMonitoring('gpt-6-astra', group, empty, [])).toBeNull()
    empty.items[0].health.overall = 'healthy'
    empty.items[0].metrics.error_rate = NaN
    expect(homeModelMonitoring('gpt-6-astra', group, empty, [])?.successRate).toBeNull()
  })
  it('uses only an unambiguous primary-model probe and never borrows another model’s history', () => {
    const probe = { primary_model: 'gpt-6-astra', group_name: 'Standard', provider: 'openai', availability_7d: 99.5, primary_latency_ms: 2000, timeline: [
      { checked_at: '2026-11-25T10:00:00Z', status: 'operational' },
    ], extra_models: [{ model: 'gpt-6-luna', status: 'operational', latency_ms: 100 }] } as UserMonitorView
    expect(homeModelMonitoring('gpt-6-astra', group, null, [probe])?.successRate).toBe(99.5)
    expect(homeModelMonitoring('gpt-6-astra', group, null, [probe])?.kind).toBe('probes')
    expect(homeModelMonitoring('gpt-6-luna', group, null, [probe])).toBeNull()
    expect(homeModelMonitoring('gpt-6-astra', group, null, [probe, probe])).toBeNull()
    expect(homeModelMonitoring('gpt-6-astra', group, null, [{ ...probe, timeline: [] }])).toBeNull()
  })
})
