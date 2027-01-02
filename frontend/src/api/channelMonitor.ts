/**
 * User-facing Channel Monitor API endpoints
 * Read-only views for end users to inspect channel availability/status.
 */

import { apiClient } from './client'
import type { MonitorQuotaSnapshot, Provider, MonitorStatus } from './admin/channelMonitor'

export type { Provider, MonitorStatus } from './admin/channelMonitor'

export interface UserMonitorExtraModel {
  model: string
  status: MonitorStatus
  latency_ms: number | null
}

export interface MonitorTimelinePoint {
  status: MonitorStatus
  latency_ms: number | null
  ping_latency_ms: number | null
  checked_at: string
}

export interface MonitorOutputSpeed {
  tokens_per_second: number
  sample_count: number
  measured_at: string
  expires_at: string
}

export interface UserMonitorView {
  model_created?: number
  speed_test_enabled?: boolean
  output_speed?: MonitorOutputSpeed | null
  id: number
  name: string
  provider: Provider
  group_name: string
  share_with_subscription_groups?: boolean
  /** Set only by the sanitized public homepage endpoint adapter. */
  public_on_homepage?: boolean
  /** Authorized matching subscription groups. Omitted for the administrator view. */
  visible_group_ids?: number[]
  primary_model: string
  primary_status: MonitorStatus
  primary_latency_ms: number | null
  primary_ping_latency_ms: number | null
  availability_24h?: number | null
  availability_7d: number
  extra_models: UserMonitorExtraModel[]
  timeline: MonitorTimelinePoint[]
  /**
   * 主模型最近配额快照。仅当系统开启 channel_monitor_show_quota 时
   * 服务端才会下发（关闭时服务端已剥离，前端 flag 仅作纵深防御）。
   */
  latest_quota?: MonitorQuotaSnapshot | null
}

export interface UserMonitorListResponse {
  items: UserMonitorView[]
}

export interface UserMonitorModelDetail {
  model: string
  latest_status: MonitorStatus
  latest_latency_ms: number | null
  availability_7d: number
  availability_15d: number
  availability_30d: number
  avg_latency_7d_ms: number | null
}

export interface UserMonitorDetail {
  id: number
  name: string
  provider: Provider
  group_name: string
  models: UserMonitorModelDetail[]
}

/**
 * List all monitor views available to the current user.
 */
export async function list(options?: { signal?: AbortSignal }): Promise<UserMonitorListResponse> {
  const { data } = await apiClient.get<UserMonitorListResponse>('/channel-monitors', {
    signal: options?.signal,
  })
  return data
}

type PublicHomeMonitor = Pick<UserMonitorView, 'output_speed' | 'speed_test_enabled' | 'provider' | 'primary_model' | 'model_created' | 'primary_status' | 'primary_latency_ms' | 'availability_7d' | 'timeline'>

export async function listPublicHomepage(options?: { signal?: AbortSignal }): Promise<UserMonitorListResponse> {
  const { data } = await apiClient.get<{ items: PublicHomeMonitor[] }>('/home/model-monitoring', { signal: options?.signal })
  return { items: data.items.map((item, index) => ({ ...item, id: -(index + 1), name: item.primary_model,
    group_name: '', extra_models: [], primary_ping_latency_ms: null, public_on_homepage: true })) }
}

/**
 * Get detailed status (multi-window availability + latency) for a single monitor.
 */
export async function status(id: number): Promise<UserMonitorDetail> {
  const { data } = await apiClient.get<UserMonitorDetail>(`/channel-monitors/${id}/status`)
  return data
}

export const channelMonitorUserAPI = {
  list,
  status,
}

export default channelMonitorUserAPI
