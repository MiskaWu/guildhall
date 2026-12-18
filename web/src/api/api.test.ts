// @vitest-environment node
import {afterEach, describe, expect, it, vi} from 'vitest'
import {emptySearch} from '../core/search.ts'
import {ApiError, request, setUnauthorizedHandler} from './client.ts'
import {createFakeApi} from './fake.ts'
import {captureForm} from './real.ts'

describe('fake api scenarios', () => {
  const api = createFakeApi(0)

  it('finds 小明 by the text of the version he shared, not the latest', async () => {
    const r = await api.search({...emptySearch, q: '8 枚'})
    expect(r.items).toHaveLength(1)
    const hit = r.items[0]!
    expect(hit.share).toMatchObject({sharedBy: '小明', source: 'discord', channel: '玩法設計', sharedAt: '2026-11-18', version: 1})
    expect(hit.author).toBe('企劃甲')
    expect(hit.latestVersion).toBe(2)
    expect(hit.share.capturedAt).not.toContain(hit.share.sharedAt)
  })

  it('finds 小芳 on version 2 and filters by source and date range', async () => {
    const r = await api.search({...emptySearch, q: '12 枚'})
    expect(r.items.map((i) => i.share.sharedBy)).toEqual(['小芳'])
    const nas = await api.search({...emptySearch, source: 'nas', from: '2026-12-01', to: '2026-12-02'})
    expect(nas.items.map((i) => i.share.version)).toEqual([2])
  })

  it('rejects a reversed date range and unknown docs', async () => {
    await expect(api.search({...emptySearch, from: '2026-12-02', to: '2026-11-18'})).rejects.toBeInstanceOf(ApiError)
    await expect(api.doc('nope')).rejects.toMatchObject({status: 404})
  })

  it('captures a new version that becomes searchable', async () => {
    const file = new File(['HERO_07 需要 20 枚碎片'], 'hero.md', {type: 'text/markdown'})
    const res = await api.capture({file, source: 'drive', channel: '共用', sharedBy: '小華', sharedAt: '2026-12-10', groupId: 'g-design', target: {kind: 'version', docId: 'hero'}})
    expect(res).toEqual({docId: 'hero', version: 3})
    const r = await api.search({...emptySearch, q: '20 枚'})
    expect(r.items[0]?.share).toMatchObject({sharedBy: '小華', version: 3})
  })

  it('cancels a pending request', async () => {
    const slow = createFakeApi(50)
    const c = new AbortController()
    const p = slow.search(emptySearch, c.signal)
    c.abort()
    await expect(p).rejects.toMatchObject({name: 'AbortError'})
  })
})

describe('request layer', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('turns error bodies into ApiError', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({code: 'forbidden', message: '沒有權限'}), {status: 403})))
    await expect(request('/api/x')).rejects.toMatchObject({status: 403, code: 'forbidden', message: '沒有權限'})
  })

  it('falls back to status text for non-JSON errors and wraps network failures', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('boom', {status: 500, statusText: 'Server Error'})))
    await expect(request('/api/x')).rejects.toMatchObject({status: 500, code: 'http_500'})
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('fetch failed')))
    await expect(request('/api/x')).rejects.toMatchObject({status: 0, code: 'network'})
  })

  it('sends 401 to the login handler', async () => {
    const handler = vi.fn()
    setUnauthorizedHandler(handler)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('', {status: 401})))
    await expect(request('/api/me')).rejects.toMatchObject({status: 401})
    expect(handler).toHaveBeenCalledOnce()
  })

  it('passes the abort signal through', async () => {
    const fetchMock = vi.fn().mockRejectedValue(new DOMException('aborted', 'AbortError'))
    vi.stubGlobal('fetch', fetchMock)
    const c = new AbortController()
    await expect(request('/api/x', {signal: c.signal})).rejects.toMatchObject({name: 'AbortError'})
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({signal: c.signal})
  })
})

describe('captureForm', () => {
  it('sends the existing doc id only for a new version', () => {
    const file = new File(['x'], 'a.md')
    const base = {file, source: 'nas', channel: 'c', sharedBy: 's', sharedAt: '2026-12-01', groupId: 'g'}
    expect(captureForm({...base, target: {kind: 'new'}}).has('docId')).toBe(false)
    expect(captureForm({...base, target: {kind: 'version', docId: 'hero'}}).get('docId')).toBe('hero')
  })
})
