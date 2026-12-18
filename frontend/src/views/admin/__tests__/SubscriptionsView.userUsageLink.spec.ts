import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'

import SubscriptionsView from '../SubscriptionsView.vue'

const { listSubscriptions, assignSubscription, getAllGroups, listUsers, searchUsageUsers, showError, revoke, revokePack } = vi.hoisted(() => ({
  revoke: vi.fn(),
  revokePack: vi.fn(),
  listSubscriptions: vi.fn(),
  assignSubscription: vi.fn(),
  showError: vi.fn(),
  getAllGroups: vi.fn(),
  listUsers: vi.fn(),
  searchUsageUsers: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    subscriptions: { list: listSubscriptions, assign: assignSubscription, revoke, revokePack },
    groups: { getAll: getAllGroups },
    users: { list: listUsers },
    usage: { searchUsers: searchUsageUsers }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess: vi.fn()
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: { id?: number }) =>
        key === 'admin.redeem.userPrefix' ? `User #${params?.id}` : key
    })
  }
})

const DataTableStub = {
  props: ['data'],
  template: `
    <div>
      <div v-for="row in data" :key="row.id">
        <slot name="cell-user" :row="row" />
        <slot name="cell-usage" :row="row" />
        <slot name="cell-expires_at" :row="row" />
        <slot name="cell-actions" :row="row" />
      </div>
    </div>
  `
}

const RouterLinkStub = defineComponent({
  name: 'RouterLink',
  props: { to: { type: Object, required: true } },
  template: '<a :href="`${to.path}?user_id=${to.query.user_id}`"><slot /></a>'
})

describe('admin subscription users', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    listSubscriptions.mockResolvedValue({
      items: [{
        id: 9,
        user_id: 42,
        group_id: 3,
        status: 'active',
        starts_at: '2026-01-01T00:00:00Z',
        expires_at: null,
        daily_usage_usd: 0,
        weekly_usage_usd: 0,
        monthly_usage_usd: 0,
        daily_window_start: null,
        weekly_window_start: null,
        monthly_window_start: null,
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
        user: { email: 'reader@example.com', username: 'Reader' }
      }],
      total: 1,
      pages: 1
    })
    assignSubscription.mockResolvedValue({})
    getAllGroups.mockResolvedValue([])
    listUsers.mockResolvedValue({
      items: [{ id: 42, email: 'reader@example.com' }],
      total: 1,
      pages: 1
    })
    searchUsageUsers.mockResolvedValue([
      { id: 14, email: 'deleted@example.com', deleted: true }
    ])
  })

  const mountView = () => mount(SubscriptionsView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /></div>' },
        DataTable: DataTableStub,
        RouterLink: RouterLinkStub,
        Pagination: true,
        BaseDialog: {
          props: ['show'],
          template: '<div v-if="show"><slot /><slot name="footer" /></div>'
        },
        EmptyState: true,
        Select: true,
        GroupBadge: true,
        GroupOptionItem: true,
        Icon: true,
        Teleport: true
      }
    }
  })

  it('revokes the displayed order and keeps the remaining pack in the row', async () => {
    const first = { pack_key: 'first', amount_usd: 50, used_usd: 33.81, starts_at: '2026-01-01T10:00:00Z', expires_at: '2097-01-31T10:00:00Z' }
    const second = { ...first, pack_key: 'second', used_usd: 0, expires_at: '2098-02-02T10:00:00Z' }
    const row = { id: 27, user_id: 17, status: 'active', expires_at: second.expires_at }
    listSubscriptions.mockResolvedValueOnce({
      items: [{ ...row, pack_summary: { packs: [first, second], amount_usd: 100, remaining_usd: 66.19 } }],
      total: 1, pages: 1,
    }).mockResolvedValueOnce({
      items: [{ ...row, pack_summary: { packs: [first], amount_usd: 50, remaining_usd: 16.19 } }],
      total: 1, pages: 1,
    })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[aria-label="payment.packs.next"]').trigger('click')
    const buttons = () => wrapper.findAll('button').filter(b => b.text() === 'admin.subscriptions.revokePack')
    await buttons()[0].trigger('click')
    expect(wrapper.text()).toContain('admin.subscriptions.revokePackHint')
    expect(revokePack).not.toHaveBeenCalled()
    await buttons()[1].trigger('click')
    await flushPromises()
    expect(revokePack).toHaveBeenCalledWith(27, 'second')
    expect(revoke).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('$16.19')
    expect(wrapper.text()).not.toContain('payment.packs.available')
    expect(wrapper.text()).not.toContain('payment.packs.remaining')
    expect(wrapper.text()).toContain('payment.packs.starts')
    expect(wrapper.get('[role="progressbar"]').attributes('aria-valuenow')).toBe('68')
    expect(wrapper.text()).toContain('$33.81 / $50.00')
    expect(wrapper.find('[aria-label="payment.packs.next"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('does not fall back to full revocation when a pack key is missing', async () => {
    listSubscriptions.mockResolvedValueOnce({
      items: [{ id: 5, user_id: 17, status: 'active', pack_summary: { packs: [
        { amount_usd: 50, used_usd: 1, starts_at: '2026-01-01', expires_at: '2098-02-02' },
      ], amount_usd: 50, remaining_usd: 49 } }],
      total: 1, pages: 1,
    })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === 'admin.subscriptions.revokePack')!.trigger('click')
    expect(showError).toHaveBeenCalledWith('admin.subscriptions.packChanged')
    expect(revoke).not.toHaveBeenCalled()
    expect(revokePack).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('pages quota and expiry together without switching another user’s row', async () => {
    const pack_summary = {
      amount_usd: 220, remaining_usd: 110.30,
      packs: [
        { amount_usd: 110, used_usd: 109.7, starts_at: '2026-01-01T10:00:00Z', expires_at: '2097-01-31T10:00:00Z' },
        { amount_usd: 110, used_usd: 0, starts_at: '2026-01-03T10:00:00Z', expires_at: '2098-02-02T10:00:00Z' },
      ],
    }
    listSubscriptions.mockResolvedValueOnce({
      items: [1, 2].map(id => ({ id, user_id: id, status: 'active', pack_summary, expires_at: pack_summary.packs[1].expires_at })),
      total: 2, pages: 1,
    })
    const wrapper = mountView()
    await flushPromises()
    const rows = wrapper.findAll('[data-testid="pack-usage"]')
    expect(rows).toHaveLength(2)
    for (const row of rows) {
      expect(row.text()).not.toContain('$110.30')
      expect(row.text()).not.toContain('payment.packs.available')
      expect(row.text()).not.toContain('payment.packs.remaining')
      expect(row.text()).toContain('payment.packs.starts')
    }
    expect(wrapper.text()).not.toContain('2098')
    await rows[0].get('[aria-label="payment.packs.next"]').trigger('click')
    expect(rows[0].text()).toContain('$0.00 / $110.00')
    expect(rows[1].text()).toContain('$109.70 / $110.00')
    expect(wrapper.text()).toContain('2098')
    expect(wrapper.text()).toContain('2097')
    wrapper.unmount()
  })

  it('searches current users when assigning a subscription', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const wrapper = mountView()
    try {
      await flushPromises()
      await wrapper.findAll('button')
        .find((button) => button.text() === 'admin.subscriptions.assignSubscription')!
        .trigger('click')
      const search = wrapper.get('[data-assign-user-search] input')
      await search.trigger('focus')
      await search.setValue('  example.com  ')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()

      expect(listUsers).toHaveBeenCalledWith(1, 30, {
        search: 'example.com', sort_by: 'email', sort_order: 'asc'
      })
      expect(searchUsageUsers).not.toHaveBeenCalled()
      const picker = wrapper.get('[data-assign-user-search]')
      expect(picker.text()).toContain('reader@example.com')
      expect(picker.text()).not.toContain('deleted@example.com')
      await picker.get('button').trigger('click')
      expect((search.element as HTMLInputElement).value).toBe('reader@example.com')
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it.each(['another', ''])('clears the assignment user immediately when input changes to %j', async (keyword) => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const wrapper = mountView()
    try {
      await flushPromises()
      await wrapper.findAll('button')
        .find((button) => button.text() === 'admin.subscriptions.assignSubscription')!
        .trigger('click')
      const form = wrapper.get('#assign-subscription-form')
      form.getComponent({ name: 'Select' }).vm.$emit('update:modelValue', 3)
      const search = wrapper.get('[data-assign-user-search] input')
      await search.trigger('focus')
      await search.setValue('reader')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()
      await wrapper.get('[data-assign-user-search] button').trigger('click')

      await search.setValue(keyword)
      await form.trigger('submit')
      await flushPromises()

      expect(assignSubscription).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('admin.subscriptions.pleaseSelectUser')
      expect(listUsers).toHaveBeenCalledTimes(1)

      listUsers.mockResolvedValue({ items: [{ id: 84, email: 'another@example.com' }] })
      await search.trigger('focus')
      await search.setValue('another')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()
      await wrapper.get('[data-assign-user-search] button').trigger('click')
      await form.trigger('submit')
      await flushPromises()

      expect(assignSubscription).toHaveBeenCalledTimes(1)
      expect(assignSubscription).toHaveBeenCalledWith({
        user_id: 84, group_id: 3, validity_days: 30
      })
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it('keeps deleted users available when filtering subscription history', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const wrapper = mountView()
    try {
      await flushPromises()
      const search = wrapper.get('[data-filter-user-search] input')
      await search.trigger('focus')
      await search.setValue('deleted')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()

      expect(searchUsageUsers).toHaveBeenCalledWith('deleted')
      expect(listUsers).not.toHaveBeenCalled()
      const picker = wrapper.get('[data-filter-user-search]')
      expect(picker.text()).toContain('deleted@example.com')
      await picker.get('button').trigger('click')
      expect(listSubscriptions).toHaveBeenLastCalledWith(
        1, expect.any(Number), expect.objectContaining({ user_id: 14 }), expect.any(Object)
      )
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it('renders the user email as a link to that user filtered usage records', async () => {
    const wrapper = mountView()

    await flushPromises()

    const link = wrapper.getComponent(RouterLinkStub)
    expect(link.text()).toBe('reader@example.com')
    expect(link.props('to')).toEqual({ path: '/admin/usage', query: { user_id: 42 } })
  })

  it('uses the user ID label for the usage link when username mode has no username', async () => {
    localStorage.setItem('subscription-user-column-mode', 'username')
    listSubscriptions.mockResolvedValue({
      items: [{
        id: 9,
        user_id: 42,
        group_id: 3,
        status: 'active',
        starts_at: '2026-01-01T00:00:00Z',
        expires_at: null,
        daily_usage_usd: 0,
        weekly_usage_usd: 0,
        monthly_usage_usd: 0,
        daily_window_start: null,
        weekly_window_start: null,
        monthly_window_start: null,
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
        user: { email: 'reader@example.com' }
      }],
      total: 1,
      pages: 1
    })

    const wrapper = mountView()
    await flushPromises()

    const link = wrapper.getComponent(RouterLinkStub)
    expect(link.text()).toBe('User #42')
    expect(link.props('to')).toEqual({ path: '/admin/usage', query: { user_id: 42 } })
  })
})
