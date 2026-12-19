import { apiClient } from './client'

export interface ReferralEntry {
  invitee_id: number
  email: string
  inviter?: string
  bound_at: string
  status: 'registered' | 'opening' | 'pending' | 'ready' | 'claimed' | 'frozen' | 'refunded' | 'expired'
  due_at?: string
  expires_at?: string
  earned_at?: string
  claimed_at?: string
  first_use_at?: string
  order_id?: number
  paid?: number
  currency?: string
  source_plan?: string
  target?: number
  plan?: string
  flagged?: boolean
}
export interface ReferralPack {
  order_id: number
  subscription_id: number
  name: string
  amount: number
  remaining: number
  expires_at: string
}
export interface ReferralDashboard {
  code?: string
  can_invite: boolean
  can_bind: boolean
  enabled: boolean
  total: number
  paid: number
  success: number
  pending: number
  ready: number
  claimed: number
  packs: ReferralPack[]
  items: ReferralEntry[]
}

export const referrals = {
  async list(admin: boolean, page: number, search: string) {
    const { data } = await apiClient.get<ReferralDashboard>(admin ? '/admin/affiliates/subscription' : '/user/referrals', {
      params: { page, page_size: 20, search: search || undefined }
    })
    return data
  },
  bind: (code: string) => apiClient.post('/user/referrals/bind', { code }),
  claim: (invitee_id: number, order_id: number) => apiClient.post('/user/referrals/claim', { invitee_id, order_id }),
  setEnabled: (enabled: boolean) => apiClient.put('/admin/affiliates/subscription', { enabled })
}
