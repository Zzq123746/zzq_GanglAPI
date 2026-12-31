import { apiClient } from '../client'

export interface RetentionCheck {
  at: string
  days: number
  failed: boolean
}

type Level = 'normal' | 'warning' | 'critical'
export interface VPSReport {
  checked_at: string
  summary: string
  alert_level: Level
  protection: 'normal' | 'pelican' | 'paused'
  disks: Array<{ roles: string[]; total_bytes: number; free_bytes: number; usage_percent: number }>
  sizes: Record<string, number | null>
  images: string
  postgres_running: boolean | null
  memory: {
    available_bytes: number
    total_bytes: number
    swap_total_bytes: number
    swap_used_bytes: number
    alert_level: Level
  }
  image_retention_days: number
  cleanup: {
    skipped: boolean
    reason: string
    image_error: boolean
    backup_error: boolean
    protected: number
    images: number
    backups: number
    backup_limit: number
  }
  last_cleanup: { at: string; images: number; backups: number } | null
}

export interface VPSResources {
  report: VPSReport | null
  stale: boolean
  quality: RetentionCheck | null
  requests: RetentionCheck | null
  audit: RetentionCheck | null
}

export async function getVPSResources() {
  const { data } = await apiClient.get<VPSResources>('/admin/system/resources')
  return data
}
