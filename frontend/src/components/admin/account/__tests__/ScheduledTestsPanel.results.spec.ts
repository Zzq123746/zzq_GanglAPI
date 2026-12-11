import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))
enableAutoUnmount(afterEach)

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

import ScheduledTestsPanel from '../ScheduledTestsPanel.vue'
const { listByAccount, listResults, listRecoveryRounds, showError } = vi.hoisted(() => ({
  listRecoveryRounds: vi.fn(), listByAccount: vi.fn(), listResults: vi.fn(), showError: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ adminAPI: { scheduledTests: { listByAccount, listResults, listRecoveryRounds } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError }) }))

async function openPanel() {
  const wrapper = shallowMount(ScheduledTestsPanel, {
    props: { show: false, accountId: 1, modelOptions: [] },
    global: { stubs: { BaseDialog: { template: '<div><slot /></div>' } } },
  })
  await wrapper.setProps({ show: true })
  await flushPromises()
  return wrapper
}
const result = (id: number) => ({ id, latency_ms: id, status: 'success', started_at: '2026-10-03T00:00:00Z' })

describe('scheduled test result selection', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    listByAccount.mockResolvedValue([1, 2].map(id => ({ id, model_id: `model-${id}`, enabled: true })))
  })

  it('shows the actual recovery time after an account leaves protection', async () => {
    listByAccount.mockResolvedValue([{
      id: 1, model_id: 'model-1', enabled: true, overload_managed: true,
      protection_started_at: '2026-12-11T07:07:23Z',
      protection_ended_at: '2026-12-11T08:22:38Z',
    }])
    const wrapper = await openPanel()
    expect(wrapper.text()).toContain('admin.scheduledTests.protectionStarted')
    expect(wrapper.text()).toContain('admin.scheduledTests.protectionRecovered')
    expect(wrapper.text()).not.toContain('admin.scheduledTests.nextRun')
  })

  it('keeps a fresh pause separate from the two successes of the completed round', async () => {
    listByAccount.mockResolvedValue([{ id: 1, model_id: 'model-1', overload_managed: true }])
    listRecoveryRounds.mockResolvedValue([
      { started_at: '2026-12-11T10:03:44Z', results: [] },
      { started_at: '2026-12-11T09:00:00Z', ended_at: '2026-12-11T09:30:08Z',
        results: [1, 2].map(id => ({ ...result(id), recovery_target: 2, recovery_streak: id })) },
    ])
    const wrapper = await openPanel()
    await wrapper.find('.cursor-pointer').trigger('click')
    await flushPromises()
    const [active, completed] = wrapper.findAll('section')
    expect(active.text()).toContain('admin.scheduledTests.roundActive')
    expect(active.text()).not.toContain('admin.scheduledTests.streak')
    expect(completed.text()).toContain('admin.scheduledTests.streak 1/2')
    expect(completed.text()).toContain('admin.scheduledTests.streak 2/2')
    expect(completed.text()).toContain('admin.scheduledTests.roundEnd')
  })

  it.each(['resolve', 'reject'] as const)('ignores an old plan request that later %ss', async outcome => {
    const old = deferred<ReturnType<typeof result>[]>()
    listResults.mockReturnValueOnce(old.promise).mockResolvedValueOnce([result(22)])
    const wrapper = await openPanel()
    const headers = wrapper.findAll('.cursor-pointer')
    await headers[0].trigger('click')
    await headers[1].trigger('click')
    await flushPromises()
    const current = wrapper.html()
    if (outcome === 'resolve') old.resolve([result(11)])
    else old.reject(new Error('obsolete error'))
    await flushPromises()
    expect(wrapper.html()).toBe(current)
    expect(showError).not.toHaveBeenCalled()
  })

  it('keeps loading the current plan when the previous request completes', async () => {
    const old = deferred<ReturnType<typeof result>[]>()
    const current = deferred<ReturnType<typeof result>[]>()
    listResults.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    const wrapper = await openPanel()
    await wrapper.findAll('.cursor-pointer')[0].trigger('click')
    await wrapper.findAll('.cursor-pointer')[1].trigger('click')
    old.resolve([result(11)])
    await flushPromises()
    expect(wrapper.text()).toContain('common.loading')
    current.resolve([result(22)])
    await flushPromises()
    expect(wrapper.text()).not.toContain('common.loading')
  })

  it('invalidates a request when the same plan is collapsed and reopened', async () => {
    const old = deferred<ReturnType<typeof result>[]>()
    listResults.mockReturnValueOnce(old.promise).mockResolvedValueOnce([result(22)])
    const wrapper = await openPanel()
    const header = wrapper.findAll('.cursor-pointer')[0]
    await header.trigger('click')
    await header.trigger('click')
    await header.trigger('click')
    await flushPromises()
    const current = wrapper.html()
    old.resolve([result(11)])
    await flushPromises()
    expect(wrapper.html()).toBe(current)
  })
})
