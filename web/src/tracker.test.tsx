// Team Tracker 的外框：誰看得到入口、網址怎麼解讀。
// 各頁自己的行為寫在各頁的測試，規則在後端，這裡都不重做。
import {cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, describe, expect, it, vi} from 'vitest'
import {createFakeApi} from './api/fake.ts'
import {renderAt} from './test-utils.tsx'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function apiFor(tracker: boolean) {
  const api = createFakeApi(0)
  const me = api.me
  api.me = async (signal) => ({...(await me(signal)), tracker})
  return api
}
const areas = () => screen.queryByRole('navigation', {name: '功能'})
const pages = () => screen.queryByRole('navigation', {name: 'Team Tracker'})

describe('入口', () => {
  it('能用的人進站先看到 Team Tracker，文件排第二；點過去網址跟著變', async () => {
    const {router} = renderAt('/', apiFor(true))
    await waitFor(() => expect(router.state.location.pathname).toBe('/tracker'))
    expect(router.history.length).toBe(1) // 按上一頁是離開網站，不是回到帶路的那一格
    expect(await screen.findByRole('navigation', {name: 'Team Tracker'})).toBeTruthy()
    const menu = screen.getByRole('navigation', {name: '功能'})
    expect(within(menu).getAllByRole('link').map((a) => [a.textContent, a.getAttribute('href')])).toEqual([['Team Tracker', '/tracker'], ['文件', '/docs']])
    fireEvent.click(within(menu).getByRole('link', {name: '文件'}))
    await waitFor(() => expect(router.state.location.pathname).toBe('/docs'))
    expect(await screen.findByText('你記得什麼？')).toBeTruthy()
    expect(pages()).toBeNull()
  })

  it('不能用的人進站是文件查詢，看不到入口，也不會去問工單的接口', async () => {
    const api = apiFor(false)
    const asked = vi.spyOn(api.tracker, 'me')
    const {router} = renderAt('/', api)
    expect(await screen.findByText('你記得什麼？')).toBeTruthy()
    expect(router.state.location.pathname).toBe('/docs')
    expect(areas()).toBeNull()
    expect(asked).not.toHaveBeenCalled()
  })

  it.each(['/tracker', '/tracker/list', '/tracker/new', '/tracker/people', '/tracker/7'])('不能用的人直接開 %s，和不存在的頁面一樣', async (url) => {
    renderAt(url, apiFor(false))
    expect(await screen.findByText('找不到這個頁面。')).toBeTruthy()
    expect(pages()).toBeNull()
    expect(areas()).toBeNull()
  })
})

describe('工單頁', () => {
  it('頁首不放文件搜尋；回到文件那邊才有', async () => {
    renderAt('/tracker/list', apiFor(true))
    await screen.findByRole('navigation', {name: 'Team Tracker'})
    expect(within(screen.getByRole('banner')).queryByRole('search')).toBeNull()
    cleanup()
    renderAt('/docs/hero', apiFor(true))
    await waitFor(() => expect(within(screen.getByRole('banner')).getByRole('search')).toBeTruthy())
  })

  it('「人員」只給能管理的人', async () => {
    const api = apiFor(true)
    renderAt('/tracker', api)
    expect(await screen.findByRole('link', {name: '人員'})).toBeTruthy()
    cleanup()
    const me = api.tracker.me
    api.tracker.me = async (signal) => ({...(await me(signal)), canManagePeople: false})
    renderAt('/tracker', api)
    expect(await screen.findByRole('link', {name: '＋ 開單'})).toBeTruthy()
    expect(screen.queryByRole('link', {name: '人員'})).toBeNull()
  })

  it('首頁沒指定分頁時：手上沒有事、有單等我驗收，就先開驗收；點過的分頁寫在網址上', async () => {
    const api = apiFor(true)
    const home = api.tracker.home
    api.tracker.home = async (signal) => ({...(await home(signal)), mine: []})
    const {router} = renderAt('/tracker', api)
    const tab = (name: RegExp) => screen.getByRole('tab', {name})
    expect((await screen.findByRole('tab', {name: /等我驗收/})).getAttribute('aria-selected')).toBe('true')
    fireEvent.click(tab(/輪到我處理/))
    expect(await screen.findByText('現在沒有事。')).toBeTruthy()
    expect(router.state.location.search).toEqual({tab: 'mine'})
  })

  it('首頁只有一種類型時不用篩選；有兩種以上才出現，選了只留那一種', async () => {
    const api = apiFor(true)
    const all = await api.tracker.home()
    const home = {...all, mine: all.mine.filter((t) => t.kind === 'task')}
    api.tracker.home = async () => home
    renderAt('/tracker', api)
    await screen.findByRole('link', {name: /#102/})
    expect(screen.queryByRole('combobox', {name: '工單類型'})).toBeNull()
    cleanup()
    api.tracker.home = async () => ({...home, mine: [...home.mine, ...home.review]})
    renderAt('/tracker', api)
    fireEvent.click(await screen.findByRole('combobox', {name: '工單類型'}))
    fireEvent.click(await screen.findByRole('option', {name: 'Bug（1）'}))
    await waitFor(() => expect(screen.queryByRole('link', {name: /#102/})).toBeNull())
    expect(screen.getByRole('link', {name: /#101/})).toBeTruthy()
  })

  it.each(['/tracker/0', '/tracker/abc', '/tracker/1.5'])('編號不對的 %s 直接說找不到，不送出請求', async (url) => {
    const api = apiFor(true)
    const asked = vi.spyOn(api.tracker, 'ticket')
    renderAt(url, api)
    expect(await screen.findByText('找不到這張工單。')).toBeTruthy()
    expect(asked).not.toHaveBeenCalled()
  })
})
