import { describe, expect, it } from 'vitest'
import { buildHomeModelCards } from '../homeModelCards'
import type { HomePricingGroup, HomePricingModel } from '@/api/modelPlaza'

const model = (name: string, platform = 'openai'): HomePricingModel => ({
  name, platform, pricing: { billing_mode: 'token', input_price: 2e-6, output_price: 8e-6 },
  official_pricing: { input_price: 10e-6, output_price: 50e-6, cache_read_price: null, cache_write_price: null },
})
const group = (models: HomePricingModel[], fields: Partial<HomePricingGroup> = {}): HomePricingGroup => ({
  id: 1, name: 'Standard', platform: 'openai', rate_multiplier: 1,
  peak_rate_enabled: false, image_rate_independent: false, image_rate_multiplier: 1,
  video_rate_independent: false, video_rate_multiplier: 1,
  models, ...fields,
})

describe('live homepage model cards', () => {
  it('orders by catalog date, also including monitor-only models without overriding prices', () => {
    const cards = buildHomeModelCards({ groups: [group([
      { ...model('gpt-6.2-astra'), created: 100 },
      { ...model('gpt-6-sol'), created: 200 },
    ])] }, [group([
      { ...model('gpt-6-sol'), pricing: null },
      { ...model('gpt-6-luna'), created: 300, pricing: null },
    ])])
    expect(cards.map(card => card.id)).toEqual(['gpt-6-luna', 'gpt-6-sol', 'gpt-6.2-astra'])
    expect(cards[1].hasSitePricing).toBe(true)
  })

  it('slots new unlisted versions ahead of older versions, keeping same-date order', () => {
    const cards = buildHomeModelCards({ groups: [group([
      { ...model('gpt-5.6-sol'), created: 100 },
      { ...model('gpt-6.2-astra'), created: 200 },
      { ...model('gpt-6.2-sol'), created: 200 },
      model('gpt-6.3-astra'), model('gpt-6.10-sol'),
    ])] })
    expect(cards.map(card => card.id)).toEqual(['gpt-6.10-sol', 'gpt-6.3-astra', 'gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-5.6-sol'])
  })

  it('lists every offered model, including future IDs, without inserting metadata-only models', () => {
    const models = Array.from({ length: 45 }, (_, i) => model(`gpt-future-${i}`))
    const cards = buildHomeModelCards({ groups: [group(models)] })
    expect(cards.map(card => card.id)).toEqual(models.map(model => model.name))
    expect(cards.every(card => card.family === 'gpt')).toBe(true)
    expect(buildHomeModelCards({ groups: [] })).toEqual([])
  })

  it('selects a whole quote using plaza order and user rates, without mixing groups', () => {
    const cards = buildHomeModelCards({ groups: [
      group([model('gpt-6.2-astra')], { id: 2, name: 'Z', rate_multiplier: .5 }),
      group([{ ...model('gpt-6.2-astra'), pricing: { input_price: 6e-6, output_price: 12e-6 } }], {
        id: 3, name: 'A', rate_multiplier: 5, user_rate_multiplier: .5,
      }),
    ] })
    expect(cards).toHaveLength(1)
    expect(cards[0].group.id).toBe(3)
    expect(cards[0].quote?.rows.map(row => row.price)).toEqual(['$3.00', '$6.00'])
    expect(cards[0].quote?.rows.map(row => row.officialPrice)).toEqual(['$10.00', '$50.00'])
  })

  it('keeps distinct platform/model identities and copies the exact model ID', () => {
    const cards = buildHomeModelCards({ groups: [group([model('Team/Model-X', 'openai'), model('Team/Model-X', 'anthropic')])] })
    expect(cards).toHaveLength(2)
    expect(new Set(cards.map(card => card.key)).size).toBe(2)
    expect(cards.map(card => card.id)).toEqual(['Team/Model-X', 'Team/Model-X'])
  })

  it('classifies bridged models by name and retains other vendors in another family', () => {
    const cards = buildHomeModelCards({ groups: [group([
      model('claude-new', 'openai'), model('google/gemini-new', 'antigravity'),
      model('gpt-new', 'anthropic'), model('deepseek-future', 'deepseek'),
    ])] })
    expect(cards.map(card => card.family)).toEqual(['claude', 'gemini', 'gpt', 'other'])
    expect(cards.map(card => card.provider)).toEqual(['Anthropic', 'Google', 'OpenAI', 'DeepSeek'])
  })

  it('respects an explicit missing plaza reference instead of borrowing an old catalog price', () => {
    const [card] = buildHomeModelCards({ groups: [group([{ ...model('gpt-6-astra'), official_pricing: null }])],
      official_pricing: { 'gpt-6-astra': model('gpt-6-astra').official_pricing! },
    })
    expect(card.quote?.rows.every(row => row.officialPrice === null)).toBe(true)
    expect(card.savingsPercent).toBeNull()
  })
})
