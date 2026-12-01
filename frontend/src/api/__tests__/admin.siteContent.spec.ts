import { describe, expect, it, vi } from 'vitest'
const { post } = vi.hoisted(() => ({ post: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { post } }))
import { importSiteArchive } from '../admin/siteContent'

describe('Notion archive upload', () => {
  it('sends multipart files and the selected image references with an abort signal', async () => {
    post.mockResolvedValue({ data: { content: '# API', images: {}, image_count: 0 } })
    const file = new File(['zip'], 'Export.zip')
    const signal = new AbortController().signal
    await importSiteArchive(file, 'docs', { document: 'API.md', imageRefs: ['API/a.png'], signal })
    const [url, body, config] = post.mock.calls[0]
    expect(url).toBe('/admin/settings/site-content/archive')
    expect(body.get('archive')).toBe(file)
    expect(body.get('document_path')).toBe('API.md')
    expect(JSON.parse(body.get('image_refs'))).toEqual(['API/a.png'])
    expect(config.headers['Content-Type']).toBe('multipart/form-data')
    expect(config.signal).toBe(signal)
  })
})
