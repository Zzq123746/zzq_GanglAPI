import type { HomeModelPricingResponse, HomePricingGroup, HomePricingModel } from '@/api/modelPlaza'
import { homeModelCatalog, type HomeModelFamily } from '@/constants/homeModelCatalog'
import { platformDisplayName } from '@/constants/platformCatalog'
import { comparePlazaGroups, plazaRequestRate } from './modelPlazaPricing'
import { homeModelSavingsPercent, summarizeHomeModelPricing, summarizeHomeModelReference } from './homeModelPricing'

export type HomeCardFamily = HomeModelFamily | 'other'

function modelIdentity(name: string, platform: string): { family: HomeCardFamily; provider: string } {
  const model = name.toLowerCase().split('/').at(-1) || ''
  if (model.startsWith('claude')) return { family: 'claude', provider: 'Anthropic' }
  if (model.startsWith('gemini')) return { family: 'gemini', provider: 'Google' }
  if (/^(gpt|chatgpt|codex|o\d|dall-e|sora|text-embedding)/.test(model)) return { family: 'gpt', provider: 'OpenAI' }
  if (platform === 'anthropic') return { family: 'claude', provider: 'Anthropic' }
  if (platform === 'gemini') return { family: 'gemini', provider: 'Google' }
  // Other vendors and custom model IDs remain visible without inventing a vendor.
  return { family: 'other', provider: platformDisplayName(platform) || platform }
}

function modelCard(model: HomePricingModel, group: HomePricingGroup, data: HomeModelPricingResponse) {
  const metadata = homeModelCatalog.find(card => card.id === model.name.toLowerCase())
  const reference = model.official_pricing === undefined ? data.official_pricing?.[model.name] : model.official_pricing
  const quote = model.pricing ? summarizeHomeModelPricing(model, group, reference) : summarizeHomeModelReference(reference)
  const rate = model.pricing ? plazaRequestRate(model, {
    rateMultiplier: group.rate_multiplier, userRateMultiplier: group.user_rate_multiplier,
    imageRateIndependent: group.image_rate_independent, imageRateMultiplier: group.image_rate_multiplier,
    videoRateIndependent: group.video_rate_independent, videoRateMultiplier: group.video_rate_multiplier,
  }) : null
  return {
    id: model.name,
    created: model.created ?? 0,
    key: JSON.stringify([model.platform, model.name]),
    platform: model.platform,
    ...modelIdentity(model.name, model.platform),
    descriptionKey: metadata?.descriptionKey,
    tagKeys: metadata?.tagKeys ?? [],
    group,
    rate: rate != null && Number.isFinite(rate) && rate >= 0 ? rate : null,
    quote,
    hasSitePricing: model.pricing != null,
    savingsPercent: homeModelSavingsPercent(quote),
  }
}

/** Match plaza group order. Each platform/model uses one complete group quote. */
export function buildHomeModelCards(data: HomeModelPricingResponse, monitorGroups: HomePricingGroup[] = []) {
  const cards: ReturnType<typeof modelCard>[] = []
  const seen = new Set<string>()
  for (const group of [...data.groups].sort(comparePlazaGroups).concat(monitorGroups)) {
    for (const model of group.models) {
      const key = JSON.stringify([model.platform, model.name])
      if (seen.has(key)) continue
      seen.add(key)
      cards.push(modelCard(model, group, data))
    }
  }
  return newestFirst(cards)
}

const versionOrder = new Intl.Collator('en', { numeric: true })

function seriesVersion(id: string) {
  const match = id.toLowerCase().match(/(?:^|\/)(gpt|gemini|claude-[a-z]+)-(\d+(?:[.-]\d+)?)(?:-|$)/)
  return match && { series: match[1], version: match[2].replace('-', '.') }
}

// Keep dated models in release order. Insert unlisted versions before the next
// older model of their series without assigning them a fictitious release date.
function newestFirst(cards: ReturnType<typeof modelCard>[]) {
  const ordered = cards.filter(card => card.created > 0).sort((a, b) => b.created - a.created)
  for (const card of cards) {
    if (card.created > 0) continue
    const current = seriesVersion(card.id)
    const index = current ? ordered.findIndex(other => {
      const candidate = seriesVersion(other.id)
      return candidate?.series === current.series && versionOrder.compare(current.version, candidate.version) > 0
    }) : -1
    if (index < 0) ordered.push(card)
    else ordered.splice(index, 0, card)
  }
  return ordered
}
