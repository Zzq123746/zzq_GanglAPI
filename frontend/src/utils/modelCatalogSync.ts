export const MODEL_CATALOG_CHANGED = 'gangl:model-catalog-changed'
export const MODEL_CATALOG_STORAGE_KEY = 'gangl:model-catalog-revision'
export const MODEL_CATALOG_REFRESH_MS = 5_000

/** A successful change invalidates open catalogs without sharing private prices. */
export function notifyModelCatalogChanged(): void {
  window.dispatchEvent(new Event(MODEL_CATALOG_CHANGED))
  try {
    localStorage.setItem(MODEL_CATALOG_STORAGE_KEY, `${Date.now()}-${Math.random()}`)
  } catch {
    // Focus and periodic refresh also work when browser storage is unavailable.
  }
}

export function changesModelCatalog(method: string | undefined, url: string | undefined): boolean {
  if (!method || !['post', 'put', 'patch', 'delete'].includes(method.toLowerCase())) return false
  const path = (url || '').split('?')[0]
  return /^\/admin\/(?:channels|groups|users|pricing)(?:\/|$)/.test(path)
    || path === '/admin/settings'
}
