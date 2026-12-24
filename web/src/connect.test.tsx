// 連結 Discord 帳號的頁面：給定伺服器的回應，畫面說的對不對、按了送出什麼。
import {cleanup, fireEvent, screen, waitFor} from '@testing-library/react'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {ApiError} from './api/index.ts'
import {createFakeApi, type FakeApi} from './api/fake.ts'
import {renderAt} from './test-utils.tsx'

const nav = vi.hoisted(() => ({navigateTo: vi.fn()}))
vi.mock('./features/navigation.ts', () => nav)

beforeEach(() => nav.navigateTo.mockClear())
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const PAGE = '/connect/discord'
const confirmButton = () => screen.findByRole('button', {name: '是我的帳號，連結'})
function without(links: 'links' | 'all' = 'links'): FakeApi {
  const api = createFakeApi(0)
  api.links = async () => []
  if (links === 'all') api.me = async () => ({subject: 'a', name: '甲', groups: [], admin: false, discord: false, tracker: false})
  return api
}

describe('確認連結', () => {
  it('先寫明哪個 Discord 帳號連到誰，按了才送出，然後整頁前往登入', async () => {
    const api = without()
    renderAt(`${PAGE}?ticket=demo-ticket`, api)
    const button = await confirmButton()
    const box = screen.getByLabelText('確認連結')
    expect(box.textContent).toContain('要把 Discord 帳號 demo_dc 連到你的帳號 示範使用者 嗎')
    expect(box.textContent).toContain('只連你自己的 Discord 帳號')
    expect(api.calls.startLink).toEqual([])
    fireEvent.click(button)
    await waitFor(() => expect(nav.navigateTo).toHaveBeenCalledWith('/connect/discord?result=linked'))
    expect(api.calls.startLink).toEqual(['demo-ticket'])
    expect((screen.getByRole('button', {name: '前往登入…'}) as HTMLButtonElement).disabled).toBe(true)
  })

  it('票過期：開頁時就說，或按下去才發現，都是同一句話，沒有確認按鈕', async () => {
    renderAt(`${PAGE}?ticket=old`, without())
    expect((await screen.findByRole('alert')).textContent).toContain('這個連結已經失效')
    expect(screen.queryByRole('button', {name: '是我的帳號，連結'})).toBeNull()
    cleanup()
    const api = without()
    api.startLink = () => Promise.reject(new ApiError(422, 'http_422', '送出的欄位不合規定'))
    renderAt(`${PAGE}?ticket=demo-ticket`, api)
    fireEvent.click(await confirmButton())
    expect((await screen.findByRole('alert')).textContent).toContain('這個連結已經失效')
    expect(nav.navigateTo).not.toHaveBeenCalled()
  })

  it('伺服器忙：留在原地，可以再按一次', async () => {
    const api = without()
    api.startLink = () => Promise.reject(new ApiError(503, 'http_503', '伺服器正忙，請稍後再試'))
    renderAt(`${PAGE}?ticket=demo-ticket`, api)
    fireEvent.click(await confirmButton())
    expect((await screen.findByRole('alert')).textContent).toContain('伺服器正忙')
    expect(((await confirmButton()) as HTMLButtonElement).disabled).toBe(false)
  })
})

describe('結果與目前的連結', () => {
  it('每種結果各有一句話；失敗的用警示', async () => {
    for (const [result, text, role] of [
      ['linked', '連好了', 'status'],
      ['other-person', '不是同一個', 'alert'],
      ['taken', '已經連到另一個人', 'alert'],
      ['failed', '沒有連成', 'alert'],
    ] as const) {
      renderAt(`${PAGE}?result=${result}`)
      expect((await screen.findByRole(role)).textContent).toContain(text)
      cleanup()
    }
  })

  it('取消連結：先問過才做，做完列表與網址上的「連好了」都不見', async () => {
    const api = createFakeApi(0)
    const ask = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const {router} = renderAt(`${PAGE}?result=linked`, api)
    fireEvent.click(await screen.findByRole('button', {name: '取消連結'}))
    expect(api.calls.unlink).toBe(0)
    ask.mockReturnValue(true)
    fireEvent.click(screen.getByRole('button', {name: '取消連結'}))
    await screen.findByText(/你還沒有連結 Discord 帳號/)
    expect(api.calls.unlink).toBe(1)
    await waitFor(() => expect(screen.queryByText(/連好了/)).toBeNull())
    expect(router.state.location.href).toBe(PAGE)
  })

  it('取消失敗：說連結還在', async () => {
    const api = createFakeApi(0)
    api.unlink = () => Promise.reject(new ApiError(503, 'http_503', '伺服器正忙，請稍後再試'))
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    renderAt(PAGE, api)
    fireEvent.click(await screen.findByRole('button', {name: '取消連結'}))
    expect((await screen.findByRole('alert')).textContent).toContain('取消失敗，連結還在')
    expect(screen.getByText('demo_dc')).toBeTruthy()
  })
})

describe('網站沒開 Discord 收錄', () => {
  it('選單沒有入口；直接開網址只說不需要，不去問伺服器', async () => {
    const api = without('all')
    const asked = vi.spyOn(api, 'linkTicket')
    renderAt(`${PAGE}?ticket=demo-ticket`, api)
    await screen.findByText(/沒有開放從 Discord 收錄/)
    expect(screen.queryByRole('link', {name: '連結 Discord 帳號'})).toBeNull()
    expect(asked).not.toHaveBeenCalled()
    cleanup()
    renderAt('/')
    expect((await screen.findByRole('link', {name: '連結 Discord 帳號'})).getAttribute('href')).toBe(PAGE)
  })
})
