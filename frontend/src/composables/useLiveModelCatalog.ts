import { computed, ref, shallowRef, watch } from 'vue'
import { MODEL_CATALOG_CHANGED, MODEL_CATALOG_REFRESH_MS, MODEL_CATALOG_STORAGE_KEY } from '@/utils/modelCatalogSync'

/** Refresh a catalog on saves, tab activation and while the catalog is visible. */
export function useLiveModelCatalog<T>(
  load: (signal: AbortSignal) => Promise<T>,
  identity: () => readonly unknown[],
  enabled: () => boolean,
  visible: () => boolean = () => true,
  refreshInterval = MODEL_CATALOG_REFRESH_MS,
) {
  const data = shallowRef<T | null>(null)
  const loading = ref(false)
  const failed = ref(false)

  // Catalog polling creates fresh response objects even when the request's
  // identity is unchanged. Reuse the tuple to avoid clearing dependent data
  // and restarting its polling timer on every price refresh.
  const requestIdentity = computed<readonly unknown[]>((previous) => {
    const next = [enabled(), ...identity()]
    return previous?.length === next.length && next.every((value, index) => Object.is(value, previous[index]))
      ? previous : next
  })
  watch(requestIdentity, (_, __, onCleanup) => {
    data.value = null
    failed.value = false
    loading.value = enabled()
    if (!enabled()) return

    const controller = new AbortController()
    let pending = false
    let refreshAgain = false
    async function refresh(invalidate = false) {
      if (controller.signal.aborted) return
      if (pending) {
        if (invalidate) refreshAgain = true
        return
      }
      pending = true
      try {
        const response = await load(controller.signal)
        if (!controller.signal.aborted && !refreshAgain) {
          data.value = response
          failed.value = false
        }
      } catch {
        if (!controller.signal.aborted && !refreshAgain) {
          data.value = null
          failed.value = true
        }
      } finally {
        pending = false
        if (!controller.signal.aborted) {
          if (refreshAgain) {
            refreshAgain = false
            void refresh()
          } else {
            loading.value = false
          }
        }
      }
    }

    const refreshVisible = () => { if (visible() && !document.hidden) void refresh() }
    const onChanged = () => { if (visible() && !document.hidden) void refresh(true) }
    const onStorage = (event: StorageEvent) => { if (event.key === MODEL_CATALOG_STORAGE_KEY) onChanged() }
    const stop = watch(visible, refreshVisible)
    const timer = window.setInterval(refreshVisible, refreshInterval)
    window.addEventListener('focus', refreshVisible)
    window.addEventListener(MODEL_CATALOG_CHANGED, onChanged)
    window.addEventListener('storage', onStorage)
    document.addEventListener('visibilitychange', refreshVisible)
    onCleanup(() => {
      controller.abort()
      stop()
      window.clearInterval(timer)
      window.removeEventListener('focus', refreshVisible)
      window.removeEventListener(MODEL_CATALOG_CHANGED, onChanged)
      window.removeEventListener('storage', onStorage)
      document.removeEventListener('visibilitychange', refreshVisible)
    })
    void refresh()
  }, { immediate: true, flush: 'sync' })

  return { data, loading, failed }
}
