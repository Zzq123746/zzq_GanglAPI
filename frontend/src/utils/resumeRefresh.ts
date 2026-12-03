export const RESUME_REFRESH_AFTER_MS = 5 * 60 * 1000

/** Pages that can safely reload without discarding an editor or payment session. */
export function canReloadOnResume(path: string): boolean {
  return ['/', '/home', '/model-plaza', '/faq', '/dashboard', '/usage', '/orders', '/subscriptions',
    '/channel-status', '/available-channels', '/admin/dashboard', '/admin/usage'].includes(path)
    || path.startsWith('/docs/') || path === '/admin/ops' || path.startsWith('/admin/ops/')
}

export function installResumeRefresh(options: {
  canReload: () => boolean
  refreshData: () => Promise<unknown>
  reload?: () => void
  now?: () => number
}) {
  const now = options.now || Date.now
  const reload = options.reload || (() => window.location.reload())
  let lastActive = now()
  let awaySince: number | null = document.hidden ? lastActive : null
  let edited = false
  let refreshing = false
  let reloading = false

  function leave() { awaySince ??= now() }
  function resume() {
    if (document.hidden || reloading || !navigator.onLine) return false
    const elapsed = now() - (awaySince ?? lastActive)
    awaySince = null
    lastActive = now()
    if (elapsed < RESUME_REFRESH_AFTER_MS || refreshing) return false
    const dialogOpen = Array.from(document.querySelectorAll<HTMLElement>('[aria-modal="true"], dialog[open]'))
      .some(element => !element.hidden && element.getAttribute('aria-hidden') !== 'true'
        && getComputedStyle(element).display !== 'none' && getComputedStyle(element).visibility !== 'hidden')
    if (!edited && !dialogOpen && options.canReload()) {
      reloading = true
      reload()
      return true
    }
    refreshing = true
    void Promise.resolve().then(options.refreshData).catch(() => {
      // Keep the open form intact on a transient network error.
    }).finally(() => { refreshing = false })
    return false
  }
  function visibility() { if (document.hidden) leave(); else resume() }
  function edit(event: Event) {
    if (event.target instanceof Element && event.target.closest('input, textarea, select, [contenteditable="true"]')) edited = true
  }
  function activity(event: Event) {
    if (resume() && event.cancelable) {
      event.preventDefault()
      event.stopImmediatePropagation()
    }
  }
  const events: [EventTarget, string, EventListener, boolean][] = [
    [window, 'blur', leave, false], [window, 'focus', resume, false],
    [window, 'pagehide', leave, false], [window, 'pageshow', resume, false],
    [window, 'online', resume, false],
    [document, 'visibilitychange', visibility, false],
    [document, 'input', edit, true], [document, 'change', edit, true],
    [document, 'pointerdown', activity, true], [document, 'keydown', activity, true],
  ]
  events.forEach(([target, name, listener, capture]) => target.addEventListener(name, listener, capture))
  return {
    navigated() { edited = false; awaySince = null; lastActive = now() },
    stop() { events.forEach(([target, name, listener, capture]) => target.removeEventListener(name, listener, capture)) },
  }
}
