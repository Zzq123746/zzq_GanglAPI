import { onMounted, onUnmounted, shallowRef } from 'vue'
import apiClient from '@/api/client'
import type { QualityLimit, QualityLimits } from '@/api/quality'

export function qualityAccountPaused(limits?: QualityLimit[]): boolean {
  return !!limits?.some(limit => limit.Blocked && (limit.Wide || limit.AllModels))
}

// Per-model gates have their own lifetime. Keep them independent of the
// paginated account list, its ETag and the optional full-table refresh.
export function useQualityLimits(enabled: () => boolean, syncAvailability: () => void) {
  const limits = shallowRef<QualityLimits>({})
  let wideIDs: string | undefined
  let pending: AbortController | undefined
  let timer: number | undefined

  async function refresh() {
    if (document.hidden || pending || !enabled()) return
    const controller = new AbortController()
    pending = controller
    try {
      const { data } = await apiClient.get<QualityLimits>('/admin/quality/limits', {
        signal: controller.signal,
        timeout: 5000
      })
      if (controller.signal.aborted) return
      const nextIDs = Object.keys(data).filter(id =>
        qualityAccountPaused(data[Number(id)])
      ).join(',')
      if (wideIDs !== undefined && wideIDs !== nextIDs) syncAvailability()
      wideIDs = nextIDs
      limits.value = data
    } catch {
      // A transient failure must not make stopped accounts look recovered.
    } finally {
      pending = undefined
    }
  }
  onMounted(() => {
    void refresh()
    timer = window.setInterval(refresh, 5000)
    document.addEventListener('visibilitychange', refresh)
    window.addEventListener('focus', refresh)
  })
  onUnmounted(() => {
    pending?.abort()
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', refresh)
    window.removeEventListener('focus', refresh)
  })
  return { limits, refresh }
}
