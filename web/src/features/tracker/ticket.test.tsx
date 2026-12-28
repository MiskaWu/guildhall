// 工單內頁遇到伺服器各種拒絕時的反應。正常流程與真的輸入在 e2e/fake/tracker-ticket.spec.ts。
import {act, cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {createFakeApi} from '../../api/fake.ts'
import type {TrackerTicket} from '../../api/index.ts'
import {trackerError} from '../../api/tracker/errors.ts'
import {tickets} from '../../api/tracker/fakeTicket.ts'
import {renderAt} from '../../test-utils.tsx'

beforeEach(() => localStorage.clear())
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const refuse = (status: number, body?: unknown) => () => Promise.reject(trackerError(status, body))
const button = (name: string) => screen.findByRole('button', {name})
const press = async (name: string) => fireEvent.click(await button(name))
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), {target: {value}})

/** 工單由測試決定內容；server.now 換掉就是「別人改了」。 */
function open(first: TrackerTicket) {
  const api = createFakeApi(0)
  const server = {now: first}
  api.tracker.ticket = async () => server.now
  return {api, server, ...renderAt(`/tracker/${first.id}`, api)}
}
const base = tickets[101]!

describe('伺服器拒絕', () => {
  it('不缺東西的動作卻被說還缺：展開那些欄位，不是只丟一句錯誤', async () => {
    const {api} = open(base)
    api.tracker.act = refuse(422, {reason: 'missing', missing: ['fixedVersion', 'note']})
    await press('通過')
    const form = await screen.findByRole('form', {name: '通過'})
    expect(within(form).getByLabelText('修正版本')).toBeTruthy()
    expect(within(form).getByLabelText('處理說明')).toBeTruthy()
  })

  it('沒有權限了：說明原因，重新讀過之後按鈕不見', async () => {
    const {api, server} = open(base)
    api.tracker.act = async () => {
      server.now = {...base, actions: [], editable: []}
      throw trackerError(403, {reason: 'forbidden'})
    }
    await press('通過')
    expect((await screen.findByRole('alert')).textContent).toContain('你現在不能做這件事')
    await waitFor(() => expect(screen.queryByRole('button', {name: '通過'})).toBeNull())
  })

  it('值不合法與自己驗自己：錯誤接在那個欄位上', async () => {
    const {api} = open(base)
    await press('編輯')
    type('標題', '新標題')
    type('為什麼改', '原因')
    api.tracker.edit = refuse(422, {reason: 'invalid', invalid: ['title']})
    await press('儲存修改')
    await waitFor(() => expect(screen.getByLabelText('標題').getAttribute('aria-invalid')).toBe('true'))
    expect(document.activeElement).toBe(screen.getByLabelText('標題'))
    api.tracker.edit = refuse(422, {reason: 'self_review'})
    await press('儲存修改')
    await waitFor(() => expect(screen.getByRole('combobox', {name: '驗收人'}).getAttribute('aria-invalid')).toBe('true'))
  })

  it('連不上：字還在，可以再送', async () => {
    const {api} = open(base)
    const text = (await screen.findByRole('textbox', {name: '回覆'})) as HTMLTextAreaElement
    fireEvent.change(text, {target: {value: '收到'}})
    api.tracker.comment = refuse(503)
    await press('送出回覆')
    expect((await screen.findByRole('alert')).textContent).toContain('你寫的還在')
    expect(text.value).toBe('收到')
  })

  it('沒改任何欄位、沒寫原因、標題清空：都不送', async () => {
    const {api} = open(base)
    const edit = vi.spyOn(api.tracker, 'edit')
    await press('編輯')
    await press('儲存修改')
    expect(await screen.findByText('請寫為什麼改')).toBeTruthy()
    type('為什麼改', '原因')
    await press('儲存修改')
    expect((await screen.findByRole('alert')).textContent).toContain('還沒有改任何欄位')
    type('標題', '  ')
    await press('儲存修改')
    expect(await screen.findByText('請填標題')).toBeTruthy()
    expect(edit).not.toHaveBeenCalled()
  })
})

describe('別人改了', () => {
  it('畫面自己在背景更新過：第一次按只給看差別、不送，第二次才帶新的版本送', async () => {
    const {api, server, qc} = open(base)
    const edit = vi.spyOn(api.tracker, 'edit').mockImplementation(async () => server.now)
    await press('編輯')
    type('標題', '我的標題')
    type('為什麼改', '原因')
    server.now = {...base, rev: 4, title: '別人的標題'}
    await act(() => qc.invalidateQueries())
    expect(await screen.findByText(/剛改過這張單/)).toBeTruthy()
    await press('儲存修改')
    expect(edit).not.toHaveBeenCalled()
    await press('儲存修改')
    await waitFor(() => expect(edit).toHaveBeenCalledWith(101, {rev: 4, fields: {title: '我的標題'}, note: '原因'}))
  })

  it('不缺東西的動作撞上別人：說變了什麼，不自己重送', async () => {
    const {api, server} = open(base)
    const sent = vi.fn(async () => {
      server.now = {...base, rev: 4, fixedVersion: 'v9'}
      throw trackerError(409, {reason: 'conflict'})
    })
    api.tracker.act = sent
    await press('通過')
    expect(await screen.findByText('修正版本：v1.1.1 改成 v9')).toBeTruthy()
    expect(sent).toHaveBeenCalledTimes(1)
  })

  it('寫到一半，動作已經不能做了：內容留著，可以放進回覆框', async () => {
    const {api, server} = open(base)
    api.tracker.act = async () => {
      server.now = {...base, rev: 4, state: {key: 'done', name: '已結案', category: 'closed'}, turn: null, actions: [], editable: []}
      throw trackerError(409, {reason: 'conflict'})
    }
    await press('退回')
    type('處理說明', '第二關還是會黑')
    await press('送出並退回負責人')
    expect(await screen.findByText(/現在不能做「退回」了/)).toBeTruthy()
    await press('放進回覆框')
    expect((screen.getByRole('textbox', {name: '回覆'}) as HTMLTextAreaElement).value).toBe('第二關還是會黑')
    expect(screen.queryByText(/現在不能做「退回」了/)).toBeNull()
  })
})

describe('先看重點', () => {
  const turn = () => screen.findByRole('region', {name: '現在輪到誰'})

  it('被退回：最上面就是最近一次退回的說明，不是交付的說明；也說過期多久', async () => {
    open(tickets[115]!)
    const top = within(await turn())
    expect(top.getByRole('heading', {name: '最新退回說明'})).toBeTruthy()
    expect(top.getByText(/第二次進場仍會發生/).textContent).toContain('\n1. 離開房間')
    expect(top.queryByText(/加入時先補送一次/)).toBeNull()
    expect(top.getByText(/^逾期 \d+ 天$/)).toBeTruthy()
    expect(within(screen.getByRole('complementary', {name: '欄位'})).queryByText(/過期|逾期/)).toBeNull() // 只說一次
  })

  it('等我驗收：最上面是交付的說明與修正版本；還沒送驗過的沒有這一塊', async () => {
    open(base)
    const top = within(await turn())
    expect(top.getByRole('heading', {name: '最新交付說明'})).toBeTruthy()
    expect(top.getByText('改成先存檔再離開。')).toBeTruthy()
    expect(top.getByText('修正版本 v1.1.1')).toBeTruthy()
    cleanup()
    open(tickets[111]!)
    expect(within(await turn()).queryByRole('heading')).toBeNull()
  })

  it('送出前說會交給誰，跟著選的人變', async () => {
    open({...tickets[111]!, assignee: tickets[101]!.assignee})
    await press('送驗')
    const form = await screen.findByRole('form', {name: '送驗'})
    expect(within(form).getByText('選好驗收人，送出後會通知對方。')).toBeTruthy()
    expect(within(form).getByLabelText('處理說明').getAttribute('placeholder')).toBe('這次完成或修正了什麼？怎麼確認？還有什麼要注意？')
    const box = within(form).getByRole('combobox', {name: '驗收人'})
    await waitFor(() => {
      if (box.getAttribute('aria-expanded') !== 'true') fireEvent.click(box)
      expect(screen.getAllByRole('option').length).toBeGreaterThan(1)
    })
    fireEvent.click(screen.getByRole('option', {name: '示範QA'}))
    expect(await within(form).findByText('會交給「示範QA」驗收，負責人仍是「示範工程師」。')).toBeTruthy()
  })
})

describe('歷程', () => {
  const rows = () => within(screen.getByRole('list', {name: '歷程，新的在前'})).getAllByRole('listitem').filter((li) => li.parentElement?.getAttribute('aria-label'))

  it('可以只看送驗與驗收；送出回覆之後換回全部，才看得到剛寫的', async () => {
    const {api, server} = open(tickets[115]!)
    api.tracker.comment = async (_, {text: note}) => {
      const e = {...tickets[115]!.events[0]!, id: 9, kind: 'commented' as const, note}
      server.now = {...server.now, events: [...server.now.events, e]}
      return e
    }
    await press('送驗與驗收（4）')
    expect(rows().map((li) => within(li).getByText(/^(送驗|退回)$/).textContent)).toEqual(['退回', '送驗', '退回', '送驗'])
    fireEvent.change(screen.getByRole('textbox', {name: '回覆'}), {target: {value: '今天修'}})
    await press('送出回覆')
    expect((await button('全部（6）')).getAttribute('aria-pressed')).toBe('true')
    expect(rows()[0]!.textContent).toContain('進度回覆')
    expect(rows()[0]!.textContent).toContain('今天修')
  })
})

describe('取消', () => {
  it('打過字才問；選不丟就留著', async () => {
    open(base)
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    await press('退回')
    await press('退回')
    expect(confirm).not.toHaveBeenCalled()
    expect(screen.queryByRole('form', {name: '退回'})).toBeNull()
    await press('退回')
    type('處理說明', '原因')
    await press('取消')
    expect(confirm).toHaveBeenCalledTimes(1)
    expect((screen.getByLabelText('處理說明') as HTMLTextAreaElement).value).toBe('原因')
  })
})

it('不存在的編號說找不到；讀取失敗可以重試', async () => {
  renderAt('/tracker/999')
  expect(await screen.findByText('找不到這張工單。')).toBeTruthy()
  cleanup()
  const api = createFakeApi(0)
  const ticket = api.tracker.ticket
  api.tracker.ticket = refuse(403, {reason: 'inactive'})
  renderAt('/tracker/101', api)
  await screen.findByText(/已經停用/)
  api.tracker.ticket = ticket
  await press('重試')
  expect(await screen.findByRole('heading', {level: 1})).toBeTruthy()
})
