import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { canReloadOnResume, installResumeRefresh, RESUME_REFRESH_AFTER_MS } from '../resumeRefresh'

let cleanup: (() => void) | undefined
let hidden = false
let time = 0
beforeEach(() => {
  hidden = false
  time = 1000
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
  vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true)
})
afterEach(() => { cleanup?.(); cleanup = undefined; document.body.innerHTML = ''; vi.restoreAllMocks() })
function setup(path = '/home') {
  const reload = vi.fn()
  const refreshData = vi.fn().mockResolvedValue(undefined)
  const controller = installResumeRefresh({ canReload: () => canReloadOnResume(path), reload, refreshData, now: () => time })
  cleanup = controller.stop
  return { reload, refreshData, controller }
}
function leave() { window.dispatchEvent(new Event('blur')); hidden = true; document.dispatchEvent(new Event('visibilitychange')) }
function returnToPage() { hidden = false; document.dispatchEvent(new Event('visibilitychange')); window.dispatchEvent(new Event('focus')) }

describe('refresh on returning to a stale page', () => {
  it('ignores short absences and reloads only once after five minutes', () => {
    const { reload } = setup()
    leave(); time += 60_000; returnToPage()
    expect(reload).not.toHaveBeenCalled()
    leave(); time += RESUME_REFRESH_AFTER_MS; returnToPage()
    expect(reload).toHaveBeenCalledTimes(1)
    window.dispatchEvent(new Event('pageshow'))
    expect(reload).toHaveBeenCalledTimes(1)
  })
  it('does not reset the away time when blur and visibility fire separately', () => {
    const { reload } = setup()
    window.dispatchEvent(new Event('blur'))
    time += RESUME_REFRESH_AFTER_MS
    hidden = true; document.dispatchEvent(new Event('visibilitychange'))
    window.dispatchEvent(new Event('focus'))
    expect(reload).not.toHaveBeenCalled()
    returnToPage()
    expect(reload).toHaveBeenCalledTimes(1)
  })
  it('refreshes a visible idle page on the next click without executing the stale action', () => {
    const { reload } = setup()
    time += RESUME_REFRESH_AFTER_MS
    const event = new Event('pointerdown', { bubbles: true, cancelable: true })
    document.dispatchEvent(event)
    expect(reload).toHaveBeenCalledTimes(1)
    expect(event.defaultPrevented).toBe(true)
  })
  it.each(['/purchase', '/payment/qrcode', '/payment/stripe', '/login', '/auth/callback', '/admin/settings'])('retains %s and refreshes shared data', async path => {
    const { reload, refreshData } = setup(path)
    leave(); time += RESUME_REFRESH_AFTER_MS; returnToPage()
    await flushPromises()
    expect(reload).not.toHaveBeenCalled()
    expect(refreshData).toHaveBeenCalledTimes(1)
  })
  it('preserves edited fields and open dialogs on otherwise reloadable pages', async () => {
    const { reload, refreshData, controller } = setup()
    document.body.innerHTML = '<input value="draft">'
    document.querySelector('input')!.dispatchEvent(new Event('input', { bubbles: true }))
    leave(); time += RESUME_REFRESH_AFTER_MS; returnToPage()
    await flushPromises()
    expect(refreshData).toHaveBeenCalledTimes(1)
    expect(reload).not.toHaveBeenCalled()
    controller.navigated()
    document.body.innerHTML = '<div role="dialog" aria-modal="true">Payment</div>'
    leave(); time += RESUME_REFRESH_AFTER_MS; returnToPage()
    await flushPromises()
    expect(refreshData).toHaveBeenCalledTimes(2)
    expect(reload).not.toHaveBeenCalled()
  })
  it('does not reload offline and removes listeners on cleanup', () => {
    const { reload, controller } = setup()
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
    leave(); time += RESUME_REFRESH_AFTER_MS; returnToPage()
    expect(reload).not.toHaveBeenCalled()
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true)
    controller.stop()
    leave(); time += RESUME_REFRESH_AFTER_MS; returnToPage()
    expect(reload).not.toHaveBeenCalled()
  })
})
