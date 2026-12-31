import type { PurchaseOffer } from '@/types'

// Always interpret the admin form in Beijing time, even on a remote browser.
export function beijingMinute(value?: string, inclusiveEnd = false): string {
  const timestamp = Date.parse(value ?? '')
  if (!Number.isFinite(timestamp)) return ''
  return new Date(timestamp + 8 * 3600000 - (inclusiveEnd ? 60000 : 0)).toISOString().slice(0, 16)
}

export function offerInstant(value: string, inclusiveEnd = false): string | undefined {
  const timestamp = Date.parse(value + '+08:00')
  if (!Number.isFinite(timestamp)) return undefined
  return new Date(timestamp + (inclusiveEnd ? 60000 : 0)).toISOString()
}

export function isOfferActive(offer: PurchaseOffer | undefined, now: number) {
  return !!(offer?.enabled && offer.rate && offer.rate > 0 &&
    Date.parse(offer.starts_at ?? '') <= now && now < Date.parse(offer.ends_at ?? ''))
}
