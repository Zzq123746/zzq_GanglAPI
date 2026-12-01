import { BILLING_MODE_IMAGE, BILLING_MODE_TOKEN } from '@/constants/channel'
import type { HomePricingGroup, HomePricingModel, PlazaOfficialPricing } from '@/api/modelPlaza'
import type { UserPricingInterval } from '@/api/channels'
import { formatPlazaPaidPrice, plazaRequestRate, plazaTokenIntervals, plazaTierLabel } from '@/utils/modelPlazaPricing'

export type HomeModelPriceKey = 'input' | 'output' | 'request'
export type HomeModelPriceNote = 'tiered' | 'time' | 'peak' | 'reasoning'
export interface HomeModelPriceTier {
  minTokens: number
  maxTokens: number | null
  label?: string
  rows: Array<{ key: HomeModelPriceKey; price: string }>
}
export interface HomeModelPriceSummary {
  rows: Array<{ key: HomeModelPriceKey; price: string; officialPrice: string | null; officialRatio?: number }>
  tiers: HomeModelPriceTier[]
  unit: 'tokens' | 'image' | 'request'
  notes: HomeModelPriceNote[]
  tierLabel?: string
  /** Common context window for the card's two quotes, when either has tiers. */
  comparisonContext?: Pick<HomeModelPriceTier, 'minTokens' | 'maxTokens'>
  basis?: 'whole_request' | 'marginal'
}

/** Billing intervals are (min, max]; don't round thresholds into another tier. */
export function homeModelContextRange(min: number, max: number | null): string {
  const count = (value: number) => value > 0 && value % 1_000_000 === 0 ? `${value / 1_000_000}M`
    : value > 0 && value % 1000 === 0 ? `${value / 1000}K` : String(value)
  return max == null ? `Token > ${count(min)}` : `${count(min)} < Token ≤ ${count(max)}`
}

function tokenRows(source: Pick<UserPricingInterval, 'input_price' | 'output_price'> | null | undefined, rate: number): HomeModelPriceTier['rows'] {
  return [
    { key: 'input', price: formatPlazaPaidPrice(source?.input_price, rate) },
    { key: 'output', price: formatPlazaPaidPrice(source?.output_price, rate) },
  ]
}

function isPrice(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0
}

function compareWithOfficial(
  paidRows: HomeModelPriceTier['rows'],
  official: PlazaOfficialPricing | null | undefined,
  paidTier: UserPricingInterval | undefined,
  paid?: { source: Pick<UserPricingInterval, 'input_price' | 'output_price'> | null | undefined; rate: number },
): Pick<HomeModelPriceSummary, 'rows' | 'comparisonContext'> {
  const rows: HomeModelPriceSummary['rows'] = paidRows.map(row => ({ ...row, officialPrice: null }))
  if (!official) return { rows }

  // Both quotes must apply to the first token in the displayed paid tier (min, max].
  const minTokens = paidTier?.min_tokens ?? 0
  const officialTier = official.intervals?.find(tier =>
    tier.min_tokens <= minTokens && (tier.max_tokens == null || minTokens < tier.max_tokens),
  )
  const reference = official.intervals?.length ? officialTier : official
  if (!reference) return { rows }
  for (const { key, price } of tokenRows(reference, 1)) {
    if (price === '-') continue
    const row = rows.find(item => item.key === key)
    if (!row) continue
    row.officialPrice = price
    const field = key === 'input' ? 'input_price' : 'output_price'
    const paidValue = paid?.source?.[field]
    const referenceValue = reference[field]
    if (paid && row.price !== '-' && isPrice(paidValue) && isPrice(paid.rate) && isPrice(referenceValue) && referenceValue > 0) {
      const ratio = (1 / 7) * ((paidValue * paid.rate) / referenceValue)
      if (Number.isFinite(ratio)) row.officialRatio = ratio
    }
  }
  if (!paidTier && !officialTier) return { rows }
  const upper = Math.min(paidTier?.max_tokens ?? Infinity, officialTier?.max_tokens ?? Infinity)
  return { rows, comparisonContext: { minTokens, maxTokens: Number.isFinite(upper) ? upper : null } }
}

/** Use the smaller saving across input and output, rounding down to two decimals. */
export function homeModelSavingsPercent(quote: HomeModelPriceSummary | null): number | null {
  if (!quote || quote.unit !== 'tokens' || quote.rows.length !== 2) return null
  const ratios = quote.rows.map(row => row.officialRatio)
  if (ratios.some(ratio => ratio == null || !Number.isFinite(ratio) || ratio < 0)) return null
  const highestRatio = Math.max(...ratios as number[])
  if (highestRatio >= 1) return null
  if (highestRatio === 0) return 100
  const percent = Math.min(99.99, Math.floor((1 - highestRatio) * 10_000 + 1e-9) / 100)
  return percent > 0 ? percent : null
}

/** A catalog model may have a reference price before it has an offer on this site. */
export function summarizeHomeModelReference(official?: PlazaOfficialPricing | null): HomeModelPriceSummary | null {
  if (!official) return null
  const comparison = compareWithOfficial(tokenRows(null, 1), official, undefined)
  if (!comparison.rows.some(row => row.officialPrice !== null)) return null
  return { ...comparison, unit: 'tokens', tiers: [], notes: [] }
}

/**
 * Show exact standard-period prices from the first paid tier displayed in the plaza.
 * Keep all fields on the same tier, even when later tiers have lower or missing prices.
 */
export function summarizeHomeModelPricing(model: HomePricingModel, group: HomePricingGroup, official?: PlazaOfficialPricing | null): HomeModelPriceSummary {
  const pricing = model.pricing
  const mode = pricing?.billing_mode || BILLING_MODE_TOKEN
  const rate = plazaRequestRate(model, {
    rateMultiplier: group.rate_multiplier,
    userRateMultiplier: group.user_rate_multiplier,
    imageRateIndependent: group.image_rate_independent,
    imageRateMultiplier: group.image_rate_multiplier,
    videoRateIndependent: group.video_rate_independent,
    videoRateMultiplier: group.video_rate_multiplier,
  })
  const rows: HomeModelPriceTier['rows'] = []
  const displayedTiers: HomeModelPriceTier[] = []
  const notes: HomeModelPriceNote[] = []
  const tiers = pricing?.intervals ?? []
  let selectedTier: UserPricingInterval | undefined
  if (mode === BILLING_MODE_TOKEN) {
    const resolved = plazaTokenIntervals(model)
    selectedTier = resolved[0]
    const source = selectedTier ?? pricing
    rows.push(...tokenRows(source, rate))
    displayedTiers.push(...resolved.map(interval => ({ minTokens: interval.min_tokens, maxTokens: interval.max_tokens, label: interval.tier_label, rows: tokenRows(interval, rate) })))
    if (resolved.length) notes.push('tiered')
  } else {
    // Match the plaza's non-token mode: tiers with configured per-request prices
    // take precedence over the base per-request value.
    const requestTiers = tiers.filter(tier => tier.per_request_price != null)
    selectedTier = requestTiers[0]
    rows.push({ key: 'request', price: formatPlazaPaidPrice(selectedTier?.per_request_price ?? pricing?.per_request_price, rate, 1) })
    displayedTiers.push(...requestTiers.map(interval => ({ minTokens: interval.min_tokens, maxTokens: interval.max_tokens, label: interval.tier_label, rows: [{ key: 'request' as const, price: formatPlazaPaidPrice(interval.per_request_price, rate, 1) }] })))
    if (requestTiers.length) notes.push('tiered')
  }
  if (model.time_pricing?.periods?.length) notes.push('time')
  if (group.peak_rate_enabled) notes.push('peak')
  if (Object.values(pricing?.reasoning_effort_multipliers ?? {}).some(value => isPrice(value) && value > 0 && value !== 1)) notes.push('reasoning')
  return {
    ...compareWithOfficial(rows, mode === BILLING_MODE_TOKEN ? official : null, selectedTier, { source: selectedTier ?? pricing, rate }),
    tiers: displayedTiers,
    unit: mode === BILLING_MODE_TOKEN ? 'tokens' : mode === BILLING_MODE_IMAGE ? 'image' : 'request',
    notes,
    ...(selectedTier ? { tierLabel: plazaTierLabel(selectedTier) } : {}),
    ...(notes.includes('tiered') && model.long_context_basis ? { basis: model.long_context_basis } : {}),
  }
}
