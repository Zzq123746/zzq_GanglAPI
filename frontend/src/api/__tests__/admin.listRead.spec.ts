import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest'
import { readAdminList } from '../admin/listRead'
import { adminPaymentAPI } from '../admin/payment'
import { getBatchUsage, deleteAccount } from '../admin/accounts'

const client = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), delete: vi.fn() }))
vi.mock('../client', () => ({ apiClient: client }))

describe('admin list retry policy', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.resetAllMocks()
  })
  afterEach(() => {
    localStorage.clear()
    vi.useRealTimers()
  })

  it.each([{ status: 502 }, { status: 504 }, { status: 0, code: 'ERR_NETWORK' }])('retries %o once with the same query', async failure => {
    client.get.mockRejectedValueOnce(failure).mockResolvedValue({ data: { items: [], total: 2 } })
    const result = adminPaymentAPI.getOrders({ page: 2, keyword: 'filter' })
    await vi.advanceTimersByTimeAsync(501)
    expect((await result).data.total).toBe(2)
    expect(client.get).toHaveBeenCalledTimes(2)
    expect(client.get.mock.calls[1][1].params).toEqual({ page: 2, keyword: 'filter' })
  })

  it.each([{ status: 401 }, { status: 429 }, { status: 403 }, { status: 503, retry_after_seconds: 60 }, { code: 'ERR_CANCELED' }])('does not retry %o', async failure => {
    client.get.mockRejectedValue(failure)
    await expect(readAdminList('/admin/accounts', {})).rejects.toBe(failure)
    expect(client.get).toHaveBeenCalledTimes(1)
  })

  it.each(['abort', 'session', 'exhausted'])('stops on %s', async reason => {
    const controller = new AbortController()
    const failure = { status: 503 }
    client.get.mockRejectedValue(failure)
    const pending = readAdminList('/admin/accounts', { signal: controller.signal }).catch(e => e)
    await vi.advanceTimersByTimeAsync(100)
    if (reason === 'abort') controller.abort()
    if (reason === 'session') localStorage.setItem('auth_token', 'changed')
    await vi.advanceTimersByTimeAsync(2000)
    expect(await pending).toBe(failure)
    expect(client.get).toHaveBeenCalledTimes(reason === 'exhausted' ? 2 : 1)
  })

  it('rejects a proxy error page but allows a conditional 304 response', async () => {
    client.get.mockResolvedValueOnce({ status: 200, data: '<html>Unavailable</html>' })
    await expect(readAdminList('/admin/accounts', {})).rejects.toThrow('Invalid admin list response')
    client.get.mockResolvedValueOnce({ status: 304 })
    expect((await readAdminList('/admin/accounts', {})).status).toBe(304)
  })

  it('never replays a payment action, account deletion or quota probe', async () => {
    const failure = { status: 504 }
    client.post.mockRejectedValue(failure)
    client.delete.mockRejectedValue(failure)
    await expect(adminPaymentAPI.refundOrder(1, { amount: 1, reason: 'mock' })).rejects.toBe(failure)
    await expect(adminPaymentAPI.confirmManualPayment(1, { amount: 1, trade_no: 'mock' })).rejects.toBe(failure)
    await expect(getBatchUsage([1], true)).rejects.toBe(failure)
    await expect(deleteAccount(1)).rejects.toBe(failure)
    expect(client.post).toHaveBeenCalledTimes(3)
    expect(client.delete).toHaveBeenCalledTimes(1)
  })
})
