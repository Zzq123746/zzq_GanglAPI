import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import SubscriptionsView from '../SubscriptionsView.vue'
import { formatDateTimeToMinute } from '@/utils/format'

const { getMySubscriptions, push } = vi.hoisted(() => ({ getMySubscriptions: vi.fn(), push: vi.fn() }))
vi.mock('@/api/subscriptions', () => ({ default: { getMySubscriptions } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))

async function mountView(usage: number[], amounts = usage.map(() => 110)) {
  const packs = usage.map((used, index) => ({
    amount_usd: amounts[index], used_usd: used,
    starts_at: new Date(Date.now() - (usage.length - index) * 86400000).toISOString(),
    expires_at: new Date(Date.now() + (30 - usage.length + index) * 86400000).toISOString(),
  }))
  getMySubscriptions.mockResolvedValue([{
    id: 1, group_id: 7, status: 'active', group: { name: 'OpenAI', platform: 'openai', monthly_limit_usd: 110 },
    expires_at: packs[packs.length - 1].expires_at,
    pack_summary: {
      amount_usd: amounts.reduce((n, amount) => n + amount, 0),
      remaining_usd: packs.reduce((n, p) => n + p.amount_usd - p.used_usd, 0),
      packs,
    },
  }])
  const wrapper = mount(SubscriptionsView, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })],
      stubs: { AppLayout: { template: '<div><slot /></div>' }, Icon: true },
    },
  })
  await flushPromises()
  return { wrapper, packs }
}

describe('My subscription packs', () => {
  it('shows the first usable pack, keeps total visible and pages spent packs as read-only', async () => {
    const { wrapper, packs } = await mountView([110, 109.70, 0])
    expect(wrapper.text()).toContain('第 2 / 3 份')
    expect(wrapper.text()).not.toContain('撤销')
    expect(wrapper.text()).toContain('本单到期')
    expect(wrapper.text()).toContain('使用中')
    expect(wrapper.text()).toContain('第 1 份已用完，已切换至第 2 份')
    expect(wrapper.text()).toContain('$110.30')
    expect(wrapper.text()).toContain(formatDateTimeToMinute(packs[1].expires_at))
    await wrapper.get('[aria-label="查看上一份"]').trigger('click')
    expect(wrapper.text()).not.toContain('撤销')
    expect(wrapper.text()).toContain('本单已用完')
    expect(wrapper.text()).toContain('已切换至第 2 份，可继续使用')
    expect(wrapper.text()).not.toContain('全部已用完')
    expect(wrapper.text()).toContain('本单剩余 $0.00')
    expect(wrapper.text()).toContain('$110.30')
    expect(wrapper.text()).toContain(formatDateTimeToMinute(packs[0].expires_at))
    expect(wrapper.get('[aria-label="查看上一份"]').attributes('disabled')).toBeDefined()
    expect(push).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps the in-use pack selected even if a different amount expires sooner', async () => {
    const { wrapper, packs } = await mountView([0, 33.81], [110, 50])
    expect(wrapper.text()).toContain('第 2 / 2 份')
    expect(wrapper.text()).toContain('使用中')
    expect(wrapper.text()).toContain('$33.81 / $50.00')
    expect(wrapper.text()).toContain('本单剩余 $16.19')
    expect(wrapper.text()).toContain('$126.19')
    expect(wrapper.text()).toContain(formatDateTimeToMinute(packs[1].expires_at))
    await wrapper.get('[aria-label="查看上一份"]').trigger('click')
    expect(wrapper.text()).toContain('已生效')
    expect(wrapper.text()).toContain('$0.00 / $110.00')
    expect(wrapper.text()).toContain('$126.19')
    expect(wrapper.text()).toContain(formatDateTimeToMinute(packs[0].expires_at))
    wrapper.unmount()
  })

  it('shows a switch back to an earlier page after the current pack is exhausted', async () => {
    const { wrapper } = await mountView([0.81, 50], [110, 50])
    expect(wrapper.text()).toContain('第 1 / 2 份')
    expect(wrapper.text()).toContain('本单剩余 $109.19')
    await wrapper.get('[aria-label="查看下一份"]').trigger('click')
    expect(wrapper.text()).toContain('本单已用完')
    expect(wrapper.text()).toContain('已切换至第 1 份，可继续使用')
    wrapper.unmount()
  })

  it('only labels the whole plan spent when every pack is exhausted', async () => {
    const { wrapper } = await mountView([110, 110])
    expect(wrapper.text()).toContain('全部已用完')
    expect(wrapper.text()).toContain('本单已用完')
    expect(wrapper.text()).not.toContain('已切换')
    wrapper.unmount()
  })

  it('hides pagination for a single spent pack and offers a new purchase', async () => {
    const { wrapper } = await mountView([110])
    expect(wrapper.text()).toContain('已用完')
    expect(wrapper.text()).not.toContain('后重置')
    expect(wrapper.find('[aria-label="查看下一份"]').exists()).toBe(false)
    expect(wrapper.get('button').text()).toBe('续订')
    await wrapper.get('button').trigger('click')
    expect(push).toHaveBeenCalledWith({ path: '/purchase', query: { tab: 'subscription', group: '7' } })
    wrapper.unmount()
  })
})
