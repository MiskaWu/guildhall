// 畫面測試只問一件事：給定這份回應，畫面對不對。搜尋、去重、權限這些規則在後端，
// 由整合時的 Playwright 對真後端驗，這裡不重做一份。
import {act, cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {ApiError} from './api/index.ts'
import {createFakeApi, type FakeApi} from './api/fake.ts'
import {setUnsaved} from './features/unsaved.ts'
import {renderAt} from './test-utils.tsx'

const nav = vi.hoisted(() => ({navigateTo: vi.fn()}))
vi.mock('./features/navigation.ts', () => nav)

beforeEach(() => nav.navigateTo.mockClear())
afterEach(() => {
  cleanup()
  setUnsaved('capture', false)
  vi.useRealTimers()
})

const SEARCH_HREF = '/search?q=%E5%8D%87%E6%98%9F'
const hrefs = () => screen.getAllByRole('link').map((a) => a.getAttribute('href') ?? '')

describe('搜尋結果', () => {
  it('分清分享者與作者、分享日期與收錄時間，標出分享的是第幾版', async () => {
    renderAt('/search?q=8+枚')
    const card = (await screen.findByRole('heading', {name: '角色升星設計'})).closest('li')!
    expect(within(card).getByText(/分享者：小明（Discord #玩法設計）/)).toBeTruthy()
    expect(within(card).getByText(/分享日期：2026-11-18/)).toBeTruthy()
    expect(within(card).getByText(/文件作者：企劃甲/)).toBeTruthy()
    expect(within(card).getByText(/收錄時間：2026-11-19/)).toBeTruthy()
    expect(within(card).getByText('這次分享的是第 1 版')).toBeTruthy()
    expect(within(card).getByText(/之後有新版（目前最新是第 2 版）/)).toBeTruthy()
  })

  it('每個連結都指向那次分享釘住的版本，而且網址長得和「複製固定連結」一樣', async () => {
    renderAt('/search?q=8+枚')
    await screen.findByRole('heading', {name: '角色升星設計'})
    const docLinks = hrefs().filter((h) => h.startsWith('/docs/'))
    expect(docLinks.length).toBeGreaterThanOrEqual(2) // 標題與「開啟第 1 版」
    for (const h of docLinks) expect(h).toBe('/docs/hero?v=1')
  })

  it('點標題打開的是第 1 版，不是最新版', async () => {
    renderAt('/search?q=8+枚')
    fireEvent.click(await screen.findByRole('link', {name: '角色升星設計'}))
    expect((await screen.findByLabelText('文件內容')).textContent).toContain('8 枚碎片')
    expect(screen.getByText('固定在第 1 版')).toBeTruthy()
    expect((screen.getByLabelText('固定連結') as HTMLInputElement).value).toMatch(/\/docs\/hero\?v=1$/)
  })

  it('一份文件有兩次分享時，各自帶自己的版本', async () => {
    renderAt('/search?q=升星')
    await screen.findByRole('heading', {name: '角色升星設計'})
    const versions = hrefs().filter((h) => h.startsWith('/docs/'))
    expect(versions).toContain('/docs/hero?v=1')
    expect(versions).toContain('/docs/hero?v=2')
    expect(screen.getByText('就是最新版')).toBeTruthy()
  })

  it('來源失效與已恢復待確認分開顯示', async () => {
    renderAt('/search')
    const balance = (await screen.findByRole('heading', {name: '平衡數值表'})).closest('li')!
    expect(within(balance).getByText('來源已失效')).toBeTruthy()
    expect(within(balance).queryByText('授權已恢復，待重新確認')).toBeNull()
    const legacy = screen.getByRole('heading', {name: '舊任務表'}).closest('li')!
    expect(within(legacy).getByText('授權已恢復，待重新確認')).toBeTruthy()
    expect(within(legacy).queryByText('來源已失效')).toBeNull()
  })

  it('沒有結果與超過上限都會說明', async () => {
    renderAt('/search?q=沒有這個')
    expect(await screen.findByText('沒有符合的分享紀錄。')).toBeTruthy()
    cleanup()
    const api = createFakeApi(0)
    const real = api.search.bind(api)
    api.search = async (q, s) => ({...(await real(q, s)), truncated: true})
    renderAt('/search?q=升星', api)
    expect((await screen.findByRole('status')).textContent).toContain('只顯示前 100 份')
  })

  it('日期區間顛倒時擋住送出並說明', async () => {
    renderAt('/search?from=2026-12-02&to=2026-11-18')
    expect((await screen.findByRole('alert')).textContent).toContain('起始日不能晚於結束日')
    expect((screen.getByRole('button', {name: '搜尋'}) as HTMLButtonElement).disabled).toBe(true)
  })
})

describe('中文輸入法', () => {
  // 瀏覽器的規則：Enter 的 keydown 沒被取消，才會做隱含送出。jsdom 不會，所以在這裡照規則補上，
  // 讓「路由有沒有跳」是真的結果。
  function pressEnter(box: HTMLElement, init: KeyboardEventInit & {keyCode?: number}) {
    const notCanceled = fireEvent.keyDown(box, {key: 'Enter', ...init})
    if (notCanceled) fireEvent.submit(box.closest('form')!)
  }

  it('組字中按 Enter 不送出；組字結束後才送出', async () => {
    const {router} = renderAt('/')
    const box = await screen.findByRole('searchbox', {name: /關鍵字/})
    fireEvent.change(box, {target: {value: '8 枚'}})
    pressEnter(box, {isComposing: true, keyCode: 229})
    expect(router.state.location.pathname).toBe('/')
    pressEnter(box, {isComposing: false, keyCode: 13})
    await waitFor(() => expect(router.state.location.pathname).toBe('/search'))
    expect(router.state.location.search).toEqual({q: '8 枚'})
  })

  it('Safari：組字結束那次 keydown 的 isComposing 已是 false，但 keyCode 仍是 229，也不送出', async () => {
    const {router} = renderAt('/')
    const box = await screen.findByRole('searchbox', {name: /關鍵字/})
    fireEvent.change(box, {target: {value: '8 枚'}})
    pressEnter(box, {isComposing: false, keyCode: 229})
    expect(router.state.location.pathname).toBe('/')
  })
})

describe('文件頁', () => {
  it('沒有 v 時顯示最新版並明講；固定連結帶明確版本', async () => {
    renderAt('/docs/hero')
    expect(await screen.findByText('目前最新版（第 2 版）')).toBeTruthy()
    expect((await screen.findByLabelText('文件內容')).textContent).toContain('12 枚碎片')
    expect((screen.getByLabelText('固定連結') as HTMLInputElement).value).toMatch(/\/docs\/hero\?v=2$/)
    expect(hrefs()).toContain('/capture?doc=hero')
  })

  it('釘在舊版時提醒之後有新版', async () => {
    renderAt('/docs/hero?v=1')
    expect(await screen.findByText(/之後有新版（最新是第 2 版）/)).toBeTruthy()
  })

  it('Office 檔提供下載原檔，來源失效單獨標出', async () => {
    renderAt('/docs/balance?v=1')
    expect(await screen.findByText(/還不能預覽/)).toBeTruthy()
    expect(screen.getAllByRole('link', {name: '下載原檔'}).length).toBeGreaterThan(0)
    const notes = screen.getByLabelText('文件狀態')
    expect(within(notes).getByText('來源已失效')).toBeTruthy()
    expect(within(notes).queryByText('授權已恢復，待重新確認')).toBeNull()
  })

  it('只有 http(s) 的原連結才會變成連結', async () => {
    const api = createFakeApi(0)
    const real = api.page.bind(api)
    api.page = async (id, v, s) => {
      const p = await real(id, v, s)
      return {...p, sharings: p.sharings.map((x, i) => (i === 0 ? {...x, url: 'javascript:alert(1)'} : x))}
    }
    renderAt('/docs/hero?v=1', api)
    await screen.findByLabelText('文件內容')
    const originals = screen.getAllByRole('link', {name: '原連結'})
    expect(originals).toHaveLength(1) // 另一筆是 https，javascript: 那筆被丟掉
    expect(originals[0]!.getAttribute('href')).toMatch(/^https:/)
  })

  it('文件編號格式不對時不發請求，直接說明；找不到時顯示同一句話', async () => {
    renderAt('/docs/' + encodeURIComponent('bad id'))
    expect((await screen.findByRole('alert')).textContent).toContain('格式不對')
    cleanup()
    renderAt('/docs/nope')
    expect((await screen.findByRole('alert')).textContent).toContain('找不到，或你沒有權限查看')
  })
})

describe('收錄頁', () => {
  it('預設分享日期是本機的今天，不是 UTC 的今天', async () => {
    process.env.TZ = 'Asia/Taipei'
    vi.useFakeTimers({toFake: ['Date'], now: new Date('2026-12-17T20:30:00Z')}) // 台北 12/18 04:30
    renderAt('/capture')
    expect(((await screen.findByLabelText(/分享日期/)) as HTMLInputElement).value).toBe('2026-12-18')
  })

  it('沒填完不會送出，並標出缺哪些', async () => {
    const api = createFakeApi(0)
    renderAt('/capture', api)
    fireEvent.click(await screen.findByRole('button', {name: '送出收錄'}))
    expect(await screen.findByText('請選一個檔案')).toBeTruthy()
    expect(screen.getByText('請選群組')).toBeTruthy()
    expect(screen.getByText('請選來源')).toBeTruthy()
    expect(api.calls.capture).toHaveLength(0)
  })

  it('沒有自訂文件編號欄位；從文件頁來的才指定既有文件', async () => {
    renderAt('/capture')
    const form = (await screen.findByRole('button', {name: '送出收錄'})).closest('form')!
    expect(within(form).queryByLabelText(/文件編號/)).toBeNull()
    cleanup()
    renderAt('/capture?doc=hero')
    expect(await screen.findByText(/替「角色升星設計」上傳新版/)).toBeTruthy()
  })

  it('離開前提示：有填過東西就登記為未送出', async () => {
    const {hasUnsaved} = await import('./features/unsaved.ts')
    renderAt('/capture')
    fireEvent.change(await screen.findByLabelText(/頻道或資料夾/), {target: {value: '玩法設計'}})
    await waitFor(() => expect(hasUnsaved()).toBe(true))
  })
})

describe('登入失效與身分', () => {
  function expiringApi(): FakeApi {
    const api = createFakeApi(0)
    api.search = () => Promise.reject(new ApiError(401, 'unauthenticated', '需要登入'))
    return api
  }

  it('任何請求回 401：沒有未送出的內容就導向登入，並帶回目前的位置', async () => {
    renderAt('/search?q=升星', expiringApi())
    // next 是目前網址（已含百分比編碼的 q），整串再編碼一次放進參數。
    await waitFor(() => expect(nav.navigateTo).toHaveBeenCalledWith('/auth/login?next=' + encodeURIComponent(SEARCH_HREF)))
  })

  it('有未送出的內容時不自動離開，改成提示並讓使用者決定', async () => {
    setUnsaved('capture', true)
    renderAt('/search?q=升星', expiringApi())
    expect((await screen.findByText(/還有沒送出的內容/)).textContent).toContain('登入已失效')
    expect(nav.navigateTo).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', {name: '前往登入'}))
    expect(nav.navigateTo).toHaveBeenCalledOnce()
  })

  it('換了身分：已輸入的內容、上一個人的快取都清掉', async () => {
    const api = createFakeApi(0)
    let subject = 'a'
    api.me = async () => ({subject, name: subject, groups: ['企劃組'], admin: false})
    const {qc} = renderAt('/capture', api)
    const channel = (await screen.findByLabelText(/頻道或資料夾/)) as HTMLInputElement
    fireEvent.change(channel, {target: {value: '玩法設計'}})
    expect(channel.value).toBe('玩法設計')
    expect(qc.getQueryCache().findAll({queryKey: ['content', 'a']}).length).toBeGreaterThan(0)
    subject = 'b'
    await act(async () => {
      await qc.invalidateQueries({queryKey: ['me']})
    })
    await waitFor(() => expect(((screen.getByLabelText(/頻道或資料夾/)) as HTMLInputElement).value).toBe(''))
    expect(qc.getQueryCache().findAll({queryKey: ['content', 'a']})).toHaveLength(0)
  })

  it('登出呼叫 POST /auth/logout 後回首頁；換帳號是強制重新輸入帳密的登入網址', async () => {
    const api = createFakeApi(0)
    renderAt('/search?q=升星', api)
    const switchAccount = await screen.findByRole('link', {name: '換帳號'})
    expect(switchAccount.getAttribute('href')).toBe('/auth/login?next=' + encodeURIComponent(SEARCH_HREF) + '&prompt=login')
    fireEvent.click(screen.getByRole('button', {name: '登出'}))
    await waitFor(() => expect(nav.navigateTo).toHaveBeenCalledWith('/'))
    expect(api.calls.logout).toBe(1)
  })
})

describe('管理者', () => {
  it('撤下前要確認；確認後呼叫授權變更', async () => {
    const api = createFakeApi(0)
    renderAt('/capture', api)
    fireEvent.change(await screen.findByLabelText('文件編號'), {target: {value: 'hero'}})
    vi.spyOn(window, 'confirm').mockReturnValueOnce(false)
    fireEvent.click(screen.getByRole('button', {name: '撤下'}))
    expect(api.calls.setAccess).toHaveLength(0)
    vi.spyOn(window, 'confirm').mockReturnValueOnce(true)
    fireEvent.click(screen.getByRole('button', {name: '撤下'}))
    await waitFor(() => expect(api.calls.setAccess).toEqual([{id: 'hero', allowed: false}]))
  })
})
