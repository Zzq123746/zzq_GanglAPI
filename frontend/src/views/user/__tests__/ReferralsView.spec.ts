import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ReferralsView from '../ReferralsView.vue'

const { list, claim, bind, refresh, setEnabled, fetchPublicSettings } = vi.hoisted(() => ({
  list: vi.fn(), claim: vi.fn(), bind: vi.fn(), refresh: vi.fn(), setEnabled: vi.fn(), fetchPublicSettings: vi.fn()
}))
vi.mock('@/api/referrals', () => ({ referrals: { list, claim, bind, setEnabled } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn(), fetchPublicSettings }) }))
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
  enabled: true, can_invite: true, can_bind: false, code: 'DEMO2026', total: 1, paid: 1, success: 1,
  ready: 10, claimed: 0, pending: 0, items: [{ invitee_id: 29, email: 'j***@a***.com', status: 'ready' }],
  packs: [{ name: 'Hello World', order_id: 15, remaining: 46.34 }, { name: 'Scale', order_id: 18, remaining: 380 }]
}
beforeEach(() => {
  vi.clearAllMocks()
  list.mockResolvedValue(dashboard)
  refresh.mockResolvedValue([])
})
describe('Subscription referrals', () => {
  it('explains eligibility, both qualifying events, delivery and refunds without claiming', async () => {
    const wrapper = mount(ReferralsView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    await wrapper.get('button[aria-haspopup="dialog"]').trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    expect(dialog.find('details').exists()).toBe(false)
    for (const key of ['rewardLead', 'rewardNote', 'awardFrequency', 'qualify', 'refundEligibility', 'binding', 'bindingLimit', 'bindingLimitTitle', 'restrictions', 'purchase', 'firstUse', 'afterWeek', 'automatic', 'choose', 'renew', 'expiry', 'deadline', 'example', 'eligibility', 'friendRefund', 'repurchase', 'ownRefund', 'reclaim']) {
      expect(dialog.text()).toContain(`referrals.rewardRules.${key}`)
    }
    expect(claim).not.toHaveBeenCalled()
  })

  it('allows a new user to enter a code without sharing a code of their own', async () => {
    const fresh = { ...dashboard, can_invite: false, can_bind: true, total: 0, paid: 0, success: 0, ready: 0, items: [], packs: [] }
    list.mockResolvedValueOnce(fresh).mockResolvedValueOnce({ ...fresh, can_bind: false })
    const wrapper = mount(ReferralsView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(wrapper.text()).toContain('referrals.inviteEligibility')
    expect(wrapper.text()).not.toContain('referrals.noItemsHint')
    expect(wrapper.find('.referral-link-group, .qr-ticket').exists()).toBe(false)
    await wrapper.get('form input').setValue('FRIEND01')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(bind).toHaveBeenCalledWith('FRIEND01')
    expect(wrapper.find('form').exists()).toBe(false)
  })

  it('hides the link before purchase and shows it after qualification', async () => {
    list.mockResolvedValueOnce({ ...dashboard, can_invite: false, code: undefined })
    const wrapper = mount(ReferralsView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(wrapper.find('form, .referral-link-group, .qr-ticket').exists()).toBe(false)
    expect(wrapper.get('button[aria-haspopup="dialog"]').text()).toBe('referrals.rules')
    expect(wrapper.find('tbody button').exists()).toBe(true)
    expect(wrapper.get('.referral-refresh-button').text()).toBe('')
    expect(wrapper.get('.referral-refresh-button').attributes('aria-label')).toBe('common.refresh')
    await wrapper.get('button.btn-secondary').trigger('click')
    await flushPromises()
    expect(wrapper.get('.referral-link-group').exists()).toBe(true)
    expect(wrapper.get('.referral-code-row').text()).toContain('DEMO2026')
    expect(wrapper.get('.qr-ticket').exists()).toBe(true)
  })

  it('requires an explicit purchase and credits only that order', async () => {
    const wrapper = mount(ReferralsView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.get('.referral-link-group').exists()).toBe(true)
    expect(wrapper.get('.referral-code-row').text()).toContain('DEMO2026')
    expect(wrapper.get('.referral-link-group a').attributes('target')).toBe('_blank')
    expect(wrapper.get('.reward-art-image').attributes('src')).toContain('referral-reward-10')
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
  it('refreshes sidebar settings after pausing invitations from the admin records', async () => {
    list.mockResolvedValueOnce(dashboard).mockResolvedValueOnce({ ...dashboard, enabled: false })
    const wrapper = mount(ReferralsView, { props: { admin: true }, global: { stubs: { RouterLink: true } } })
    await flushPromises()
    await wrapper.get('input[type=checkbox]').setValue(false)
    await flushPromises()
    expect(setEnabled).toHaveBeenCalledWith(false)
    expect(fetchPublicSettings).toHaveBeenCalledWith(true)
    expect(wrapper.get('input[type=checkbox]').element).toHaveProperty('checked', false)
  })

  it('does not expose claim actions to the admin', async () => {
    const wrapper = mount(ReferralsView, { props: { admin: true }, global: { stubs: { RouterLink: true } } })
    await flushPromises()
    expect(list).toHaveBeenCalledWith(true, 1, '')
    expect(wrapper.find('tbody button').exists()).toBe(false)
    expect(wrapper.find('.pass').exists()).toBe(false)
  })
})
