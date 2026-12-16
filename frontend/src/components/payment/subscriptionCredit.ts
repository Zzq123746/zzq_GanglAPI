import type { SubscriptionPlan } from '@/types/payment'

export interface SubscriptionCredit {
  total: number
  bonus: number | null
  base: number | null
  bonusPercent: number | null
}

// Existing plans describe USD credit in their merchant-authored features, e.g.
// “到账额度 110（含赠送 10）”. Read only these explicit declarations for display;
// original_price is a comparison price, never a credit amount. Order creation
// continues to use the server's plan ID and price, not these display values.
const amount = String.raw`(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d{1,2})?`
const usd = String.raw`(?:USD\s*|\$\s*)?(${amount})(?:\s*(?:USD|美元))?`
const totalPattern = new RegExp(String.raw`^(?:到账额度|合计到账|Total credit)\s*[:：]?\s*${usd}(?:\s*[（(]\s*(?:含赠送|includes bonus)\s*[:：]?\s*${usd}\s*[）)])?\s*$`, 'i')
const bonusPattern = new RegExp(String.raw`^(?:赠送额度|额外赠送|Bonus credit)\s*[:：]?\s*\+?${usd}\s*$`, 'i')

function cents(value: string): number | null {
  const parsed = Math.round(Number(value.replace(/,/g, '')) * 100)
  return Number.isSafeInteger(parsed) && parsed >= 0 ? parsed : null
}

export function subscriptionCredit(plan: Pick<SubscriptionPlan, 'features'>): SubscriptionCredit | null {
  let total: number | null = null
  let bonus: number | null = null
  for (const feature of plan.features) {
    const text = feature.trim()
    const match = totalPattern.exec(text)
    if (match) {
      const value = cents(match[1])
      if (value === null || value <= 0 || (total !== null && total !== value)) return null
      total = value
    }
    const bonusText = match?.[2] ?? bonusPattern.exec(text)?.[1]
    if (bonusText !== undefined) {
      const value = cents(bonusText)
      if (value === null || (bonus !== null && bonus !== value)) return null
      bonus = value
    }
  }
  if (total === null || (bonus !== null && bonus > total)) return null
  const base = bonus === null ? null : total - bonus
  return {
    total: total / 100,
    bonus: bonus === null ? null : bonus / 100,
    base: base === null ? null : base / 100,
    bonusPercent: bonus !== null && base !== null && base > 0
      ? Math.round(bonus / base * 10000) / 100
      : null,
  }
}

// Match the server's 30-day purchase rule. The group limit is authoritative.
// Preserve a merchant's bonus breakdown only when it adds up to that limit.
export function packQuota(plan: SubscriptionPlan): number | null {
  const unit = plan.validity_unit
  const days = plan.validity_days * (unit === 'month' || unit === 'months' ? 30 : unit === 'week' || unit === 'weeks' ? 7 : 1)
  const quota = plan.monthly_limit_usd
  return days === 30 && quota != null && quota > 0 ? quota : null
}

export function planCredit(plan: SubscriptionPlan): SubscriptionCredit | null {
  const declared = subscriptionCredit(plan)
  const quota = packQuota(plan)
  return quota == null || quota === declared?.total ? declared : {
    total: quota, bonus: null, base: null, bonusPercent: null,
  }
}

/** Omit the removed validity/all-models checklist lines; keep credit and other benefits intact. */
export function subscriptionFeatures(plan: Pick<SubscriptionPlan, 'features'>): string[] {
  const credit = subscriptionCredit(plan)
  return [...new Set(plan.features.map(feature => feature.trim()).filter(Boolean))]
    .filter(feature => !credit || (!totalPattern.test(feature) && !bonusPattern.test(feature)))
    .filter(feature => !/^(?:有效期\s*\d+\s*(?:天|周|个月|月|年)|支持全部模型)[。！!]?$/u.test(feature))
}
