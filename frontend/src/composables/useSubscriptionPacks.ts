import { ref } from 'vue'
import type { UserSubscription } from '@/types'

export function firstUsablePack(sub: UserSubscription): number {
  const now = Date.now()
  return sub.pack_summary?.packs.findIndex(pack =>
    pack.used_usd < pack.amount_usd &&
    Date.parse(pack.starts_at) <= now &&
    Date.parse(pack.expires_at) > now
  ) ?? -1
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
