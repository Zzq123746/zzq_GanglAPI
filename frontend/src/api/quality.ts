import apiClient from './client'

export interface QualityModel {
  Model: string
  Label: string
  Prompt: string
  Effort: string
  Public: boolean
}
export interface Rule {
  Account: number
  Group: number
  Disabled: boolean
  Models: string[]
  Fingerprint: number
  Pelican: number
}
export interface QualityConfig {
  FingerprintOrder: string[]
  Mode: string
  Scope: string
  Prompt: string
  Models: QualityModel[]
  Rules: Rule[]
  Fingerprint: number
  Pelican: number
  Retry: number
  Recheck: number
  Recover: number
  Confidence: number
  Parallel: number
  Generation: number
  Rendering: number
  Grading: number
  Timeout: number
  Limit: number
  Reserve: number
  Slow: number
  Busy: number
  Critical: number
  Breaker: number
}
export interface QualityChainFrame {
  Frame: number
  State: 'connected' | 'missing' | 'broken' | 'unclear'
  Finding: string
}

export interface QualityRoadFrame {
  Frame: number
  State: 'centered' | 'off_center' | 'no_road' | 'unclear'
  Finding: string
}

export interface QualityResult {
  Planned?: string
  Started?: string
  Delay?: string
  References?: { ID: number; Grade: string; Title: string }[]
  Threshold?: number
  Comparison?: 'same' | 'upgrade' | 'weaker' | 'unranked'
  Upgraded?: boolean
  Account: number
  Model: string
  Kind: string
  Batch: string
  Verdict: string
  Reason: string
  Expected: string
  Prediction: string
  Evidence: string
  Version: string
  Confidence: number
  Valid: number
  Score: number
  Parts: number[] | null
  Checks?: {
    Name: string
    Score: number
    Max: number
    Frames: number[]
    Finding: string
    Critical?: boolean
    Chain?: QualityChainFrame[]
    Road?: QualityRoadFrame[]
  }[]
  SampleMS?: number[]
  Static?: boolean
  ScoreLimit?: number
  Judge: number
  JudgeModel?: string
  GradeRetry?: string
  Created: string
}
export interface State extends QualityResult {
  Baseline: number | null
  Next: string
  GradeUntil?: string
  ProbingSince?: string
  Bad: number
  Good: number
  Blocked: boolean
  Wide: boolean
  Reduced: boolean
}
export interface Entry extends QualityResult {
  ID: number
  Selection?: 'manual' | 'pending' | 'winner' | 'other' | 'cancelled' | 'ineligible' | ''
  HasWork: boolean
  Video: boolean
  Published: boolean
  NativePlayback?: boolean
}
export type QualityLimit = Pick<State, 'Model' | 'Kind' | 'Wide' | 'Blocked'> & { AllModels?: boolean }
export type QualityLimits = Record<number, QualityLimit[]>
export interface QualityData {
  Cycle?: { Batch: string; Origin: string; Planned: number; Completed: number; Graded: number; Skipped: number; Opened: string } | null
  BankModels: string[] | null
  GalleryEnabled: boolean
  Config: QualityConfig
  Revision: number
  Activity: string
  Requests: number
  Breaker: boolean
  Queue: number
  Bytes: number
  Accounts: { ID: number; Name: string; Groups: number[] | null; Available: boolean; Remaining: number }[]
  Groups: Record<string, string>
  States: State[]
  History: Entry[]
  Templates: { ID: number; Grade: string; Title: string }[]
  Trend: {
    Day: string
    Total: number
    Matched: number
    Mismatch: number
    Graded: number
    Broken: number
    Average: number
  }[]
}
export interface QualityRow {
  Name: string
  Works: { ID: number; Created: string; NativePlayback?: boolean }[]
}
export function qualityTime(value?: string) {
  if (!value || value.startsWith('0001')) return '—'
  const date = new Date(value)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}/${pad(date.getMonth() + 1)}/${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}
export async function qualityMedia(id: number, type: string, admin: boolean, signal?: AbortSignal) {
  const { data } = await apiClient.get<Blob>(`${admin ? '/admin' : ''}/quality/${id}/${type}`, {
    responseType: 'blob',
    signal,
    timeout: 60000
  })
  return URL.createObjectURL(data)
}
