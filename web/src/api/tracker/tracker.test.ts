// @vitest-environment node
// 工單接口的錯誤翻成哪一句話、附件怎麼送出去。
import {describe, expect, it} from 'vitest'
import {trackerReasons} from '../../core/tracker/reasons.ts'
import {dailyWhy, fileWhy, peopleWhy} from '../../core/tracker/whyNot.ts'
import {ApiError} from '../client.ts'
import {makeRealTracker} from './real.ts'

describe('接口的錯誤', () => {
  const answering = (status: number, body: unknown) =>
    makeRealTracker(async () => new Response(JSON.stringify(body), {status, headers: {'Content-Type': 'application/problem+json'}}))
  const problem = async (run: Promise<unknown>) => {
    const e = await run.then(() => null, (x: unknown) => x)
    expect(e).toBeInstanceOf(ApiError)
    return e as ApiError
  }

  it('有原因代碼時，說明照代碼給，缺的與不合法的欄位一起帶出來', async () => {
    const missing = await problem(answering(422, {title: 'x', status: 422, reason: 'missing', missing: ['steps', 'actual']}).act(1, 'verify', {rev: 1}))
    expect([missing.status, missing.code, missing.message, missing.missing]).toEqual([422, 'missing', trackerReasons.missing, ['steps', 'actual']])
    const invalid = await problem(answering(422, {title: 'x', status: 422, reason: 'invalid', invalid: ['title']}).create({kind: 'bug', fields: {title: ''}}))
    expect([invalid.code, invalid.invalid]).toEqual(['invalid', ['title']])
  })

  it('不認得的代碼當成一般錯誤，不把伺服器的字直接給人看', async () => {
    const e = await problem(answering(409, {title: 'SQLSTATE 40001', status: 409, reason: 'brand_new'}).home())
    expect(e.code).toBe('http_409')
    expect(e.message).not.toContain('SQLSTATE')
  })

  it('附件被拒絕時照狀態碼說原因：太大、類型不收、已經放滿', async () => {
    const file = new File(['x'], 'a.png', {type: 'image/png'})
    const said = async (status: number) => (await problem(answering(status, {title: 'x', status}).addFile(1, file))).message
    expect(await said(413)).toContain('檔案太大（上限 8 MiB）')
    expect(await said(415)).toContain('只收圖片')
    expect(await said(409)).toContain('已經到上限')
  })

  it('沒有權限：加附件、移除附件、設定人員各說各的原因', async () => {
    const api = answering(403, {title: 'x', status: 403, reason: 'forbidden'})
    expect((await problem(api.addFile(1, new File(['x'], 'a.png')))).message).toBe(fileWhy.closedAdd)
    expect((await problem(api.removeFile('f'))).message).toBe(fileWhy.refusedRemove)
    expect((await problem(api.setPerson({rev: 1, subject: 'a', role: 'qa', displayName: '', active: true}))).message).toBe(peopleWhy.forbidden)
    expect((await problem(api.home())).message).toBe(trackerReasons.forbidden)
  })

  it('日報說的是日報，不是「這張單」；有問題的欄位在 daily', async () => {
    const save = (status: number, reason: string, daily?: string[]) =>
      problem(answering(status, {title: 'x', status, reason, daily}).saveDaily({day: '2026-12-24', rev: 0, submit: true, attendance: 'present', health: 'normal', yesterday: '', plan: '', blockers: '', helper: '', tickets: []}))
    expect((await save(409, 'conflict')).message).toBe(dailyWhy.conflict)
    expect((await save(409, 'not_today')).message).toBe(dailyWhy.notToday)
    expect((await save(409, 'unavailable_action')).message).toBe(dailyWhy.noWayBack)
    const missing = await save(422, 'missing', ['plan'])
    expect([missing.code, missing.message, missing.daily]).toEqual(['missing', dailyWhy.missing, ['plan']])
    expect((await problem(answering(422, {title: 'x', status: 422, reason: 'invalid', daily: ['day']}).teamDaily('2030-01-01'))).message).toBe(dailyWhy.future)
    expect((await save(403, 'inactive')).message).toBe(trackerReasons.inactive)
  })

  it('附件送出去的是 multipart，欄位叫 file，檔名照原樣', async () => {
    let sent: Request | undefined
    const api = makeRealTracker(async (input, init) => {
      sent = new Request(input, init)
      return new Response(null, {status: 503})
    })
    await problem(api.addFile(7, new File(['內容'], '截圖 1.png', {type: 'image/png'})))
    expect([sent!.method, new URL(sent!.url).pathname]).toEqual(['POST', '/api/tracker/tickets/7/files'])
    const file = (await sent!.formData()).get('file') as File
    expect([file.name, file.type]).toEqual(['截圖 1.png', 'image/png'])
  })

  it('排序與範圍放進查詢字串；標已讀說清楚是哪張單、到哪個事件為止', async () => {
    const sent: Request[] = []
    const api = makeRealTracker(async (input, init) => {
      sent.push(new Request(input, init))
      return new Response(null, {status: 204})
    })
    await api.tickets({scope: 'late', sort: '-due'}, '游標')
    await api.readTicket(7, 11)
    expect(new URL(sent[0]!.url).search).toBe(`?scope=late&sort=-due&after=${encodeURIComponent('游標')}`)
    expect([sent[1]!.method, new URL(sent[1]!.url).pathname, await sent[1]!.json()]).toEqual(['POST', '/api/tracker/tickets/7/read', {upTo: 11}])
  })
})
