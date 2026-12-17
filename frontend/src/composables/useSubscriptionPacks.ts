import { ref } from 'vue'
import type { UserSubscription } from '@/types'

export function firstUsablePack(sub: UserSubscription): number {
  const now = Date.now()
  // The server lists packs in expiry order. Match gangl_charge_quota_packs
  // without reordering the pages when a pack starts or runs out.
  let firstUnused = -1
  for (const [index, pack] of (sub.pack_summary?.packs ?? []).entries()) {
    const active = Date.parse(pack.starts_at) <= now && Date.parse(pack.expires_at) > now
    if (!active || pack.used_usd >= pack.amount_usd) continue
    if (pack.used_usd > 0) return index
    if (firstUnused < 0) firstUnused = index
  }
  return firstUnused
}

export function packStatusKey(sub: UserSubscription) {
  const summary = sub.pack_summary
  if (sub.status !== 'active' || summary?.remaining_usd !== 0) return null
  if (summary.packs.length > 1 && summary.packs.every(p => p.used_usd >= p.amount_usd)) {
    return 'payment.packs.allSpent'
  }
  return summary.packs.some(p => p.used_usd < p.amount_usd) ? 'payment.packs.scheduled' : 'payment.packs.spent'
}

// The page only controls the view. The server chooses which pack to charge.
export function useSubscriptionPacks() {
  const pages = ref<Record<number, number>>({})

  function pageFor(sub: UserSubscription) {
    const page = pages.value[sub.id]
    if (page != null && sub.pack_summary?.packs[page]) return page
    return Math.max(0, firstUsablePack(sub))
  }

  function packExpiry(sub: UserSubscription) {
    return sub.pack_summary?.packs[pageFor(sub)]?.expires_at ?? sub.expires_at
  }

  return { pages, pageFor, packExpiry }
}
