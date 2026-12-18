// @vitest-environment node
import {afterEach, describe, expect, it, vi} from 'vitest'
import {emptySearch} from '../core/search.ts'
import {ApiError, setUnauthorizedHandler} from './client.ts'
import {createFakeApi} from './fake.ts'
import {captureForm, makeRealApi} from './real.ts'

describe('fake api scenarios', () => {
  const api = createFakeApi(0)

  it('finds 小明 by the version he shared, not the latest', async () => {
    const r = await api.search({...emptySearch, q: '8 枚'})
    expect(r.results).toHaveLength(1)
    const res = r.results[0]!
    expect(res).toMatchObject({doc: 'hero', latest: 2, missing: false, restored: false})
    expect(res.matches).toHaveLength(1)
    const m = res.matches[0]!
    expect(m.sharing).toMatchObject({sharedBy: '小明', source: 'discord', channel: '玩法設計', sharedOn: '2026-11-18', version: 1})
    expect(m.author).toBe('企劃甲')
    expect(m.sharing.recorded).not.toContain(m.sharing.sharedOn)
  })

  it('finds 小芳 on version 2 and filters by source and date range', async () => {
    const r = await api.search({...emptySearch, q: '12 枚'})
    expect(r.results[0]!.matches.map((m) => m.sharing.sharedBy)).toEqual(['小芳'])
    const nas = await api.search({...emptySearch, source: 'nas', from: '2026-12-01', to: '2026-12-02'})
    expect(nas.results.flatMap((x) => x.matches.map((m) => m.sharing.version))).toEqual([2])
  })

  it('orders matches by shared date descending', async () => {
    const r = await api.search({...emptySearch, q: '升星'})
    expect(r.results[0]!.matches.map((m) => m.sharing.sharedOn)).toEqual(['2026-12-02', '2026-11-18'])
  })

  it('carries the two status flags separately', async () => {
    const r = await api.search(emptySearch)
    const by = Object.fromEntries(r.results.map((x) => [x.doc, x]))
    expect(by.balance).toMatchObject({missing: true, restored: false})
    expect(by.legacy).toMatchObject({missing: false, restored: true})
  })

  it('opens the latest page by default and pins a version on request', async () => {
    expect((await api.page('hero', null)).version.n).toBe(2)
    const p = await api.page('hero', 1)
    expect(p).toMatchObject({versions: [1, 2]})
    expect(p.version.text).toContain('8 枚碎片')
    await expect(api.page('hero', 9)).rejects.toMatchObject({status: 404})
    await expect(api.page('nope', null)).rejects.toMatchObject({status: 404})
  })

  it('rejects a reversed date range', async () => {
    await expect(api.search({...emptySearch, from: '2026-12-02', to: '2026-11-18'})).rejects.toBeInstanceOf(ApiError)
  })

  it('captures a new version that becomes searchable, and does not duplicate identical bytes', async () => {
    const make = () => new File(['HERO_07 需要 20 枚碎片'], 'hero.md', {type: 'text/markdown'})
    const base = {group: '企劃組', source: 'drive', channel: '共用', sharedBy: '小華', sharedOn: '2026-12-10', doc: 'hero'}
    const first = await api.capture({...base, file: make()})
    expect(first).toEqual({doc: 'hero', version: 3, created: true})
    const r = await api.search({...emptySearch, q: '20 枚'})
    expect(r.results[0]!.matches[0]!.sharing).toMatchObject({sharedBy: '小華', version: 3})
    const again = await api.capture({...base, file: make()})
    expect(again).toEqual({doc: 'hero', version: 3, created: false})
  })

  it('refuses a group the uploader is not in, and revoked documents', async () => {
    const file = new File(['x'], 'a.md')
    await expect(api.capture({file, group: '別組', source: 'nas', sharedOn: '2026-12-10'})).rejects.toMatchObject({status: 403})
    await api.setAccess('legacy', false)
    await expect(api.page('legacy', null)).rejects.toMatchObject({status: 404})
    await expect(api.capture({file, group: '企劃組', source: 'nas', sharedOn: '2026-12-10', doc: 'legacy'})).rejects.toMatchObject({status: 409})
    await api.setAccess('legacy', true)
    expect((await api.page('legacy', null)).restored).toBe(true)
  })

  it('cancels a pending request', async () => {
    const slow = createFakeApi(50)
    const c = new AbortController()
    const p = slow.search(emptySearch, c.signal)
    c.abort()
    await expect(p).rejects.toMatchObject({name: 'AbortError'})
  })
})

const json = (body: unknown, status = 200, type = 'application/json') =>
  new Response(JSON.stringify(body), {status, headers: {'Content-Type': type}})

describe('real api against the contract paths', () => {
  afterEach(() => setUnauthorizedHandler(() => {}))

  it('sends only non-empty search fields to /api/search', async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({results: [], truncated: false}))
    const real = makeRealApi(fetchMock)
    await real.search({...emptySearch, q: '碎片', sharedBy: '小明'})
    const req = fetchMock.mock.calls[0]![0] as Request
    const url = new URL(req.url)
    expect(url.pathname).toBe('/api/search')
    expect([...url.searchParams.keys()].sort()).toEqual(['q', 'sharedBy'])
    expect(url.searchParams.get('q')).toBe('碎片')
  })

  it('opens latest and pinned pages on their own paths', async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(json({})))
    const real = makeRealApi(fetchMock)
    await real.page('a:b', null)
    await real.page('a:b', 2)
    const paths = fetchMock.mock.calls.map((c) => new URL((c[0] as Request).url).pathname)
    expect(paths).toEqual(['/api/docs/a%3Ab', '/api/docs/a%3Ab/versions/2'])
    expect(real.rawUrl('a:b', 2)).toBe('/api/docs/a%3Ab/versions/2/raw')
  })

  it('turns problem details into a Chinese ApiError and keeps the 404 body private', async () => {
    const real = makeRealApi(vi.fn().mockResolvedValue(json({title: 'Forbidden', status: 403, detail: 'not in group'}, 403, 'application/problem+json')))
    await expect(real.capture({file: new File(['x'], 'a.md'), group: 'g', source: 's', sharedOn: '2026-12-01'})).rejects.toMatchObject({
      status: 403,
      message: '沒有權限做這件事（not in group）',
    })
    const nf = makeRealApi(vi.fn().mockResolvedValue(json({title: 'Not Found', status: 404, detail: 'secret detail'}, 404, 'application/problem+json')))
    await expect(nf.page('x', null)).rejects.toMatchObject({status: 404, message: '找不到，或你沒有權限查看'})
  })

  it('sends 401 to the login handler', async () => {
    const handler = vi.fn()
    setUnauthorizedHandler(handler)
    const real = makeRealApi(vi.fn().mockResolvedValue(json({title: 'x', status: 401}, 401, 'application/problem+json')))
    await expect(real.me()).rejects.toMatchObject({status: 401})
    expect(handler).toHaveBeenCalledOnce()
  })

  it('wraps network failures and passes aborts through', async () => {
    await expect(makeRealApi(vi.fn().mockRejectedValue(new TypeError('fetch failed'))).me()).rejects.toMatchObject({status: 0, code: 'network'})
    const abort = makeRealApi(vi.fn().mockRejectedValue(new DOMException('aborted', 'AbortError')))
    await expect(abort.me()).rejects.toMatchObject({name: 'AbortError'})
  })

  it('posts captures as multipart with the contract field names', async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({doc: 'd', version: 1, created: true}, 201))
    const real = makeRealApi(fetchMock)
    const res = await real.capture({file: new File(['hi'], 'a.md'), group: '企劃組', source: 'nas', sharedOn: '2026-12-01', channel: 'c', doc: 'hero'})
    expect(res).toEqual({doc: 'd', version: 1, created: true})
    const req = fetchMock.mock.calls[0]![0] as Request
    expect(req.method).toBe('POST')
    expect(new URL(req.url).pathname).toBe('/api/captures')
    expect(req.headers.get('content-type')).toMatch(/^multipart\/form-data/)
    const form = await req.formData()
    expect([...form.keys()].sort()).toEqual(['channel', 'doc', 'file', 'group', 'sharedOn', 'source'])
  })

  it('puts access changes as JSON', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(null, {status: 204}))
    await makeRealApi(fetchMock).setAccess('hero', false)
    const req = fetchMock.mock.calls[0]![0] as Request
    expect(req.method).toBe('PUT')
    expect(new URL(req.url).pathname).toBe('/api/docs/hero/access')
    expect(await req.json()).toEqual({allowed: false})
  })
})

describe('captureForm', () => {
  it('omits empty optional fields', () => {
    const form = captureForm({file: new File(['x'], 'a.md'), group: 'g', source: 'nas', sharedOn: '2026-12-01', channel: '', doc: undefined})
    expect([...form.keys()].sort()).toEqual(['file', 'group', 'sharedOn', 'source'])
  })
})
