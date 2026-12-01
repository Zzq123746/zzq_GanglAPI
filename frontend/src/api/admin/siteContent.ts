import { apiClient } from '../client'
import type { SiteContentKind } from '@/utils/siteContent'

export interface SiteArchiveDocument { path: string; content: string }
export interface SiteArchiveResult {
  documents?: SiteArchiveDocument[]
  content?: string
  images?: Record<string, string>
  image_count: number
}

export async function importSiteArchive(file: File, kind: SiteContentKind, options?: { document?: string; imageRefs?: string[]; signal?: AbortSignal }): Promise<SiteArchiveResult> {
  const body = new FormData()
  body.append('archive', file)
  body.append('kind', kind)
  if (options?.document) {
    body.append('document_path', options.document)
    body.append('image_refs', JSON.stringify(options.imageRefs || []))
  }
  const { data } = await apiClient.post<SiteArchiveResult>('/admin/settings/site-content/archive', body, {
    headers: { 'Content-Type': 'multipart/form-data' }, timeout: 120000, signal: options?.signal,
  })
  return data
}
