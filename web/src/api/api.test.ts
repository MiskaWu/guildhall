// @vitest-environment node
import {describe, expect, it, vi} from 'vitest'
import {linkReasons} from '../core/links.ts'
import {emptySearch} from '../core/search.ts'
import {isUnauthenticated} from './client.ts'
import {createFakeApi} from './fake.ts'
import {captureForm, makeRealApi} from './real.ts'

const json = (body: unknown, status = 200, type = 'application/json') =>
  new Response(JSON.stringify(body), {status, headers: {'Content-Type': type}})
const urlOf = (fetchMock: ReturnType<typeof vi.fn>, i = 0) => new URL((fetchMock.mock.calls[i]![0] as Request).url)

describe('real api against the contract paths', () => {
  it('sends only non-empty search fields to /api/search', async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({results: [], truncated: false}))
    await makeRealApi(fetchMock).search({...emptySearch, q: '碎片', sharedBy: '小明'})
    const url = urlOf(fetchMock)
    expect(url.pathname).toBe('/api/search')
    expect([...url.searchParams.keys()].sort()).toEqual(['q', 'sharedBy'])
    expect(url.searchParams.get('q')).toBe('碎片')
  })

  it('版本從 /healthz 的 version 讀', async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(json({status: 'ok', version: 'v0.1.0'})))
    expect(await makeRealApi(fetchMock).health()).toEqual({status: 'ok', version: 'v0.1.0'})
    expect(urlOf(fetchMock, 0).pathname).toBe('/healthz')
  })

  it('opens latest and pinned pages on their own paths', async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(json({})))
    const real = makeRealApi(fetchMock)
    await real.page('a:b', null)
    await real.page('a:b', 2)
    expect([0, 1].map((i) => urlOf(fetchMock, i).pathname)).toEqual(['/api/docs/a%3Ab', '/api/docs/a%3Ab/versions/2'])
    expect(real.rawUrl('a:b', 2)).toBe('/api/docs/a%3Ab/versions/2/raw')
    expect(real.pictureUrl('a:b', 2, 3)).toBe('/api/docs/a%3Ab/versions/2/pictures/3')
  })

  it('turns problem details into a Chinese ApiError and keeps the 404 body private', async () => {
    const real = makeRealApi(vi.fn().mockResolvedValue(json({title: 'Forbidden', status: 403, detail: 'not in group'}, 403, 'application/problem+json')))
    await expect(real.capture({file: new File(['x'], 'a.md'), group: 'g', source: 'other', sharedOn: '2026-12-01'})).rejects.toMatchObject({
      status: 403,
      message: '沒有權限做這件事',
    })
    const nf = makeRealApi(vi.fn().mockResolvedValue(json({title: 'Not Found', status: 404, detail: 'secret detail'}, 404, 'application/problem+json')))
    await expect(nf.page('x', null)).rejects.toMatchObject({status: 404, message: '找不到，或你沒有權限查看'})
  })

  it('伺服器給的英文說明不會出現在畫面上：422 只顯示我們寫的中文', async () => {
    const real = makeRealApi(vi.fn().mockResolvedValue(json({title: 'Unprocessable', status: 422, detail: 'url: must match ^https?://'}, 422, 'application/problem+json')))
    const err = (await real.capture({file: new File(['x'], 'a.md'), group: 'g', source: 'other', sharedOn: '2026-12-01'}).catch((e: unknown) => e)) as Error
    expect(err.message).toBe('送出的欄位不合規定，請檢查每個欄位後再送一次')
    expect(err.message).not.toMatch(/[A-Za-z]{3,}/)
  })

  it('收錄連結：送契約的欄位；連結收不了的原因變成代碼和我們寫的中文，不認得的原因當一般錯誤', async () => {
    const link = {url: 'https://docs.google.com/document/d/x/edit', group: 'g', source: 'drive', sharedOn: '2026-12-23'} as const
    const ok = vi.fn().mockResolvedValue(json({doc: 'd', version: 1, created: true, title: 't', textOnly: false}, 201))
    expect(await makeRealApi(ok).captureLink(link)).toMatchObject({doc: 'd', title: 't'})
    const req = ok.mock.calls[0]![0] as Request
    expect([req.method, urlOf(ok).pathname, await req.json()]).toEqual(['POST', '/api/captures/link', link])
    const refuse = (status: number, reason: string) => makeRealApi(vi.fn().mockResolvedValue(json({title: 'x', status, detail: 'the link cannot be captured', reason}, status, 'application/problem+json'))).captureLink(link)
    await expect(refuse(422, 'not_public')).rejects.toMatchObject({status: 422, code: 'not_public', message: linkReasons.not_public})
    await expect(refuse(503, 'source_unavailable')).rejects.toMatchObject({code: 'source_unavailable', message: linkReasons.source_unavailable})
    await expect(refuse(422, 'toString')).rejects.toMatchObject({code: 'http_422'})
  })

  it('only throws a typed error on 401; what to do about it is the screen’s decision', async () => {
    const real = makeRealApi(vi.fn().mockResolvedValue(json({title: 'x', status: 401}, 401, 'application/problem+json')))
    const err = await real.me().catch((e: unknown) => e)
    expect(isUnauthenticated(err)).toBe(true)
    expect(isUnauthenticated(new Error('x'))).toBe(false)
  })

  it('wraps network failures and passes aborts through', async () => {
    await expect(makeRealApi(vi.fn().mockRejectedValue(new TypeError('fetch failed'))).me()).rejects.toMatchObject({status: 0, code: 'network'})
    const abort = makeRealApi(vi.fn().mockRejectedValue(new DOMException('aborted', 'AbortError')))
    await expect(abort.me()).rejects.toMatchObject({name: 'AbortError'})
  })

  it('posts captures as multipart with the contract field names, without doc for a new document', async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({doc: 'd', version: 1, created: true}, 201))
    const res = await makeRealApi(fetchMock).capture({file: new File(['hi'], 'a.md'), group: '企劃組', source: 'nas', sharedOn: '2026-12-01', channel: 'c'})
    expect(res).toEqual({doc: 'd', version: 1, created: true})
    const req = fetchMock.mock.calls[0]![0] as Request
    expect(req.method).toBe('POST')
    expect(urlOf(fetchMock).pathname).toBe('/api/captures')
    expect(req.headers.get('content-type')).toMatch(/^multipart\/form-data/)
    const form = await req.formData()
    expect([...form.keys()].sort()).toEqual(['channel', 'file', 'group', 'sharedOn', 'source'])
    expect((form.get('file') as File).name).toBe('a.md')
  })

  it('puts access changes as JSON and posts logout', async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(new Response(null, {status: 204})))
    const real = makeRealApi(fetchMock)
    await real.setAccess('hero', false)
    await real.logout()
    const put = fetchMock.mock.calls[0]![0] as Request
    expect(put.method).toBe('PUT')
    expect(urlOf(fetchMock).pathname).toBe('/api/docs/hero/access')
    expect(await put.json()).toEqual({allowed: false})
    expect((fetchMock.mock.calls[1]![0] as Request).method).toBe('POST')
    expect(urlOf(fetchMock, 1).pathname).toBe('/auth/logout')
  })
})

describe('captureForm', () => {
  it('omits empty optional fields', () => {
    const file = new File(['x'], 'a.md')
    const form = captureForm({group: 'g', source: 'nas', sharedOn: '2026-12-01', channel: '', url: undefined}, file)
    expect([...form.keys()].sort()).toEqual(['file', 'group', 'sharedOn', 'source'])
  })
})

describe('fake api', () => {
  it('only replays canned answers: an unknown request is simply empty or missing', async () => {
    const fake = createFakeApi(0)
    expect((await fake.search({...emptySearch, q: '沒有這個'})).results).toEqual([])
    await expect(fake.page('nope', null)).rejects.toMatchObject({status: 404})
  })
})
