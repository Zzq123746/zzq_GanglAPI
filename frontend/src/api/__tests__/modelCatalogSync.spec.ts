import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../client'
import { MODEL_CATALOG_CHANGED, MODEL_CATALOG_STORAGE_KEY } from '@/utils/modelCatalogSync'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))
const originalAdapter = apiClient.defaults.adapter
const changed = vi.fn()
beforeEach(() => {
  changed.mockClear()
  localStorage.removeItem(MODEL_CATALOG_STORAGE_KEY)
  window.addEventListener(MODEL_CATALOG_CHANGED, changed)
})
afterEach(() => {
  apiClient.defaults.adapter = originalAdapter
  window.removeEventListener(MODEL_CATALOG_CHANGED, changed)
  vi.restoreAllMocks()
})

describe('model catalog save notifications', () => {
  it.each(['/admin/channels/1', '/admin/groups/2/rate-multipliers', '/admin/settings', '/admin/users/7'])('notifies all local pages after a successful change to %s', async url => {
    apiClient.defaults.adapter = async config => ({ status: 200, statusText: 'OK', headers: {}, config, data: { code: 0, data: { ok: true } } })
    await apiClient.put(url, {})
    expect(changed).toHaveBeenCalledTimes(1)
    expect(localStorage.getItem(MODEL_CATALOG_STORAGE_KEY)).toBeTruthy()
  })

  it('does not broadcast reads, failed saves or unrelated mutations', async () => {
    apiClient.defaults.adapter = async config => ({ status: 200, statusText: 'OK', headers: {}, config, data: { code: 0, data: {} } })
    await apiClient.get('/admin/channels')
    await apiClient.post('/auth/login', {})
    expect(changed).not.toHaveBeenCalled()
    apiClient.defaults.adapter = async config => ({ status: 200, statusText: 'OK', headers: {}, config, data: { code: 400, message: 'invalid prices' } })
    await expect(apiClient.put('/admin/channels/1', {})).rejects.toMatchObject({ message: 'invalid prices' })
    expect(changed).not.toHaveBeenCalled()
  })

  it('preserves successful saves when browser storage is blocked', async () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('storage blocked') })
    apiClient.defaults.adapter = async config => ({ status: 200, statusText: 'OK', headers: {}, config, data: { code: 0, data: { id: 1 } } })
    expect((await apiClient.put('/admin/channels/1', {})).data).toEqual({ id: 1 })
    expect(changed).toHaveBeenCalledTimes(1)
  })
})
