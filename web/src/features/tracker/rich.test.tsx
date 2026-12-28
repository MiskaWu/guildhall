// 標註、格式與關聯工單在內頁上的反應。真的鍵盤、輸入法與版面在 e2e/fake/tracker-rich.spec.ts。
import {cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {createFakeApi} from '../../api/fake.ts'
import {linkError, tagError} from '../../api/tracker/errors.ts'
import type {TrackerEvent, TrackerTicket} from '../../api/index.ts'
import {people, who} from '../../api/tracker/fakeData.ts'
import {tickets} from '../../api/tracker/fakeTicket.ts'
import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {renderAt} from '../../test-utils.tsx'

beforeEach(() => localStorage.clear())
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function open(first: TrackerTicket) {
  const api = createFakeApi(0)
  const server = {now: first}
  api.tracker.ticket = async () => server.now
  return {api, server, ...renderAt(`/tracker/${first.id}`, api)}
}
const reply = async () => (await screen.findByRole('textbox', {name: '回覆'})) as HTMLTextAreaElement
/** 打成這樣，游標在最後。 */
const write = (box: HTMLTextAreaElement, value: string) => fireEvent.change(box, {target: {value}})
const said = (over: Partial<TrackerEvent>): TrackerEvent => ({...tickets[101]!.events[0]!, id: 50, kind: 'commented', actor: who('amy'), ...over})
const base = tickets[101]!

describe('標註', () => {
  it('選了人就送出他的帳號與位置；一樣的字自己打的不是標註', async () => {
    const {api} = open(base)
    const send = vi.spyOn(api.tracker, 'comment')
    const box = await reply()
    box.focus()
    write(box, '  @示範QA 和 @示範q')
    fireEvent.click(await screen.findByRole('option', {name: /示範QA/}))
    expect(box.value).toBe('  @示範QA 和 @示範QA ')
    fireEvent.click(screen.getByRole('button', {name: '送出回覆'}))
    await waitFor(() => expect(send).toHaveBeenCalledWith(101, {text: '@示範QA 和 @示範QA', mentions: [{at: 8, length: 5, person: 'amy'}]}))
    await waitFor(() => expect(box.value).toBe(''))
  })

  it('停用的人不在選單上', async () => {
    open(base)
    const box = await reply()
    box.focus()
    write(box, '@')
    await screen.findByRole('listbox')
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(people.filter((p) => p.active).map((p) => p.name + p.account))
  })

  it('動作的說明也能標註；動作不能做了，放進回覆框時標註還在', async () => {
    const {api, server} = open(base)
    const send = vi.spyOn(api.tracker, 'comment')
    api.tracker.act = async (_, _key, input) => {
      expect(input).toMatchObject({note: '@示範工程師', mentions: [{at: 0, length: 6, person: 'ben'}]})
      server.now = {...base, rev: 4, state: {key: 'done', name: '已結案', category: 'closed'}, turn: null, actions: [], editable: []}
      throw tagError(409, {reason: 'conflict'})
    }
    write(await reply(), '先說一句')
    fireEvent.click(screen.getByRole('button', {name: '退回'}))
    const note = (await screen.findByLabelText('處理說明')) as HTMLTextAreaElement
    note.focus()
    write(note, '@ben')
    fireEvent.click(await screen.findByRole('option', {name: /示範工程師/}))
    fireEvent.click(screen.getByRole('button', {name: '送出並退回負責人'}))
    fireEvent.click(await screen.findByRole('button', {name: '放進回覆框'}))
    expect((await reply()).value).toBe('先說一句\n@示範工程師')
    fireEvent.click(screen.getByRole('button', {name: '送出回覆'}))
    await waitFor(() => expect(send).toHaveBeenCalledWith(101, {text: '先說一句\n@示範工程師', mentions: [{at: 5, length: 6, person: 'ben'}]}))
  })

  it('重新開頁，草稿裡的標註還在', async () => {
    open(base)
    const box = await reply()
    box.focus()
    write(box, '@amy')
    fireEvent.click(await screen.findByRole('option', {name: /示範QA/}))
    cleanup()
    const {api} = open(base)
    const send = vi.spyOn(api.tracker, 'comment')
    await reply()
    fireEvent.click(screen.getByRole('button', {name: '送出回覆'}))
    await waitFor(() => expect(send).toHaveBeenCalledWith(101, {text: '@示範QA', mentions: [{at: 0, length: 5, person: 'amy'}]}))
  })

  it('標註的人剛被停用：說是標註的問題、怎麼辦，字還在', async () => {
    const {api} = open(base)
    api.tracker.comment = () => Promise.reject(tagError(422, {reason: 'invalid'}))
    const box = await reply()
    write(box, '@示範QA')
    fireEvent.click(screen.getByRole('button', {name: '送出回覆'}))
    expect((await screen.findByRole('alert')).textContent).toMatch(/標註的人可能剛被停用了.*你寫的還在/)
    expect(box.value).toBe('@示範QA')
  })

  it('改內容的原因不能標註，打 @ 不會跳選單', async () => {
    open(base)
    fireEvent.click(await screen.findByRole('button', {name: '編輯'}))
    const why = (await screen.findByLabelText('為什麼改')) as HTMLTextAreaElement
    why.focus()
    write(why, '@')
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('歷程上用現在的名字顯示成標籤；「提及我」只留標註我的', async () => {
    const mine = said({id: 51, note: '請 @舊名字 看，@示範使用者 不是標註', mentions: [{at: 2, length: 4, person: who('demo')}]})
    open({...base, events: [...base.events, mine, said({id: 52, note: '@示範使用者 只是文字'}), said({id: 53, note: '@甲', mentions: [{at: 0, length: 2, person: who('ben')}]})]})
    const tag = await screen.findByText('@示範使用者', {selector: 'span'})
    expect(tag.parentElement!.textContent).toBe('請 @示範使用者 看，@示範使用者 不是標註')
    fireEvent.click(screen.getByRole('button', {name: '提及我（1）'}))
    const list = within(screen.getByRole('list', {name: '歷程，新的在前'}))
    expect(list.getAllByRole('listitem')).toHaveLength(1)
    expect(list.getByText('@示範使用者', {selector: 'span'})).toBeTruthy()
  })
})

describe('格式', () => {
  it('說明、步驟與回覆都解讀格式；HTML 是文字，危險的網址不是連結', async () => {
    const evil = '<img src=x onerror=alert(1)> [點我](javascript:alert(1)) **重要**'
    open({...base, body: evil, steps: '1. **進入**第一關\n2. 按 `Esc`', events: [...base.events, said({note: evil})]})
    const body = await screen.findByRole('region', {name: '內容'})
    expect(within(body).getByText('重要', {selector: 'strong'})).toBeTruthy()
    expect([...body.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['1. 進入第一關\n', '2. 按 Esc'])
    expect(body.textContent).toContain('<img src=x onerror=alert(1)> [點我](javascript:alert(1)) 重要')
    expect(document.querySelectorAll('main img[src="x"], main a[href^="javascript"]')).toHaveLength(0)
    expect(within(screen.getByRole('list', {name: '歷程，新的在前'})).getByText('重要', {selector: 'strong'})).toBeTruthy()
  })

  it('按鈕改選取的字；預覽看得到結果，送出後回到輸入框', async () => {
    open(base)
    const box = await reply()
    const form = within(screen.getByRole('form', {name: '回覆'}))
    box.focus()
    write(box, '很重要')
    box.setSelectionRange(1, 3)
    fireEvent.select(box)
    fireEvent.click(form.getByRole('button', {name: '粗體'}))
    expect(box.value).toBe('很**重要**')
    expect(box.value.slice(box.selectionStart, box.selectionEnd)).toBe('重要')
    fireEvent.click(form.getByRole('button', {name: '預覽'}))
    expect(within(form.getByRole('region', {name: '預覽'})).getByText('重要', {selector: 'strong'})).toBeTruthy()
    fireEvent.click(form.getByRole('button', {name: '送出回覆'}))
    await waitFor(() => expect(form.queryByRole('region', {name: '預覽'})).toBeNull())
    expect(form.getByRole('button', {name: '預覽'}).getAttribute('aria-pressed')).toBe('false')
    fireEvent.click(form.getByRole('button', {name: '預覽'}))
    expect(form.getByText('還沒有內容可以預覽。')).toBeTruthy()
  })
})

describe('關聯工單', () => {
  const other = {id: 112, kind: 'task' as const, title: '別張單', state: {key: 'todo', name: '待處理', category: 'todo' as const}}
  const section = () => screen.findByRole('region', {name: '關聯工單'})
  const find = async (q: string) => {
    fireEvent.click(within(await section()).getByRole('button', {name: '加關聯'}))
    fireEvent.change(screen.getByLabelText('用編號或標題找'), {target: {value: q}})
  }

  it('找得到、加得上、移得掉；自己不在結果裡，加過的標出來', async () => {
    const {api} = open({...base, links: [other]})
    api.tracker.tickets = async () => ({tickets: [base, tickets[112]!, tickets[111]!], next: null})
    const link = vi.spyOn(api.tracker, 'link').mockResolvedValue({...base, links: [{...other, id: 111, title: '新加的'}, other]})
    const unlink = vi.spyOn(api.tracker, 'unlink').mockResolvedValue(base)
    await find('示範')
    const results = within(await screen.findByRole('list', {name: '找到的工單'}))
    expect(results.getAllByRole('listitem').map((li) => li.textContent)).toEqual([expect.stringMatching(/#112.*已經關聯$/), expect.stringMatching(/#111.*關聯$/)])
    fireEvent.click(results.getByRole('button', {name: '關聯工單 #111'}))
    expect(await screen.findByText('已關聯工單 #111')).toBeTruthy()
    expect(link).toHaveBeenCalledWith(101, 111)
    expect(within(await section()).getByRole('link', {name: /新加的/}).getAttribute('href')).toBe('/tracker/111')
    fireEvent.click(screen.getByRole('button', {name: '移除關聯工單 #112'}))
    await waitFor(() => expect(unlink).toHaveBeenCalledWith(101, 112))
    await waitFor(() => expect(screen.queryByRole('list', {name: '關聯工單清單'})).toBeNull())
  })

  it('滿了：說是哪一邊滿的、怎麼辦', async () => {
    const {api, server} = open(base)
    api.tracker.tickets = async () => ({tickets: [tickets[112]!], next: null})
    api.tracker.link = () => Promise.reject(linkError(409))
    await find('112')
    fireEvent.click(await screen.findByRole('button', {name: '關聯工單 #112'}))
    expect((await screen.findByRole('alert')).textContent).toContain('對方那張單已經關聯了 20 張')
    cleanup()
    server.now = base
    open({...base, links: Array.from({length: trackerContract.linksMax}, (_, i) => ({...other, id: 200 + i}))})
    fireEvent.click(within(await section()).getByRole('button', {name: '加關聯'}))
    expect(within(await section()).getByText(/這張已經滿了/)).toBeTruthy()
    expect(screen.queryByLabelText('用編號或標題找')).toBeNull()
  })

  it('不能改這張單：看得到關聯，沒有按鈕，說原因與該找誰；結束的單也是', async () => {
    open({...base, editable: [], actions: [], links: [other]})
    expect((await section()).textContent).toMatch(/能改這張單的人才能加或移除關聯：請找回報者、負責人/)
    expect(within(await section()).queryByRole('button')).toBeNull()
    cleanup()
    open({...tickets[114]!, links: [other]})
    expect((await section()).textContent).toContain('單子已經結束，關聯留作紀錄')
    cleanup()
    open(tickets[114]!)
    await screen.findByRole('region', {name: '附件'})
    expect(screen.queryByRole('region', {name: '關聯工單'})).toBeNull()
  })
})
