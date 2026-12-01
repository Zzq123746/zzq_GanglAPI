import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getHomeModelPricing, getModelPlaza } from '../modelPlaza'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get } }))
beforeEach(() => get.mockReset())

describe('homepage price endpoint', () => {
  it('requests homepage prices separately from the protected plaza and forwards cancellation', async () => {
    const data = { groups: [] }
    get.mockResolvedValue({ data })
    const controller = new AbortController()
    expect(await getHomeModelPricing({ signal: controller.signal })).toEqual(data)
    expect(get).toHaveBeenCalledWith('/home/model-pricing', { signal: controller.signal })
    await getModelPlaza()
    expect(get).toHaveBeenLastCalledWith('/model-plaza', { signal: undefined })
  })

  it('requests catalog references for the displayed models, including those without a site quote', async () => {
    const data = { groups: [], official_pricing: { 'gpt-6-astra': { input_price: 1e-5 } } }
    get.mockResolvedValue({ data })
    expect(await getHomeModelPricing({ models: ['gpt-6-astra', 'gpt-6.1-sol'] })).toEqual(data)
    expect(get).toHaveBeenCalledWith('/home/model-pricing', {
      signal: undefined, params: { models: 'gpt-6-astra,gpt-6.1-sol' },
    })
  })
})
