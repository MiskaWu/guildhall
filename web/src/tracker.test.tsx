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
  it('能用的人在頁首看到「文件」與「Team Tracker」，點過去網址跟著變', async () => {
    const {router} = renderAt('/', apiFor(true))
    const menu = await screen.findByRole('navigation', {name: '功能'})
    expect(within(menu).getAllByRole('link').map((a) => [a.textContent, a.getAttribute('href')])).toEqual([['文件', '/'], ['Team Tracker', '/tracker']])
    fireEvent.click(within(menu).getByRole('link', {name: 'Team Tracker'}))
    await waitFor(() => expect(router.state.location.pathname).toBe('/tracker'))
    expect(await screen.findByRole('navigation', {name: 'Team Tracker'})).toBeTruthy()
  })

  it('不能用的人看不到入口，也不會去問工單的接口', async () => {
    const api = apiFor(false)
    const asked = vi.spyOn(api.tracker, 'me')
    renderAt('/', api)
    await screen.findByLabelText('帳號選單：示範使用者')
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
    expect(await screen.findByRole('link', {name: '開單'})).toBeTruthy()
    expect(screen.queryByRole('link', {name: '人員'})).toBeNull()
  })

  it.each(['/tracker/0', '/tracker/abc', '/tracker/1.5'])('編號不對的 %s 直接說找不到，不送出請求', async (url) => {
    const api = apiFor(true)
    const asked = vi.spyOn(api.tracker, 'ticket')
    renderAt(url, api)
    expect(await screen.findByText('找不到這張工單。')).toBeTruthy()
    expect(asked).not.toHaveBeenCalled()
  })
})
