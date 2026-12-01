import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import type { UserPricingInterval } from '@/api/channels'
import { BILLING_MODE_IMAGE, BILLING_MODE_VIDEO } from '@/constants/channel'
import { formatScaled, resolveIntervalPrices } from '@/utils/pricing'

export interface PlazaRateOptions {
  rateMultiplier: number
  userRateMultiplier?: number | null
  imageRateIndependent?: boolean
  imageRateMultiplier?: number | null
  videoRateIndependent?: boolean
  videoRateMultiplier?: number | null
}

/** Same order as the unfiltered plaza, including a visitor's custom rates. */
type GroupOrder = Pick<ModelPlazaGroup, 'name' | 'rate_multiplier' | 'user_rate_multiplier'>
export function comparePlazaGroups(a: GroupOrder, b: GroupOrder): number {
  return (a.user_rate_multiplier ?? a.rate_multiplier) - (b.user_rate_multiplier ?? b.rate_multiplier)
    || a.name.localeCompare(b.name)
}

export function plazaRequestRate(model: Pick<PlazaModel, 'pricing'>, rates: PlazaRateOptions): number {
  if (model.pricing?.billing_mode === BILLING_MODE_VIDEO && rates.videoRateIndependent === true) {
    return Math.max(0, rates.videoRateMultiplier ?? 1)
  }
  return model.pricing?.billing_mode === BILLING_MODE_IMAGE && rates.imageRateIndependent === true
    ? (rates.imageRateMultiplier ?? 1)
    : (rates.userRateMultiplier ?? rates.rateMultiplier)
}

/** Channel prices already include the backend's tier policy. Never substitute official prices. */
export function plazaTokenIntervals(model: Pick<PlazaModel, 'pricing'>) {
  const pricing = model.pricing
  if (!pricing) return []
  return [...(pricing.intervals ?? [])]
    .sort((a, b) => a.min_tokens - b.min_tokens)
    .map(interval => resolveIntervalPrices(interval, pricing))
}

export function plazaTierLabel(interval: UserPricingInterval): string {
  if (interval.tier_label) return interval.tier_label
  const count = (value: number) => {
    if (value >= 1_000_000) return `${Math.round((value / 1_000_000) * 100) / 100}M`
    if (value >= 1_000) return `${Math.round((value / 1_000) * 100) / 100}K`
    return String(value)
  }
  return interval.max_tokens == null ? `>${count(interval.min_tokens)}` : `≤${count(interval.max_tokens)}`
}

/** Preserve the plaza's decimal precision, including zero and unknown prices. */
export function formatPlazaPaidPrice(value: number | null | undefined, rate: number, scale = 1_000_000): string {
  if (value == null || !Number.isFinite(value) || value < 0 || !Number.isFinite(rate) || rate < 0) return '-'
  const paid = value * rate
  if (!Number.isFinite(paid * scale)) return '-'
  return formatScaled(paid, scale, 2)
}
