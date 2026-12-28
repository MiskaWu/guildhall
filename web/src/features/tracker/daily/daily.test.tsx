// 日報在真瀏覽器裡不好造的情況：別的分頁先存、跨過午夜、回應斷掉、後端退回，以及通知怎麼寫、點了去哪。
import {act, cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, describe, expect, it, vi} from 'vitest'
import {createFakeApi} from '../../../api/fake.ts'
import {ApiError, type TrackerDaily, type TrackerMyDaily} from '../../../api/index.ts'
import {dailyError} from '../../../api/tracker/errors.ts'
import {people, who} from '../../../api/tracker/fakeData.ts'
import {dailyWhy} from '../../../core/tracker/whyNot.ts'
import {renderAt} from '../../../test-utils.tsx'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const box = (name: string) => screen.findByRole<HTMLTextAreaElement>('textbox', {name})
const type = async (name: string, value: string) => fireEvent.change(await box(name), {target: {value}})
const press = async (name: string) => act(async () => fireEvent.click(await screen.findByRole('button', {name})))
const said = () => screen.getAllByRole('status').map((e) => e.textContent)

const saved = (over: Partial<TrackerDaily> = {}): TrackerDaily => ({
  day: '2026-12-24', rev: 1, attendance: 'present', health: 'normal', yesterday: '做完甲', plan: '要做乙', blockers: '', helper: null, tickets: [],
  submitted: '2026-12-24T01:00:00Z', updated: '2026-12-24T01:00:00Z', ...over,
})
/** server.now 是伺服器現在的樣子，隨時可以換。 */
function open(mine: TrackerDaily | null, past: TrackerDaily[] = []) {
  const api = createFakeApi(0)
  const server: {now: TrackerMyDaily} = {now: {today: '2026-12-24', mine, past, next: null}}
  api.tracker.daily = async () => server.now
  const save = vi.spyOn(api.tracker, 'saveDaily')
  return {api, server, save, ...renderAt('/tracker/daily', api)}
}

describe('填日報', () => {
  it('缺必填不送出，焦點到第一個；休假就不用寫', async () => {
    const {save} = open(null)
    await press('正式提交')
    expect(await screen.findByText('請填昨日成果')).toBeTruthy()
    expect(document.activeElement).toBe(await box('昨日成果（必填）'))
    expect(save).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('radio', {name: '休假'}))
    expect(screen.queryByText('請填昨日成果')).toBeNull()
    save.mockResolvedValueOnce(saved({attendance: 'leave', yesterday: '', plan: ''}))
    await press('正式提交')
    expect(save).toHaveBeenLastCalledWith({day: '2026-12-24', rev: 0, submit: true, attendance: 'leave', health: 'normal', yesterday: '', plan: '', blockers: '', helper: '', tickets: []})
    expect(await screen.findByText('提交好了，大家看得到了。')).toBeTruthy()
  })

  it('草稿可以還沒寫完；提交過就沒有草稿按鈕，並說為什麼', async () => {
    const {save, server} = open(null)
    await type('今日計畫（必填）', '先寫一半')
    const draft = saved({yesterday: '', plan: '先寫一半', submitted: null})
    save.mockImplementationOnce(async () => (server.now = {...server.now, mine: draft}).mine!)
    await press('儲存草稿')
    expect(save).toHaveBeenCalledWith(expect.objectContaining({submit: false, plan: '先寫一半'}))
    expect(await screen.findByText('草稿存好了，只有你看得到。')).toBeTruthy()
    cleanup()
    open(saved())
    expect(await screen.findByRole('button', {name: '更新日報'})).toBeTruthy()
    expect(screen.queryByRole('button', {name: '儲存草稿'})).toBeNull()
    expect(said()).toContain(dailyWhy.noWayBack)
  })

  it('連按兩下只送一次', async () => {
    const {save} = open(saved())
    await type('今日計畫（必填）', '改了')
    let answer: (d: TrackerDaily) => void = () => {}
    save.mockReturnValue(new Promise((done) => (answer = done)))
    const form = screen.getByRole('form', {name: /的日報$/})
    fireEvent.submit(form)
    fireEvent.submit(form)
    expect(save).toHaveBeenCalledTimes(1)
    await act(async () => answer(saved({rev: 2, plan: '改了'})))
  })

  it('帶入前次計畫：空的直接帶，有字先問，取消就不動', async () => {
    open(null, [saved({day: '2026-12-23', plan: '約時間\n對版本'})])
    await press('帶入前次計畫')
    const yesterday = await box('昨日成果（必填）')
    expect(yesterday.value).toBe('約時間\n對版本')
    await type('昨日成果（必填）', '我寫的')
    await press('帶入前次計畫')
    expect(yesterday.value).toBe('我寫的')
    await press('取消')
    expect(yesterday.value).toBe('我寫的')
    await press('帶入前次計畫')
    await press('接在後面')
    expect(yesterday.value).toBe('我寫的\n約時間\n對版本')
    await press('帶入前次計畫')
    await press('換掉現在的字')
    expect(yesterday.value).toBe('約時間\n對版本')
  })

  it('別的分頁先存了：打的字還在，兩邊不一樣的列出來，再按一次才照表單存', async () => {
    const {save, server} = open(saved())
    await type('今日計畫（必填）', '我的計畫')
    server.now = {...server.now, mine: saved({rev: 2, yesterday: '那邊補的', plan: '那邊的計畫'})}
    save.mockRejectedValueOnce(dailyError(409, {reason: 'conflict'}))
    await press('更新日報')
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain(dailyWhy.conflict)
    expect(alert.textContent).toContain('今日計畫，存好的是：那邊的計畫')
    expect(alert.textContent).not.toContain('那邊補的')
    expect((await box('今日計畫（必填）')).value).toBe('我的計畫')
    expect((await box('昨日成果（必填）')).value).toBe('那邊補的')
    save.mockResolvedValueOnce(saved({rev: 3, yesterday: '那邊補的', plan: '我的計畫'}))
    await press('更新日報')
    expect(save).toHaveBeenLastCalledWith(expect.objectContaining({rev: 2, yesterday: '那邊補的', plan: '我的計畫'}))
    expect(await screen.findByText('更新好了。')).toBeTruthy()
  })

  it('別的分頁先存了：也可以改用存好的那一份', async () => {
    const {save, server} = open(saved())
    await type('今日計畫（必填）', '我的計畫')
    server.now = {...server.now, mine: saved({rev: 2, plan: '那邊的計畫'})}
    save.mockRejectedValueOnce(dailyError(409, {reason: 'conflict'}))
    await press('更新日報')
    await press('改用存好的那一份')
    expect((await box('今日計畫（必填）')).value).toBe('那邊的計畫')
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('回應斷掉其實存好了：再按一次就認出來，不當成別人改的', async () => {
    const {save, server} = open(null)
    await type('昨日成果（必填）', '做完甲')
    await type('今日計畫（必填）', '要做乙')
    save.mockRejectedValueOnce(new ApiError(0, 'network', '連不上'))
    await press('正式提交')
    expect((await screen.findByRole('alert')).textContent).toBe(dailyWhy.unsure)
    server.now = {...server.now, mine: saved()}
    save.mockRejectedValueOnce(dailyError(409, {reason: 'conflict'}))
    await press('正式提交')
    expect(await screen.findByText('提交好了，大家看得到了。')).toBeTruthy()
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('寫到一半過了午夜：說明原因，字還在，可以改成今天的', async () => {
    const {save, server} = open(null)
    await type('昨日成果（必填）', '做完甲')
    await type('今日計畫（必填）', '要做乙')
    server.now = {today: '2026-12-25', mine: null, past: [], next: null}
    save.mockRejectedValueOnce(dailyError(409, {reason: 'not_today'}))
    await press('正式提交')
    expect((await screen.findByRole('alert')).textContent).toContain(`現在是 12 月 25 日（五）了。${dailyWhy.notToday}`)
    expect(screen.getByRole<HTMLButtonElement>('button', {name: '正式提交'}).disabled).toBe(true)
    await press('改成 12 月 25 日（五）的日報')
    expect((await box('今日計畫（必填）')).value).toBe('要做乙')
    save.mockResolvedValueOnce(saved({day: '2026-12-25'}))
    await press('正式提交')
    expect(save).toHaveBeenLastCalledWith(expect.objectContaining({day: '2026-12-25', rev: 0, plan: '要做乙'}))
  })

  it('沒有動過的表單，換日就自己換成新的一天', async () => {
    const {server, qc} = open(saved())
    expect(await screen.findByRole('heading', {name: '12 月 24 日（四）的日報'})).toBeTruthy()
    server.now = {today: '2026-12-25', mine: null, past: [saved()], next: null}
    await act(async () => void (await qc.invalidateQueries()))
    expect(await screen.findByRole('heading', {name: '12 月 25 日（五）的日報'})).toBeTruthy()
    expect((await box('今日計畫（必填）')).value).toBe('')
  })

  it('後端說幫手不行：標在那一欄，換了就不見', async () => {
    const {save} = open(saved({health: 'blocked', blockers: '卡', helper: who('ben')}))
    await type('阻礙（必填）', '卡在別處')
    save.mockRejectedValueOnce(dailyError(422, {reason: 'invalid', daily: ['helper']}))
    await press('更新日報')
    expect(await screen.findByText(/不能請這個人幫忙，可能剛被停用/)).toBeTruthy()
    fireEvent.click(screen.getByRole('radio', {name: '正常'}))
    expect(screen.queryByRole('combobox', {name: /請誰幫忙/})).toBeNull()
  })

  it('沒有別人能幫忙：說為什麼', async () => {
    const {api} = open(saved({health: 'risk', blockers: '卡'}))
    api.tracker.people = async () => people.slice(0, 1)
    expect(await screen.findByText(dailyWhy.nobodyToAsk)).toBeTruthy()
  })

  it('沒存就離開會問；存好了就不問', async () => {
    const {router, save} = open(null)
    const ask = vi.spyOn(window, 'confirm').mockReturnValue(false)
    await type('今日計畫（必填）', '寫到一半')
    const tabs = within(screen.getByRole('navigation', {name: 'Team Tracker'}))
    fireEvent.click(tabs.getByRole('link', {name: '清單'}))
    await waitFor(() => expect(ask).toHaveBeenCalledTimes(1))
    expect(router.state.location.pathname).toBe('/tracker/daily')
    save.mockResolvedValueOnce(saved({yesterday: '', plan: '寫到一半', submitted: null}))
    await press('儲存草稿')
    fireEvent.click(tabs.getByRole('link', {name: '清單'}))
    await waitFor(() => expect(router.state.location.pathname).toBe('/tracker/list'))
    expect(ask).toHaveBeenCalledTimes(1)
  })
})

describe('看大家的', () => {
  it('朝會開著的時候有人剛交、順序變了，畫面不會自己跳人', async () => {
    const api = createFakeApi(0)
    const first = await api.tracker.teamDaily()
    const [ben, cat, ...rest] = first.people
    const answer = vi.spyOn(api.tracker, 'teamDaily').mockResolvedValue({...first, people: [cat!, ...rest]})
    const {qc} = renderAt('/tracker/daily/standup', api)
    expect(await screen.findByRole('heading', {name: '示範美術'})).toBeTruthy()
    answer.mockResolvedValue({...first, people: [ben!, cat!, ...rest]})
    await act(async () => void (await qc.invalidateQueries()))
    expect(await screen.findByText(/第 2 位/)).toBeTruthy()
    expect(screen.getByRole('heading', {name: '示範美術'})).toBeTruthy()
  })

  it('還沒到的日子：說明原因，可以回到今天', async () => {
    const api = createFakeApi(0)
    api.tracker.teamDaily = async () => Promise.reject(dailyError(422, {reason: 'invalid', daily: ['day']}))
    renderAt('/tracker/daily/team?day=2030-01-01', api)
    expect((await screen.findByRole('alert')).textContent).toContain(dailyWhy.future)
    expect(screen.getByRole('link', {name: '看今天的'}).getAttribute('href')).toBe('/tracker/daily/team')
  })

  it('首頁那一行：沒寫、草稿、已交各說各的；讀不到也不擋首頁', async () => {
    for (const [mine, text, link] of [
      [null, '今天的日報還沒寫。', '填寫日報'],
      [saved({submitted: null}), '今天的日報還是草稿，還沒提交。', '繼續填寫'],
      [saved(), '今天的日報已在 09:00 提交。', '看日報'],
    ] as const) {
      const api = createFakeApi(0)
      api.tracker.daily = async () => ({today: '2026-12-24', mine, past: [], next: null})
      renderAt('/tracker', api)
      expect(await screen.findByText(text)).toBeTruthy()
      expect(screen.getByRole('link', {name: link}).getAttribute('href')).toBe('/tracker/daily')
      cleanup()
    }
    const api = createFakeApi(0)
    api.tracker.daily = async () => Promise.reject(dailyError(500))
    renderAt('/tracker', api)
    expect(await screen.findByRole('tab', {name: /輪到我處理/})).toBeTruthy()
  })

  it('日報的通知：說誰要幫忙，點了到那個人那天的日報，那一則變成已讀', async () => {
    const api = createFakeApi(0)
    api.tracker.notices = async () => ({unread: 1, notices: [{id: 9, reason: 'help', read: false, ticket: null, title: '', event: null, daily: {author: who('ben'), day: '2026-12-24', at: '2026-12-24T01:50:00Z'}}]})
    const read = vi.spyOn(api.tracker, 'readNotices')
    const {router} = renderAt('/tracker', api)
    await screen.findByRole('tab', {name: /輪到我處理/})
    fireEvent.click(screen.getByRole('button', {name: /^通知/}))
    const link = await screen.findByRole('link', {name: /示範工程師的日報，12 月 24 日（四）/})
    expect(link.textContent).toContain('請你幫忙：示範工程師 遇到阻礙2026-12-24 09:50')
    expect(link.getAttribute('href')).toBe('/tracker/daily/standup?day=2026-12-24&who=ben')
    fireEvent.click(link)
    expect(await screen.findByRole('heading', {name: '示範工程師'})).toBeTruthy()
    expect(router.state.location.search).toMatchObject({day: '2026-12-24', who: 'ben'})
    await waitFor(() => expect(read).toHaveBeenCalledWith({from: 9, upTo: 9}))
  })
})
