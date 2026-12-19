import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ReferralsView from '../ReferralsView.vue'

const { list, claim, bind, refresh } = vi.hoisted(() => ({
  list: vi.fn(), claim: vi.fn(), bind: vi.fn(), refresh: vi.fn()
}))
vi.mock('@/api/referrals', () => ({ referrals: { list, claim, bind } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/stores/subscriptions', () => ({ useSubscriptionStore: () => ({ fetchActiveSubscriptions: refresh }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))
vi.mock('qrcode', () => ({ default: { toDataURL: vi.fn().mockResolvedValue('qr') } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/utils/format', () => ({ formatDateTimeToMinute: (value: string) => value }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: { props: ['show'], template: '<div v-if="show" role="dialog"><slot /><slot name="footer" /></div>' }
}))
vi.mock('@/components/common/Pagination.vue', () => ({ default: { template: '<div />' } }))

enableAutoUnmount(afterEach)
const dashboard = {
  enabled: true, can_bind: false, code: 'DEMO2026', total: 1, paid: 1, success: 1,
  ready: 10, claimed: 0, pending: 0, items: [{ invitee_id: 29, email: 'j***@a***.com', status: 'ready' }],
  packs: [{ name: 'Hello World', order_id: 15, remaining: 46.34 }, { name: 'Scale', order_id: 18, remaining: 380 }]
}
beforeEach(() => {
  vi.clearAllMocks()
  list.mockResolvedValue(dashboard)
  refresh.mockResolvedValue([])
})
describe('Subscription referrals', () => {
  it('requires an explicit purchase and credits only that order', async () => {
    const wrapper = mount(ReferralsView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(wrapper.find('details').exists()).toBe(false)
    expect(wrapper.get('.link-bar input').element).toHaveProperty('value', expect.stringContaining('/register?aff=DEMO2026'))
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.get('[role="dialog"]').text()).toContain('$56.34')
    expect(wrapper.get('[role="dialog"] .btn-primary').attributes('disabled')).toBeDefined()
    await wrapper.findAll('input[type=radio]')[1].setValue()
    await wrapper.get('[role="dialog"] .btn-primary').trigger('click')
    await flushPromises()
    expect(claim).toHaveBeenCalledTimes(1)
    expect(claim).toHaveBeenCalledWith(29, 18)
    expect(refresh).toHaveBeenCalledWith(true)
  })
  it('offers renewal when no purchase is active, without a claim action', async () => {
    list.mockResolvedValueOnce({ ...dashboard, packs: [] })
    const wrapper = mount(ReferralsView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(wrapper.find('tbody button').exists()).toBe(false)
    expect(wrapper.get('router-link-stub').attributes('to')).toBe('/purchase')
  })
  it('does not expose claim actions to the admin', async () => {
    const wrapper = mount(ReferralsView, { props: { admin: true }, global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(list).toHaveBeenCalledWith(true, 1, '')
    expect(wrapper.find('tbody button').exists()).toBe(false)
    expect(wrapper.find('.pass').exists()).toBe(false)
  })
})
