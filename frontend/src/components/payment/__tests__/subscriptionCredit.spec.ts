import { describe, expect, it } from 'vitest'
import { subscriptionCredit } from '../subscriptionCredit'

describe('subscriptionCredit display', () => {
  it.each([
    ['到账额度 110(含赠送 10)', 110, 10, 10],
    ['到账额度 230（含赠送 30）', 230, 30, 15],
    ['到账额度 600（含赠送 100）', 600, 100, 20],
    ['Total credit: $17.50 (includes bonus $3.50)', 17.5, 3.5, 25],
  ])('reads explicitly configured benefits: %s', (feature, total, bonus, bonusPercent) => {
    expect(subscriptionCredit({ features: [feature, '有效期 30 天'] })).toEqual({
      total, bonus, base: total - bonus, bonusPercent,
    })
  })

  it('keeps USD credit separate from a comparison price or an undeclared bonus', () => {
    expect(subscriptionCredit({ features: ['到账额度 50'] })).toEqual({ total: 50, bonus: null, base: null, bonusPercent: null })
    expect(subscriptionCredit({ features: ['原价 600', '有效期 30 天'] })).toBeNull()
  })

  it('supports explicitly separate bonus features and thousands separators', () => {
    expect(subscriptionCredit({ features: ['合计到账 USD 1,200.00', '额外赠送 +$200.00'] })).toEqual({
      total: 1200, bonus: 200, base: 1000, bonusPercent: 20,
    })
  })

  it.each([
    ['日额度 110', '月额度 600'],
    ['到账额度 ¥110'],
    ['到账额度 110 CNY'],
    ['到账额度 -10'],
    ['到账额度 0'],
    ['到账额度 100（含赠送 110）'],
    ['到账额度 110', '到账额度 600'],
    ['到账额度 110（含赠送 10）', '赠送额度 20'],
  ])('does not invent benefits for ambiguous or invalid declarations: %j', (...features) => {
    expect(subscriptionCredit({ features })).toBeNull()
  })
})
