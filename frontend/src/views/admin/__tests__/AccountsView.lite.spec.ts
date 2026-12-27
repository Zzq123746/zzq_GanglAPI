import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'

import AccountsView from '../AccountsView.vue'
import AccountActionMenu from '@/components/admin/account/AccountActionMenu.vue'
import * as accountApi from '@/api/admin/accounts'

const {
  listAccounts,
  listWithEtag,
  getById,
  getBatchTodayStats,
  getBatchUsage,
  getUpstreamBillingProbeSettings,
  getAllProxies,
  getAllGroups,
  refreshCredentials,
  previewUpstreamGroup,
  updateAccount,
  showError,
  showWarning
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  listWithEtag: vi.fn(),
  getById: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getBatchUsage: vi.fn(),
  getUpstreamBillingProbeSettings: vi.fn(),
  getAllProxies: vi.fn(),
  getAllGroups: vi.fn(),
  refreshCredentials: vi.fn(),
  previewUpstreamGroup: vi.fn(),
  updateAccount: vi.fn(),
  showError: vi.fn(),
  showWarning: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      getById,
      listWithEtag,
      getBatchTodayStats,
      getBatchUsage,
      getUpstreamBillingProbeSettings,
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn(),
      refreshCredentials,
      previewUpstreamGroup,
      update: updateAccount
    },
    proxies: { getAllWithCount: getAllProxies },
    groups: { getAll: getAllGroups }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showWarning, showSuccess: vi.fn(), showInfo: vi.fn() })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ token: 'test-token', isSimpleMode: false })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, values?: Record<string, string | number>) => {
        if (key === 'admin.accounts.autoRefreshCountdownMinutes') return `Auto refresh: ${values?.minutes}m ${values?.seconds}s`
        if (key === 'admin.accounts.autoRefreshCountdown') return `Auto refresh: ${values?.seconds}s`
        return key
      }
    })
  }
})

const DataTableStub = defineComponent({
  props: { data: { type: Array, default: () => [] }, loading: Boolean },
  template: `
    <div>
      <template v-if="!loading"><div v-for="row in data" :key="row.id" :data-account-name="row.name">
        <slot name="cell-name" :row="row" :value="row.name" />
        <slot name="cell-status" :row="row" />
        <slot name="cell-schedulable" :row="row" />
        <slot name="cell-groups" :row="row" />
        <slot name="cell-usage" :row="row" />
        <slot name="cell-actions" :row="row" />
      </div></template>
    </div>
  `
})

const AccountGroupsCellStub = defineComponent({
  props: { groups: { type: Array, default: () => [] } },
  template: '<span data-test="account-groups">{{ groups.map(group => group.name).join(",") }}</span>'
})

const EditAccountModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null }, proxies: Array },
  template: '<div data-test="edit-account">{{ show ? account?.name : "" }}</div>'
})

const AccountTestModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="test-account">{{ show ? account?.name : "" }}</div>'
})

const AccountStatsModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="stats-account">{{ show ? account?.name : "" }}</div>'
})

function mountView(stubActionMenu = true, realUsageCell = false) {
  return mount(AccountsView, {
    attachTo: document.body,
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
        DataTable: DataTableStub,
        AccountTableActions: { template: `<div><button data-test="manual-refresh" @click="$emit('refresh')">refresh</button><button data-test="open-create" @click="$emit('create')">create</button><slot name="after" /></div>` },
        AccountTableFilters: true,

        Pagination: true,
        ConfirmDialog: true,
        AccountActionMenu: stubActionMenu,
        ImportDataModal: true,
        ReAuthAccountModal: true,
        AccountTestModal: AccountTestModalStub,
        AccountStatsModal: AccountStatsModalStub,
        ScheduledTestsPanel: true,
        SyncFromCrsModal: true,
        TempUnschedStatusModal: true,
        ErrorPassthroughRulesModal: true,
        TLSFingerprintProfilesModal: true,
        CreateAccountModal: true,
        EditAccountModal: EditAccountModalStub,
        BulkEditAccountModal: true,
        PlatformTypeBadge: true,
        AccountCapacityCell: true,
        AccountStatusIndicator: !realUsageCell,
        AccountTodayStatsCell: true,
        AccountGroupsCell: AccountGroupsCellStub,
        AccountUsageCell: !realUsageCell,
        UpstreamBillingRateCell: true,
        HelpTooltip: true,
        Icon: true,
        Teleport: stubActionMenu
      }
    }
  })
}

const listRow = {
  id: 42,
  name: 'compact row',
  platform: 'openai',
  type: 'oauth',
  status: 'active',
  schedulable: true,
  concurrency: 2,
  priority: 1,
  group_ids: [7],
  extra: {},
  credentials: {}
}

const fullAccount = {
  ...listRow,
  groups: [{ id: 7, name: 'codex', platform: 'openai' }],
  account_groups: [{ account_id: 42, group_id: 7 }],
  credentials: { api_key: 'redacted' },
  extra: { detail_only: true }
}

describe('admin AccountsView lite account list', () => {
  beforeEach(() => {
    localStorage.clear()
    listAccounts.mockReset().mockResolvedValue({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    listWithEtag.mockReset().mockResolvedValue({ notModified: true, etag: 'compact-etag', data: null })
    getById.mockReset().mockResolvedValue(fullAccount)
    getBatchTodayStats.mockReset().mockResolvedValue({ stats: {} })
    getBatchUsage.mockReset().mockResolvedValue({ usage: { '42': { five_hour: { utilization: 21 }, seven_day: { utilization: 31 } } }, errors: {} })
    getUpstreamBillingProbeSettings.mockReset().mockResolvedValue({ enabled: true })
    getAllProxies.mockReset().mockResolvedValue([])
    getAllGroups.mockReset().mockResolvedValue([{ id: 7, name: 'codex', platform: 'openai' }])
    refreshCredentials.mockReset()
    showError.mockReset()
    showWarning.mockReset()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('distinguishes failure from empty results and can retry the current list', async () => {
    listAccounts.mockRejectedValueOnce({ status: 502, requestId: 'test-request' })
    const wrapper = mountView()
    await flushPromises()
    const alert = wrapper.get('[role=alert]')
    expect(alert.text()).toContain('common.listLoad.server')
    expect(alert.text()).toContain('test-request')
    expect(getBatchTodayStats).not.toHaveBeenCalled()
    await alert.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(wrapper.text()).toContain(listRow.name)
    wrapper.unmount()
  })

  it('renders cached windows while two bounded batches run and isolates failures', async () => {
    vi.useFakeTimers()
    vi.spyOn(window, 'matchMedia').mockImplementation(() => ({
      matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()
    }) as unknown as MediaQueryList)
    const now = Date.now()
    const extra = {
      codex_usage_updated_at: new Date(now - 10000).toISOString(),
      codex_5h_used_percent: 23, codex_5h_reset_at: new Date(now + 3600000).toISOString(),
      codex_7d_used_percent: 98, codex_7d_reset_at: new Date(now - 1000).toISOString()
    }
    const items = Array.from({ length: 8 }, (_, index) => ({ ...listRow, id: index + 1, extra }))
    listAccounts.mockResolvedValue({ items, total: items.length, pages: 1 })
    const waiting: Array<{ done: () => void; fail: () => void }> = []
    getBatchUsage.mockImplementation((ids: number[]) => new Promise((resolve, reject) => {
      waiting.push({
        done: () => resolve({ usage: Object.fromEntries(ids.map(id => [id, { five_hour: { utilization: 45 } }])) }),
        fail: () => reject({ status: 504 })
      })
    }))
    const wrapper = mountView(true, true)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    expect(getBatchUsage.mock.calls.map(call => call[0])).toEqual([[1, 2, 3], [4, 5, 6]])
    const cells = wrapper.findAllComponents({ name: 'AccountUsageCell' })
    expect(cells[0].text()).toContain('common.listLoad.updatingQuota')
    expect(cells[0].text()).toContain('23%')
    expect(cells[0].text()).not.toContain('98%')
    cells[0].props('requestBatchedUsage')(items[0])
    waiting[1].done()
    await flushPromises()
    expect(getBatchUsage.mock.calls[2][0]).toEqual([7, 8])
    expect(cells[3].props('batchedUsage').five_hour.utilization).toBe(45)
    waiting[0].fail()
    await flushPromises()
    expect(cells[0].text()).toContain('quotaRefreshFailedCached')
    expect(cells[3].props('batchedUsageError')).toBeNull()
    expect(getBatchUsage).toHaveBeenCalledTimes(3)
    wrapper.unmount()
    expect(getBatchUsage.mock.calls[2][2].aborted).toBe(true)
    waiting[2].done()
  })

  it('opens each availability category on page one within the selected group', async () => {
    const availability = { available: 2, paused_503: 3, rate_limited: 1, errors: 0, unschedulable: 2, total: 8 }
    listAccounts.mockResolvedValue({ items: [listRow], total: 8, pages: 3, availability })
    const wrapper = mountView()
    await flushPromises()
    const filters = wrapper.getComponent({ name: 'AccountTableFilters' })
    filters.vm.$emit('update:filters', { group: '7', platform: 'openai', search: 'sample' })
    const buttons = wrapper.findAll('[role="group"] button[aria-pressed]')
    const statuses = ['available', 'paused_503', 'availability_rate_limited', 'error', 'unschedulable', '']
    expect(buttons).toHaveLength(statuses.length)
    for (const [index, status] of statuses.entries()) {
      await buttons[index].trigger('click')
      await flushPromises()
      expect(listAccounts).toHaveBeenLastCalledWith(1, expect.any(Number), expect.objectContaining({
        status, group: '7', platform: 'openai', search: 'sample', include_availability: '1'
      }), expect.anything())
      expect(buttons[index].attributes('aria-pressed')).toBe('true')
      expect(filters.props('filters').status).toBe(status)
    }
    wrapper.unmount()
  })

  it.each([
    {},
    { rate_limit_reset_at: '2099-01-01T00:00:00Z' },
    { overload_until: '2099-01-01T00:00:00Z' },
    { temp_unschedulable_until: '2099-01-01T00:00:00Z' }
  ])('shows the error and disables scheduling immediately on count query revocation %j', async (previousState) => {
    vi.useFakeTimers()
    listAccounts.mockResolvedValue({ items: [{ ...listRow, ...previousState }], total: 1, page: 1, page_size: 20, pages: 1 })
    const message = 'Token revoked (401)'
    const refresh = vi.spyOn(accountApi, 'refreshOpenAIQuota').mockRejectedValue({
      status: 401, reason: 'OPENAI_QUOTA_UPSTREAM_ERROR', message, metadata: { account_error_id: '42' }
    })
    const wrapper = mountView(true, true)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()
    expect(wrapper.find('button[title="admin.accounts.schedulableEnabled"]').exists()).toBe(true)
    await wrapper.get('button[title="admin.accounts.openaiQuotaReset.countTooltipLoad"]').trigger('click')
    await flushPromises()

    expect(refresh).toHaveBeenCalledTimes(1)
    expect(refresh).toHaveBeenCalledWith(42)
    expect(wrapper.findComponent({ name: 'AccountUsageCell' }).props('account')).toMatchObject({
      id: 42, status: 'error', schedulable: false, error_message: message
    })
    expect(wrapper.text()).toContain('admin.accounts.needsReauth')
    expect(wrapper.get('.badge-danger').text()).toBe('admin.accounts.status.error')
    expect(wrapper.find('button[title="admin.accounts.schedulableDisabled"]').exists()).toBe(true)
    expect(listAccounts).toHaveBeenCalledTimes(1)
    expect(getById).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('loads proxies with account counts and passes them to create and edit modals', async () => {
    const proxies = [
      { id: 1, name: 'Unused proxy', account_count: 0 },
      { id: 2, name: 'Shared proxy', account_count: 7 }
    ]
    getAllProxies.mockResolvedValue(proxies)
    const wrapper = mountView()
    await flushPromises()

    expect(getAllProxies).toHaveBeenCalledTimes(1)
    expect(wrapper.findComponent({ name: 'CreateAccountModal' }).props('proxies')).toEqual(proxies)
    expect(wrapper.findComponent(EditAccountModalStub).props('proxies')).toEqual(proxies)
    wrapper.unmount()
  })

  it('reloads proxy account counts each time the create dialog opens and keeps them on failure', async () => {
    const initial = [{ id: 2, name: 'Shared proxy', account_count: 7 }]
    const refreshed = [{ id: 2, name: 'Shared proxy', account_count: 8 }]
    getAllProxies.mockResolvedValueOnce(initial).mockResolvedValueOnce(refreshed).mockRejectedValueOnce(new Error('offline'))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = mountView()
    await flushPromises()
    const createModal = () => wrapper.findComponent({ name: 'CreateAccountModal' })
    expect(createModal().props('proxies')).toEqual(initial)

    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(2)
    expect(createModal().props('proxies')).toEqual(refreshed)

    createModal().vm.$emit('close')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(2)

    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(3)
    expect(createModal().props('proxies')).toEqual(refreshed)
    wrapper.unmount()
  })

  it('applies an older proxy response when a newer refresh fails, but never lets it overwrite a newer one', async () => {
    type ProxyList = Array<{ id: number; name: string; account_count: number }>
    const deferred = () => {
      let resolve!: (value: ProxyList) => void
      let reject!: (reason: Error) => void
      const promise = new Promise<ProxyList>((res, rej) => { resolve = res; reject = rej })
      return { promise, resolve, reject }
    }
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const createModal = (wrapper: ReturnType<typeof mountView>) => wrapper.findComponent({ name: 'CreateAccountModal' })

    // Mount request is slow; the dialog-open request fails first.
    const mountLoad = deferred()
    const openLoad = deferred()
    getAllProxies.mockReturnValueOnce(mountLoad.promise).mockReturnValueOnce(openLoad.promise)
    let wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    openLoad.reject(new Error('offline'))
    await flushPromises()
    mountLoad.resolve([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    await flushPromises()
    expect(createModal(wrapper).props('proxies')).toEqual([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    wrapper.unmount()

    // Mount request is slow; the dialog-open request succeeds first with newer counts.
    const slowMount = deferred()
    const fastOpen = deferred()
    getAllProxies.mockReset().mockReturnValueOnce(slowMount.promise).mockReturnValueOnce(fastOpen.promise)
    wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    fastOpen.resolve([{ id: 1, name: 'Shared proxy', account_count: 4 }])
    await flushPromises()
    slowMount.resolve([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    await flushPromises()
    expect(createModal(wrapper).props('proxies')).toEqual([{ id: 1, name: 'Shared proxy', account_count: 4 }])
    wrapper.unmount()
  })

  it('refreshes proxy account counts after accounts are created while the dialog stays open', async () => {
    const before = [{ id: 2, name: 'Shared proxy', account_count: 7 }]
    const after = [{ id: 2, name: 'Shared proxy', account_count: 9 }]
    getAllProxies.mockResolvedValueOnce(before).mockResolvedValueOnce(before).mockResolvedValueOnce(after)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    const createModal = wrapper.findComponent({ name: 'CreateAccountModal' })
    expect(createModal.props('proxies')).toEqual(before)

    createModal.vm.$emit('created')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(3)
    expect(createModal.props('proxies')).toEqual(after)
    wrapper.unmount()
  })

  it('syncs the selected row without clearing notes missing from the upstream', async () => {
    const account = { ...listRow, type: 'apikey', notes: 'local notes' }
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
    previewUpstreamGroup.mockResolvedValueOnce({}).mockResolvedValueOnce({ name: 'New group' })
    updateAccount.mockReset().mockResolvedValue({ ...account, name: 'New group' })
    const wrapper = mountView()
    await flushPromises()
    const sync = wrapper.get('button[aria-label="admin.accounts.upstreamBilling.saveGroup"]')
    await sync.trigger('click')
    await flushPromises()
    expect(updateAccount).not.toHaveBeenCalled()
    await sync.trigger('click')
    await flushPromises()
    expect(previewUpstreamGroup).toHaveBeenLastCalledWith({ account_id: account.id })
    expect(updateAccount).toHaveBeenCalledWith(account.id, { name: 'New group' })
    expect(wrapper.find('[data-account-name="New group"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it.each([
    ['anthropic', 'oauth'], ['anthropic', 'setup-token'], ['gemini', 'oauth']
  ])('updates %s %s usage on auto-refresh without force or unrelated probes', async (platform, type) => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    vi.spyOn(window, 'matchMedia').mockImplementation(() => ({
      matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()
    }) as unknown as MediaQueryList)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const account = { ...listRow, platform, type }
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView(true, true)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(1)
    expect(getBatchUsage).toHaveBeenCalledWith([42], false, expect.any(AbortSignal))

    const next = { ...account, extra: { session_window_utilization: 0.44, passive_usage_7d_utilization: 0.54 }, last_used_at: platform === 'gemini' ? '2026-11-16T10:00:00Z' : null }
    getBatchUsage.mockResolvedValue({ usage: { '42': { five_hour: { utilization: 44 }, seven_day: { utilization: 54 } } }, errors: {} })
    listWithEtag.mockResolvedValue({ notModified: false, etag: 'new', data: { items: [next], total: 1, pages: 1 } })
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(2)
    expect(getBatchUsage).toHaveBeenLastCalledWith([42], false, expect.any(AbortSignal))
    const cell = wrapper.findComponent({ name: 'AccountUsageCell' })
    expect(cell.props('account').last_used_at).toBe(next.last_used_at)
    expect(cell.props('batchedUsage').seven_day.utilization).toBe(54)
    cell.props('requestBatchedUsage')(cell.props('account'))
    await vi.advanceTimersByTimeAsync(1)
    expect(getBatchUsage).toHaveBeenCalledTimes(2)

    listWithEtag.mockResolvedValue({ notModified: false, etag: 'unrelated', data: { items: [{ ...next, updated_at: 'new', current_concurrency: 2, extra: { ...next.extra, unrelated: true } }], total: 1, pages: 1 } })
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('syncs a new weekly limit and its recovery without forcing probes on a list update', async () => {
    vi.useFakeTimers()
    vi.spyOn(window, 'matchMedia').mockImplementation(() => ({
      matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()
    }) as unknown as MediaQueryList)
    const reset = new Date(Date.now() + 3 * 86400000).toISOString()
    const observed = new Date().toISOString()
    const limited = { ...listRow, rate_limit_reset_at: reset, quota_limit_window: '7d',
      extra: { codex_7d_used_percent: 100, codex_7d_reset_at: reset, codex_usage_updated_at: observed } }
    listAccounts.mockResolvedValue({ items: [listRow], total: 1, pages: 1 })
    listWithEtag.mockResolvedValueOnce({ data: { items: [limited], total: 1, pages: 1 } })
      .mockResolvedValueOnce({ data: { items: [listRow], total: 1, pages: 1 } })
    getBatchUsage.mockResolvedValue({ usage: { 42: { source: 'active', updated_at: observed,
      five_hour: { utilization: 0 }, seven_day: { utilization: 100, resets_at: reset } } } })
    const wrapper = mountView(true, true)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1200)
    const cell = wrapper.findComponent({ name: 'AccountUsageCell' })
    expect(cell.props('account').quota_limit_window).toBe('7d')
    expect(getBatchUsage).toHaveBeenLastCalledWith([42], false, expect.any(AbortSignal))
    const recovered = { source: 'active', seven_day: { utilization: 0, resets_at: reset } }
    getBatchUsage.mockResolvedValue({ usage: { 42: recovered } })
    cell.vm.$emit('usage-loaded', recovered)
    await vi.advanceTimersByTimeAsync(1800)
    expect(cell.props('account').quota_limit_window).toBeUndefined()
    expect(listWithEtag).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('refreshes OpenAI OAuth usage on auto-refresh without force and isolates forced batch calls', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    vi.spyOn(window, 'matchMedia').mockImplementation(() => ({
      matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()
    }) as unknown as MediaQueryList)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))

    const acc1 = {
      ...listRow,
      id: 42,
      platform: 'openai',
      type: 'oauth',
      extra: { codex_usage_updated_at: '2026-12-24T00:00:00Z', codex_5h_used_percent: 10 }
    }
    const acc2 = {
      ...listRow,
      id: 43,
      name: 'second row',
      platform: 'openai',
      type: 'oauth',
      extra: { codex_usage_updated_at: '2026-12-24T00:00:00Z', codex_5h_used_percent: 20 }
    }
    listAccounts.mockResolvedValue({ items: [acc1, acc2], total: 2, page: 1, page_size: 20, pages: 1 })
    getBatchUsage.mockResolvedValue({
      usage: {
        '42': { five_hour: { utilization: 10 }, seven_day: { utilization: 15 } },
        '43': { five_hour: { utilization: 20 }, seven_day: { utilization: 25 } }
      },
      errors: {}
    })

    const wrapper = mountView(true, true)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(1)
    expect(getBatchUsage).toHaveBeenCalledWith([42, 43], false, expect.any(AbortSignal))

    // Auto-refresh sees codex_usage_updated_at change on acc1 -> must refetch with force=false, not force=true
    const nextAcc1 = {
      ...acc1,
      updated_at: '2026-12-24T00:05:00Z',
      extra: { codex_usage_updated_at: '2026-12-24T00:05:00Z', codex_5h_used_percent: 35 }
    }
    getBatchUsage.mockResolvedValue({
      usage: { '42': { five_hour: { utilization: 35 }, seven_day: { utilization: 40 } } },
      errors: {}
    })
    listWithEtag.mockResolvedValue({ notModified: false, etag: 'v2', data: { items: [nextAcc1, acc2], total: 2, pages: 1 } })
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(2)
    expect(getBatchUsage).toHaveBeenLastCalledWith([42], false, expect.any(AbortSignal))

    // Mixing a normal and a forced request in the same tick must NOT promote the normal account to force=true
    getBatchUsage.mockClear()
    const cells = wrapper.findAllComponents({ name: 'AccountUsageCell' })
    const queueFn = cells[0].props('requestBatchedUsage') as (account: any, options?: { force?: boolean }) => void
    const changedAcc1 = { ...nextAcc1, last_used_at: '2026-12-24T00:06:00Z' }
    queueFn(changedAcc1)
    queueFn(acc2, { force: true })
    // Queueing acc2 again without force in the same tick keeps it deduplicated in the forced batch
    queueFn(acc2)
    queueFn({ ...acc2, last_used_at: changedAcc1.last_used_at })
    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()

    expect(getBatchUsage).toHaveBeenCalledTimes(2)
    expect(getBatchUsage).toHaveBeenCalledWith([42], false, expect.any(AbortSignal))
    expect(getBatchUsage).toHaveBeenCalledWith([43], true, expect.any(AbortSignal))
    wrapper.unmount()
  })

  it('keeps lite=1 on the initial list request', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(listAccounts).toHaveBeenCalledWith(
      1,
      20,
      expect.objectContaining({ lite: '1' }),
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
    wrapper.unmount()
  })

  it('keeps existing rows mounted and busy while a manual list refresh is pending', async () => {
    const wrapper = mountView()
    await flushPromises()
    const row = wrapper.get('[data-account-name="compact row"]').element
    let finish: (value: unknown) => void = () => {}
    listAccounts.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await wrapper.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(false)
    expect(wrapper.get('[data-account-name="compact row"]').element).toBe(row)
    expect(wrapper.find('[aria-busy="true"]').attributes()).toHaveProperty('inert')
    finish({ items: [{ ...listRow, name: 'updated row' }], total: 1, page: 1, page_size: 20, pages: 1 })
    await flushPromises()
    expect(wrapper.get('[data-account-name="updated row"]').element).toBe(row)
    expect(wrapper.find('[aria-busy="true"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('still shows initial loading when no rows are available', async () => {
    let finish: (value: unknown) => void = () => {}
    listAccounts.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(true)
    finish({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    await flushPromises()
    wrapper.unmount()
  })

  it('maps group_ids through the group catalog for the table cell', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-test="account-groups"]').text()).toBe('codex')
    wrapper.unmount()
  })

  it('keeps the action menu open during internal scrolling but closes it on table scrolling', async () => {
    const wrapper = mountView(false)
    await flushPromises()

    const trigger = wrapper.findAll('button').find(button => button.text() === 'common.more')!
    await trigger.trigger('click')
    const menu = new DOMWrapper(document.body.querySelector('.action-menu-content')!)
    menu.element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(true)

    menu.get('button').element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(true)

    wrapper.getComponent(DataTableStub).element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(false)
    wrapper.unmount()
  })

  it('keeps lite=1 on automatic ETag refreshes', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const wrapper = mountView()
    await flushPromises()

    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()

    expect(listWithEtag).toHaveBeenCalledWith(
      1,
      20,
      expect.objectContaining({ lite: '1' }),
      expect.objectContaining({ etag: null })
    )
    wrapper.unmount()
  })

  it('closes the interval selector, resumes countdown and restores the saved minute interval', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 30 }))
    const wrapper = mountView()
    await flushPromises()
    const trigger = wrapper.get('button[aria-controls="account-auto-refresh-options"]')
    await trigger.trigger('click')
    expect(trigger.attributes('aria-expanded')).toBe('true')
    const interval = wrapper.get('#account-auto-refresh-options').findAll('button')
      .find(button => button.text() === 'admin.accounts.refreshInterval10m')!
    await interval.trigger('click')
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger.element)
    expect(trigger.text()).toBe('Auto refresh: 10m 00s')
    await vi.advanceTimersByTimeAsync(1000)
    expect(trigger.text()).toBe('Auto refresh: 9m 59s')
    expect(listWithEtag).not.toHaveBeenCalled()
    wrapper.unmount()

    const restored = mountView()
    await flushPromises()
    expect(restored.get('button[aria-controls="account-auto-refresh-options"]').text()).toBe('Auto refresh: 10m 00s')
    restored.unmount()
  })

  it('keeps refresh idle between requests and animates only the pending request', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    let finish: (value: unknown) => void = () => {}
    listWithEtag.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = mountView()
    await flushPromises()
    const trigger = wrapper.get('button[aria-controls="account-auto-refresh-options"]')
    expect(trigger.find('.animate-spin').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(6000)
    expect(listWithEtag).toHaveBeenCalledOnce()
    expect(trigger.find('.animate-spin').exists()).toBe(true)
    finish({ notModified: true, etag: 'compact-etag', data: null })
    await flushPromises()
    expect(trigger.find('.animate-spin').exists()).toBe(false)
    wrapper.unmount()
  })

  it('closes auto refresh options with Escape and restores focus without changing the enabled state', async () => {
    const wrapper = mountView()
    await flushPromises()
    const trigger = wrapper.get('button[aria-controls="account-auto-refresh-options"]')
    await trigger.trigger('click')
    const option = wrapper.get('#account-auto-refresh-options button')
    expect(option.attributes('aria-pressed')).toBe('false')
    await option.trigger('keydown', { key: 'Escape' })
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger.element)
    expect(trigger.text()).toBe('admin.accounts.autoRefresh')
    wrapper.unmount()
  })

  it('loads the full account by id before opening edit, test, and stats actions', async () => {
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.findAll('button').find(button => button.text().includes('common.edit'))
    expect(editButton).toBeTruthy()
    await editButton!.trigger('click')
    await flushPromises()
    expect(getById).toHaveBeenCalledWith(42)
    expect(wrapper.get('[data-test="edit-account"]').text()).toBe('compact row')

    const menu = wrapper.findComponent(AccountActionMenu)
    menu.vm.$emit('test', listRow)
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-test="test-account"]').text()).toBe('compact row')

    menu.vm.$emit('stats', listRow)
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(3)
    expect(wrapper.get('[data-test="stats-account"]').text()).toBe('compact row')
    wrapper.unmount()
  })

  it('shows the warning and patches the account after a partial Antigravity refresh', async () => {
    refreshCredentials.mockResolvedValue({
      account: { ...fullAccount, name: 'refreshed account' },
      message: 'Token refreshed, but project_id is temporarily unavailable',
      warning: 'missing_project_id_temporary'
    })
    const wrapper = mountView(false)
    await flushPromises()

    wrapper.findComponent(AccountActionMenu).vm.$emit('refresh-token', listRow)
    await flushPromises()

    expect(refreshCredentials).toHaveBeenCalledWith(42)
    expect(wrapper.get('[data-account-name]').attributes('data-account-name')).toBe('refreshed account')
    expect(showWarning).toHaveBeenCalledWith('Token refreshed, but project_id is temporarily unavailable')
    wrapper.unmount()
  })

  it('shows an error and keeps the modal closed when detail loading fails', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
    getById.mockRejectedValueOnce(new Error('detail failed'))
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.findAll('button').find(button => button.text().includes('common.edit'))
    await editButton!.trigger('click')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('detail failed')
    expect(wrapper.get('[data-test="edit-account"]').text()).toBe('')
    consoleError.mockRestore()
    wrapper.unmount()
  })
})
