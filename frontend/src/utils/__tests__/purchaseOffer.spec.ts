import { describe, expect, it } from 'vitest'
import { beijingMinute, isOfferActive, offerInstant } from '../purchaseOffer'

describe('purchase offer', () => {
  it('includes the final Beijing minute and resets at midnight regardless of browser timezone', () => {
    const starts_at = offerInstant('2027-01-01T00:00')
    const ends_at = offerInstant('2027-01-03T23:59', true)
    const offer = { enabled: true, rate: 0.8, starts_at, ends_at }
    expect(starts_at).toBe('2026-12-31T16:00:00.000Z')
    expect(ends_at).toBe('2027-01-03T16:00:00.000Z')
    expect(beijingMinute(ends_at, true)).toBe('2027-01-03T23:59')
    expect(isOfferActive(offer, Date.parse('2026-12-31T15:59:59Z'))).toBe(false)
    expect(isOfferActive(offer, Date.parse('2026-12-31T16:00:00Z'))).toBe(true)
    expect(isOfferActive(offer, Date.parse('2027-01-03T15:59:59.999Z'))).toBe(true)
    expect(isOfferActive(offer, Date.parse('2027-01-03T16:00:00Z'))).toBe(false)
    expect(isOfferActive({ ...offer, enabled: false }, Date.parse('2027-01-02T00:00:00Z'))).toBe(false)
  })
})
