import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import AdminOrdersView from '../AdminOrdersView.vue'

const { getOrders, getOrder } = vi.hoisted(() => ({ getOrders: vi.fn(), getOrder: vi.fn() }))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getOrders, getOrder }, default: { getOrders, getOrder } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (s: string) => s })
}))

const result = (id: number, total = 40) => ({ data: { total, items: [{ id }] } })
function render() {
  return mount(AdminOrdersView, {
    global: { stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      OrderTable: { props: ['orders'], template: '<div><div data-table>{{orders[0]?.id}}</div><slot v-for="row of orders" name="actions" :row="row" /></div>' },
      Pagination: { template: '<button data-page @click="$emit(\'update:page\',2)" />' },
      Select: { template: '<button data-filter @click="$emit(\'change\')" />' },
      Icon: true, BaseDialog: true,
      AdminRefundDialog: { props: ['order'], template: '<div data-refund>{{order?.id}}</div>' }
    } }
  })
}

describe('order management', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    getOrders.mockReset().mockResolvedValue(result(1))
  })
  afterEach(() => vi.useRealTimers())

  it('returns to page one for each filter and debounces searches', async () => {
    const view = render()
    await flushPromises()
    for (const filter of view.findAll('[data-filter]')) {
      await view.get('[data-page]').trigger('click')
      await flushPromises()
      expect(getOrders.mock.lastCall?.[0].page).toBe(2)
      await filter.trigger('click')
      expect(getOrders.mock.lastCall?.[0].page).toBe(1)
      await flushPromises()
    }
    await view.get('[data-page]').trigger('click')
    const count = getOrders.mock.calls.length
    await view.get('input').setValue('a')
    await view.get('input').setValue('ab')
    await vi.advanceTimersByTimeAsync(301)
    expect(getOrders).toHaveBeenCalledTimes(count + 1)
    expect(getOrders.mock.lastCall?.[0]).toMatchObject({ page: 1, keyword: 'ab' })
    view.unmount()
  })

  it('ignores a late response and clears pending searches on unmount', async () => {
    let finish!: (v: ReturnType<typeof result>) => void
    getOrders.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const view = render()
    const first = getOrders.mock.calls[0][1]
    await view.get('input').setValue('new')
    expect(first.aborted).toBe(true)
    await vi.advanceTimersByTimeAsync(301)
    finish(result(88))
    await flushPromises()
    expect(view.get('[data-table]').text()).toBe('1')
    await view.get('input').setValue('unused')
    view.unmount()
    await vi.advanceTimersByTimeAsync(301)
    expect(getOrders).toHaveBeenCalledTimes(2)
  })

  it('does not replace the refund target with a delayed detail response', async () => {
    let resolve!: (value: unknown) => void
    getOrder.mockReturnValueOnce(new Promise(done => { resolve = done }))
    getOrders.mockResolvedValueOnce({ data: { items: [{ id: 1 }, { id: 2, status: 'COMPLETED' }], total: 2 } })
    const view = render()
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'common.view')!.trigger('click')
    await view.findAll('button').find(b => b.text() === 'payment.admin.refund')!.trigger('click')
    resolve({ data: { order: { id: 1 } } })
    await flushPromises()
    expect(view.get('[data-refund]').text()).toBe('2')
    view.unmount()
  })

  it('shows a timeout with a request ID instead of empty results, then recovers', async () => {
    getOrders.mockRejectedValueOnce({ status: 504, requestId: 'test-id' })
    const view = render()
    await flushPromises()
    const alert = view.get('[role=alert]')
    expect(alert.text()).toContain('common.listLoad.timeout')
    expect(alert.text()).toContain('test-id')
    expect(view.find('[data-table]').exists()).toBe(false)
    await alert.get('button').trigger('click')
    await flushPromises()
    expect(view.get('[data-table]').text()).toBe('1')
    view.unmount()
  })
})
