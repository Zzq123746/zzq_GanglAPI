import { describe, expect, it } from 'vitest'
import { homeModelContextRange, homeModelSavingsPercent, summarizeHomeModelPricing, summarizeHomeModelReference } from '../homeModelPricing'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import type { UserPricingInterval } from '@/api/channels'

const group = (overrides: Partial<ModelPlazaGroup> = {}): ModelPlazaGroup => ({
  id: 1, name: 'Standard', description: '', platform: 'openai', subscription_type: 'standard',
  rate_multiplier: .5, peak_rate_enabled: false, peak_start: '', peak_end: '', peak_rate_multiplier: 1,
  is_exclusive: false, image_rate_independent: false, image_rate_multiplier: 1,
  video_rate_independent: false, video_rate_multiplier: 1, long_context_pricing_enabled: false,
  models: [], ...overrides,
})
const model = (overrides: Partial<PlazaModel> = {}): PlazaModel => ({
  name: 'test-model', platform: 'openai', official_pricing: null,
  pricing: {
    billing_mode: 'token', input_price: 2e-6, output_price: 8e-6,
    cache_write_price: .5e-6, cache_read_price: .2e-6,
    image_input_price: null, image_output_price: null, per_request_price: null, intervals: [],
  }, ...overrides,
})
const tier = (overrides: Partial<UserPricingInterval> = {}): UserPricingInterval => ({
  min_tokens: 0, max_tokens: null, input_price: null, output_price: null,
  cache_write_price: null, cache_read_price: null, per_request_price: null, ...overrides,
})
const official = (overrides: Partial<NonNullable<PlazaModel['official_pricing']>> = {}): NonNullable<PlazaModel['official_pricing']> => ({
  input_price: 10e-6, output_price: 50e-6, cache_write_price: null, cache_read_price: 1e-6, ...overrides,
})
const row = (result: ReturnType<typeof summarizeHomeModelPricing>, key: string) => result.rows.find(item => item.key === key)?.price

describe('homepage model price summaries', () => {
  it('uses per-million units and the user override, including a zero multiplier', () => {
    const result = summarizeHomeModelPricing(model(), group({ user_rate_multiplier: .25 }))
    expect(result.unit).toBe('tokens')
    expect(row(result, 'input')).toBe('$0.50')
    expect(row(result, 'output')).toBe('$2.00')
    expect(row(summarizeHomeModelPricing(model(), group({ user_rate_multiplier: 0 })), 'input')).toBe('$0.00')
  })

  it('shows exact first-tier prices and their applicable tier', () => {
    const result = summarizeHomeModelPricing(model({
      long_context_basis: 'marginal',
      time_pricing: { timezone: 'Asia/Shanghai', periods: [{ start_time: '09:00', end_time: '18:00', multiplier: 2 }] },
      pricing: { ...model().pricing!, reasoning_effort_multipliers: { high: 1.5 }, intervals: [
        tier({ max_tokens: 1000, input_price: 3e-6 }),
        tier({ min_tokens: 1001, input_multiplier: 2, output_multiplier: 2, cache_read_multiplier: 2 }),
      ] },
    }), group({ peak_rate_enabled: true, peak_rate_multiplier: 1.1 }))
    expect(row(result, 'input')).toBe('$1.50')
    expect(row(result, 'output')).toBe('$4.00')
    expect(result.tierLabel).toBe('≤1K')
    expect(result.notes).toEqual(['tiered', 'time', 'peak', 'reasoning'])
    expect(result.basis).toBe('marginal')
  })

  it('keeps an unknown first-tier price instead of borrowing from a later tier', () => {
    const result = summarizeHomeModelPricing(model({ pricing: { ...model().pricing!, input_price: null, intervals: [tier(), tier({ min_tokens: 1001, input_price: 1e-6 })] } }), group())
    expect(row(result, 'input')).toBe('-')
    expect(row(result, 'output')).toBe('$4.00')
  })

  it('uses independent image and video rates without per-million scaling', () => {
    const image = model({ pricing: { ...model().pricing!, billing_mode: 'image', per_request_price: .04 } })
    const video = model({ pricing: { ...model().pricing!, billing_mode: 'video', per_request_price: 2 } })
    const imageResult = summarizeHomeModelPricing(image, group({ image_rate_independent: true, image_rate_multiplier: .25, user_rate_multiplier: .8 }))
    const videoResult = summarizeHomeModelPricing(video, group({ video_rate_independent: true, video_rate_multiplier: .1 }))
    expect(imageResult.unit).toBe('image')
    expect(row(imageResult, 'request')).toBe('$0.01')
    expect(videoResult.unit).toBe('request')
    expect(row(videoResult, 'request')).toBe('$0.20')
  })

  it('shows the first configured request-tier price instead of a range or the base price', () => {
    const result = summarizeHomeModelPricing(model({ pricing: { ...model().pricing!, billing_mode: 'per_request', per_request_price: 9, intervals: [tier({ per_request_price: .1 }), tier({ per_request_price: .3 })] } }), group())
    expect(result.unit).toBe('request')
    expect(row(result, 'request')).toBe('$0.05')
    expect(result.notes).toContain('tiered')
  })

  it.each([Number.NaN, Number.POSITIVE_INFINITY, -1])('never emits invalid amounts or silently defaults invalid rate %s', invalid => {
    const badPrices = summarizeHomeModelPricing(model({ pricing: { ...model().pricing!, input_price: invalid, output_price: invalid } }), group())
    expect(row(badPrices, 'input')).toBe('-')
    expect(row(badPrices, 'output')).toBe('-')
    expect(row(summarizeHomeModelPricing(model(), group({ rate_multiplier: invalid })), 'input')).toBe('-')
  })

  it('keeps absent pricing unknown and does not invent cache prices', () => {
    expect(summarizeHomeModelPricing(model({ pricing: null }), group()).rows).toEqual([
      { key: 'input', price: '-', officialPrice: null }, { key: 'output', price: '-', officialPrice: null },
    ])
  })

  it('keeps explicitly free inputs at zero rather than treating them as missing', () => {
    expect(row(summarizeHomeModelPricing(model({ pricing: { ...model().pricing!, input_price: 0 } }), group()), 'input')).toBe('$0.00')
  })

  it('includes only input and output on token cards and their tiers even when cache pricing is configured', () => {
    const result = summarizeHomeModelPricing(model({ pricing: {
      ...model().pricing!,
      cache_write_1h_price: 2e-6,
      cache_write_12h_price: 4e-6,
      intervals: [tier(), tier({ cache_write_multiplier: 2 })],
    } }), group({ user_rate_multiplier: .25 }))
    expect(result.rows.map(row => row.key)).toEqual(['input', 'output'])
    for (const tier of result.tiers) expect(tier.rows.map(row => row.key)).toEqual(['input', 'output'])
  })

  it('uses only backend paid tiers even when official tiers and the group flag differ', () => {
    const result = summarizeHomeModelPricing(model({
      pricing: { ...model().pricing!, intervals: [tier({ input_price: 1e-6, output_price: 3e-6 })] },
    }), group({ long_context_pricing_enabled: false }), official({ input_price: 20e-6, output_price: 80e-6,
      intervals: [tier({ input_price: 20e-6 }), tier({ input_price: 40e-6 })] }))
    expect(row(result, 'input')).toBe('$0.50')
    expect(row(result, 'output')).toBe('$1.50')
  })

  it('compares catalog prices per million without applying the user or group rate to the official side', () => {
    const result = summarizeHomeModelPricing(model(), group({ user_rate_multiplier: .25 }), official({ cache_read_price: 1.25e-8 }))
    expect(result.rows).toMatchObject([
      { key: 'input', price: '$0.50', officialPrice: '$10.00' },
      { key: 'output', price: '$2.00', officialPrice: '$50.00' },
    ])
    expect(result.rows[0].officialRatio).toBeCloseTo(.5 / 7 / 10)
    expect(result.rows[1].officialRatio).toBeCloseTo(2 / 7 / 50)
  })

  it.each([
    { input: 1, output: 5, percent: 98.57 },
    { input: 7, output: 35, percent: 90 },
    { input: 5, output: 25, percent: 92.85 },
    { input: 2, output: 15, percent: 95.71 },
    { input: 10, output: 50, percent: 85.71 },
    { input: 1, output: 50, percent: 85.71 },
    { input: 7, output: 70, percent: 80 },
    { input: 0, output: 0, percent: 100 },
    { input: .000000001, output: .000000005, percent: 99.99 },
    { input: 69.999999, output: 5, percent: null },
    { input: 70, output: 350, percent: null },
    { input: 140, output: 5, percent: null },
  ])('uses the confirmed (1/7) comparison rule for input=$input, output=$output', ({ input, output, percent }) => {
    const quote = summarizeHomeModelPricing(model({ pricing: {
      ...model().pricing!, input_price: input / 1_000_000, output_price: output / 1_000_000,
    } }), group({ rate_multiplier: 1 }), official())
    expect(quote.rows[0].officialRatio).toBeCloseTo(input / 7 / 10)
    expect(quote.rows[1].officialRatio).toBeCloseTo(output / 7 / 50)
    expect(homeModelSavingsPercent(quote)).toBe(percent)
  })

  it('uses raw prices before display rounding and applies the account multiplier once', () => {
    const rawInput = 7.0000000001e-6
    const quote = summarizeHomeModelPricing(model({ pricing: {
      ...model().pricing!, input_price: rawInput, output_price: 35e-6,
    } }), group({ rate_multiplier: 3, user_rate_multiplier: .5 }), official())
    expect(quote.rows[0].officialRatio).toBe((1 / 7) * ((rawInput * .5) / 10e-6))
    expect(homeModelSavingsPercent(quote)).toBe(94.99)
    const free = summarizeHomeModelPricing(model(), group({ user_rate_multiplier: 0 }), official())
    expect(homeModelSavingsPercent(free)).toBe(100)
  })

  it.each([null, 0, -1, Number.NaN, Number.POSITIVE_INFINITY])('does not claim savings with an invalid official input price %s', input_price => {
    const quote = summarizeHomeModelPricing(model(), group(), official({ input_price }))
    expect(quote.rows[0].officialRatio).toBeUndefined()
    expect(homeModelSavingsPercent(quote)).toBeNull()
  })

  it('omits comparison ratios for missing prices, invalid multipliers and request billing', () => {
    for (const quote of [
      summarizeHomeModelPricing(model({ pricing: null }), group(), official()),
      summarizeHomeModelPricing(model(), group({ rate_multiplier: -1 }), official()),
      summarizeHomeModelPricing(model(), group({ rate_multiplier: Number.NaN }), official()),
      summarizeHomeModelPricing(model(), group(), undefined),
      summarizeHomeModelPricing(model({ pricing: { ...model().pricing!, billing_mode: 'image', per_request_price: .2 } }), group(), official()),
      summarizeHomeModelReference(official()),
    ]) {
      expect(quote?.rows.every(row => row.officialRatio == null)).toBe(true)
      expect(homeModelSavingsPercent(quote)).toBeNull()
    }
    expect(homeModelSavingsPercent(null)).toBeNull()
  })

  it('shows an official-only quote and distinguishes an explicit zero from unknown values', () => {
    const result = summarizeHomeModelPricing(model({ pricing: null }), group(), official({ input_price: Number.NaN, output_price: 0, cache_read_price: 1e-6 }))
    expect(result.rows).toEqual([
      { key: 'input', price: '-', officialPrice: null },
      { key: 'output', price: '-', officialPrice: '$0.00' },
    ])
    expect(summarizeHomeModelPricing(model(), group()).rows.every(item => item.officialPrice === null)).toBe(true)
  })

  it('keeps reference-only models unlisted on the site and omits entirely unknown references', () => {
    const result = summarizeHomeModelReference(official({ output_price: null }))
    expect(result?.rows).toEqual([
      { key: 'input', price: '-', officialPrice: '$10.00' },
      { key: 'output', price: '-', officialPrice: null },
    ])
    expect(summarizeHomeModelReference(official({ input_price: null, output_price: null, cache_read_price: 1e-6 }))).toBeNull()
    expect(summarizeHomeModelReference()).toBeNull()
  })

  it('matches the official context at the paid tier lower bound and handles a shorter official tier', () => {
    const result = summarizeHomeModelPricing(model({
      pricing: { ...model().pricing!, intervals: [tier({ min_tokens: 1000, max_tokens: 4000 })] },
    }), group(), official({ intervals: [
      tier({ min_tokens: 3000, input_price: 99e-6 }),
      tier({ max_tokens: 1000, input_price: 5e-6 }),
      tier({ min_tokens: 1000, max_tokens: 3000, input_price: 20e-6, cache_read_price: 2e-6 }),
    ] }))
    expect(result.rows.map(item => item.officialPrice)).toEqual(['$20.00', null])
    expect(result.comparisonContext).toEqual({ minTokens: 1000, maxTokens: 3000 })
  })

  it('avoids non-overlapping official tiers and never compares token prices with per-unit prices', () => {
    const result = summarizeHomeModelPricing(model({
      pricing: { ...model().pricing!, intervals: [tier({ max_tokens: 1000 })] },
    }), group(), official({ intervals: [tier({ min_tokens: 1000, input_price: 99e-6 })] }))
    expect(result.rows.every(item => item.officialPrice === null)).toBe(true)
    expect(result.comparisonContext).toBeUndefined()
    expect(homeModelSavingsPercent(result)).toBeNull()
    for (const billing_mode of ['image', 'video', 'per_request'] as const) {
      const quote = summarizeHomeModelPricing(model({
        pricing: { ...model().pricing!, billing_mode, per_request_price: .2 },
      }), group(), official())
      expect(quote.rows).toEqual([{ key: 'request', price: '$0.10', officialPrice: null }])
    }
  })

  it('clamps negative independent video rates to zero like the plaza', () => {
    const result = summarizeHomeModelPricing(model({ pricing: {
      ...model().pricing!, billing_mode: 'video', per_request_price: 2,
    } }), group({ video_rate_independent: true, video_rate_multiplier: -1 }))
    expect(row(result, 'request')).toBe('$0.00')
  })

  it('keeps every displayed price on the first context tier even when later prices are cheaper', () => {
    const result = summarizeHomeModelPricing(model({ pricing: {
      ...model().pricing!, intervals: [
        tier({ min_tokens: 272001, input_price: 1e-6, output_price: 2e-6, cache_read_price: .1e-6 }),
        tier({ min_tokens: 0, max_tokens: 272000, input_price: 10e-6, output_price: 50e-6, cache_read_price: 1e-6 }),
      ],
    } }), group({ rate_multiplier: .1 }))
    expect(row(result, 'input')).toBe('$1.00')
    expect(row(result, 'output')).toBe('$5.00')
    expect(result.tierLabel).toBe('≤272K')
    expect(result.rows.every(row => !row.price.includes('–'))).toBe(true)
  })

  it('uses real higher-tier multipliers and the same group rate for the popup', () => {
    const result = summarizeHomeModelPricing(model({ pricing: { ...model().pricing!, intervals: [
      tier({ min_tokens: 272000, input_multiplier: 2, output_multiplier: 1.5, cache_read_multiplier: 2 }),
      tier({ min_tokens: 0, max_tokens: 272000 }),
    ] } }), group({ user_rate_multiplier: .25 }))
    expect(result.tiers.map(t => [t.minTokens, t.maxTokens])).toEqual([[0, 272000], [272000, null]])
    expect(result.tiers[0].rows).toEqual(result.rows.map(({ key, price }) => ({ key, price })))
    expect(result.tiers[1].rows).toEqual([{ key: 'input', price: '$1.00' }, { key: 'output', price: '$3.00' }])
    expect(homeModelContextRange(0, 272000)).toBe('0 < Token ≤ 272K')
    expect(homeModelContextRange(272000, null)).toBe('Token > 272K')
    expect(homeModelContextRange(272001, 1000000)).toBe('272001 < Token ≤ 1M')
  })
})
