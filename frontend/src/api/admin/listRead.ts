// Opt in only for the two list GETs. Quota probes and payment operations
// can have side effects and must never be replayed by this helper.
import { apiClient } from '../client'
import type { AxiosRequestConfig } from 'axios'

interface ReadError {
  code?: string
  status?: number
  retry_after_seconds?: number
  requestId?: string
  hasRetryAfter?: boolean
}

export function listFailure(error: unknown) {
  const { status, code, requestId } = (error ?? {}) as ReadError
  let reason = 'failed'
  if (status === 408 || status === 504 || code === 'ETIMEDOUT' || code === 'ECONNABORTED') reason = 'timeout'
  else if (status === 0 || code === 'ERR_NETWORK') reason = 'network'
  else if (status === 429) reason = 'limited'
  else if (status === 401 || status === 403) reason = 'access'
  else if (status && status >= 500) reason = 'server'
  return { reason, status, requestId }
}

export async function readAdminList<T extends { items: unknown[]; total: number }>(
  path: '/admin/accounts' | '/admin/payment/orders',
  config: Pick<AxiosRequestConfig, 'params' | 'headers' | 'signal' | 'validateStatus'>
) {
  const session = localStorage.getItem('auth_token')
  let response
  try {
    response = await apiClient.get<T>(path, config)
  } catch (error) {
    const { status, code, retry_after_seconds: retryAfter } = (error ?? {}) as ReadError
    const transient = [408, 502, 503, 504].includes(status ?? -1) ||
      (status === 0 && ['ERR_NETWORK', 'ETIMEDOUT', 'ECONNABORTED'].includes(code ?? ''))
    if (!transient || retryAfter != null || (error as ReadError).hasRetryAfter ||
      config.signal?.aborted || navigator.onLine === false) throw error
    await new Promise(resolve => setTimeout(resolve, 300 + Math.random() * 200))
    if (config.signal?.aborted || localStorage.getItem('auth_token') !== session) throw error
    response = await apiClient.get<T>(path, { ...config, timeout: 10000 })
  }
  // Some reverse proxies return an HTML error document with HTTP 200.
  if (response.status !== 304 && (!Array.isArray(response.data?.items) || !Number.isFinite(response.data.total))) {
    throw new Error('Invalid admin list response')
  }
  return response
}
