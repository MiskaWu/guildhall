// 畫面測試只問一件事：給定這份回應，畫面對不對。搜尋、去重、權限這些規則在後端，
// 由整合時的 Playwright 對真後端驗，這裡不重做一份。
import {act, cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {ApiError} from './api/index.ts'
import {createFakeApi, type FakeApi} from './api/fake.ts'
import {notifyUnauthenticated} from './features/authEvents.ts'
import {rememberSearch} from './features/lastSearch.ts'
import {leaveMessage} from './features/unsaved.tsx'
import {renderAt} from './test-utils.tsx'

const nav = vi.hoisted(() => ({navigateTo: vi.fn()}))
vi.mock('./features/navigation.ts', () => nav)

beforeEach(() => nav.navigateTo.mockClear())
afterEach(() => {
  cleanup()
  sessionStorage.clear()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

const SEARCH_HREF = '/search?q=%E5%8D%87%E6%98%9F'
const hrefs = () => screen.getAllByRole('link').map((a) => a.getAttribute('href') ?? '')

describe('搜尋結果', () => {
  it('一次分享一列：誰、在哪、什麼時候，標出分享的是第幾版，作者與收錄時間分開寫', async () => {
    renderAt('/search?q=8+枚')
    const row = (await screen.findByRole('link', {name: '角色升星設計'})).closest('li')!
    expect(within(row).getByText('小明')).toBeTruthy()
    expect(within(row).getByText(/分享到 Discord #玩法設計/)).toBeTruthy()
    expect(within(row).getByText('2026-11-18')).toBeTruthy()
    expect(within(row).getByText(/作者 企劃甲/)).toBeTruthy()
    expect(row.textContent).toContain('收錄 2026-11-19')
    expect(row.textContent).toContain('群組 企劃組')
    expect(within(row).getByText('這次分享的是第 1 版，之後有新版（最新是第 2 版）')).toBeTruthy()
    expect(within(row).getByText('收錄副本')).toBeTruthy()
  })

  it('收錄者和分享者不同才多一句「（某某 收錄）」；相同就不重複', async () => {
    renderAt('/search?q=12+枚')
    const diff = (await screen.findAllByRole('link', {name: '角色升星設計'}))[0]!.closest('li')!
    expect(diff.textContent).toContain('小芳')
    expect(diff.textContent).toContain('（上傳者乙 收錄）')
    cleanup()
    renderAt('/search?q=8+枚')
    const same = (await screen.findByRole('link', {name: '角色升星設計'})).closest('li')!
    expect(same.textContent).not.toContain('收錄）')
  })

  it('每個文件連結都指向那次分享釘住的版本，而且網址長得和「複製固定連結」一樣', async () => {
    renderAt('/search?q=8+枚')
    await screen.findByRole('link', {name: '角色升星設計'})
    const docLinks = hrefs().filter((h) => h.startsWith('/docs/'))
    expect(docLinks).toEqual(['/docs/hero?v=1'])
  })

  it('點標題打開的是第 1 版，不是最新版', async () => {
    renderAt('/search?q=8+枚')
    fireEvent.click(await screen.findByRole('link', {name: '角色升星設計'}))
    expect((await screen.findByLabelText('文件內容')).textContent).toContain('8 枚碎片')
    expect(screen.getByRole('link', {name: '第 1 版'}).getAttribute('aria-current')).toBe('page')
    expect((screen.getByLabelText('固定連結') as HTMLInputElement).value).toMatch(/\/docs\/hero\?v=1$/)
  })

  it('一份文件有兩次分享時分成兩列，各自帶自己的版本', async () => {
    renderAt('/search?q=升星')
    await screen.findAllByRole('link', {name: '角色升星設計'})
    expect(hrefs().filter((h) => h.startsWith('/docs/'))).toEqual(['/docs/hero?v=2', '/docs/hero?v=1'])
    expect(screen.getByText('這次分享的是第 2 版，目前最新')).toBeTruthy()
    expect(screen.getByText(/有 2 次分享符合，共 1 份文件/)).toBeTruthy()
  })

  it('來源失效與已恢復待確認分開顯示，沒有旗標只有「收錄副本」', async () => {
    renderAt('/search')
    const balance = (await screen.findByRole('link', {name: '平衡數值表'})).closest('li')!
    expect(within(balance).getByText('來源失效')).toBeTruthy()
    expect(within(balance).queryByText('已恢復待確認')).toBeNull()
    expect(within(balance).queryByText('收錄副本')).toBeNull()
    const legacy = screen.getByRole('link', {name: '舊任務表'}).closest('li')!
    expect(within(legacy).getByText('已恢復待確認')).toBeTruthy()
    expect(within(legacy).queryByText('來源失效')).toBeNull()
  })

  it('搜尋條件一句話：誰、在哪、從到；更多篩選才有頻道，網址上有頻道時自動展開', async () => {
    const {router} = renderAt('/search?sharedBy=小明&source=nas')
    expect(((await screen.findByLabelText('誰分享的')) as HTMLInputElement).value).toBe('小明')
    expect(screen.getByRole('combobox', {name: '在哪裡'}).textContent).toContain('NAS')
    expect(screen.queryByLabelText('頻道或資料夾')).toBeNull()
    fireEvent.click(screen.getByRole('button', {name: '更多篩選'}))
    expect(screen.getByLabelText('頻道或資料夾')).toBeTruthy()
    expect(router.state.location.search).toEqual({sharedBy: '小明', source: 'nas'})
    cleanup()
    renderAt('/search?channel=玩法設計')
    expect(((await screen.findByLabelText('頻道或資料夾')) as HTMLInputElement).value).toBe('玩法設計')
  })

  it('不在契約列舉裡的來源會被丟掉，不會變成搜尋條件', async () => {
    const {router} = renderAt('/search?source=chat&foo=1&q=升星')
    await screen.findAllByRole('link', {name: '角色升星設計'}) // 沒有帶 source 的那一份回應
    expect(screen.getByRole('combobox', {name: '在哪裡'}).textContent).toContain('任何地方')
    // 頁面讀到的值（Route.useSearch 用的就是這份）沒有 source=chat，也沒有未知參數
    const seen = Object.entries(router.state.matches.at(-1)?.search ?? {}).filter(([, v]) => v !== undefined)
    expect(Object.fromEntries(seen)).toEqual({q: '升星'})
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
    expect((screen.getByRole('button', {name: '找'}) as HTMLButtonElement).disabled).toBe(true)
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
    const {router} = renderAt('/docs')
    const box = await screen.findByRole('searchbox', {name: /關鍵字/})
    fireEvent.change(box, {target: {value: '8 枚'}})
    pressEnter(box, {isComposing: true, keyCode: 229})
    expect(router.state.location.pathname).toBe('/docs')
    pressEnter(box, {isComposing: false, keyCode: 13})
    await waitFor(() => expect(router.state.location.pathname).toBe('/search'))
    expect(router.state.location.search).toEqual({q: '8 枚'})
  })

  it('Safari：組字結束那次 keydown 的 isComposing 已是 false，但 keyCode 仍是 229，也不送出', async () => {
    const {router} = renderAt('/docs')
    const box = await screen.findByRole('searchbox', {name: /關鍵字/})
    fireEvent.change(box, {target: {value: '8 枚'}})
    pressEnter(box, {isComposing: false, keyCode: 229})
    expect(router.state.location.pathname).toBe('/docs')
  })
})

describe('文件頁', () => {
  it('沒有 v 時開最新版；固定連結帶明確版本；版本用按鈕式的連結切換', async () => {
    renderAt('/docs/hero')
    expect((await screen.findByLabelText('文件內容')).textContent).toContain('12 枚碎片')
    expect(screen.getByRole('link', {name: '第 2 版（最新）'}).getAttribute('aria-current')).toBe('page')
    expect(screen.getByRole('link', {name: '第 1 版'}).getAttribute('aria-current')).toBeNull()
    expect((screen.getByLabelText('固定連結') as HTMLInputElement).value).toMatch(/\/docs\/hero\?v=2$/)
    expect(screen.getByText('固定連結永遠打開第 2 版，之後改版也不會變。')).toBeTruthy()
    expect(hrefs()).toContain('/capture?doc=hero')
  })

  it('說明這一版是誰在哪裡、什麼時候分享的', async () => {
    renderAt('/docs/hero?v=1')
    const ctx = (await screen.findByText(/這一版是/)).closest('div')!
    expect(within(ctx).getByText('小明')).toBeTruthy()
    expect(ctx.textContent).toContain('Discord #玩法設計')
    expect(ctx.textContent).toContain('2026-11-18')
    expect(screen.getByText(/群組 企劃組/)).toBeTruthy()
  })

  it('釘在舊版時提醒這不是最新版，並給看最新版的連結', async () => {
    renderAt('/docs/hero?v=1')
    expect(await screen.findByText(/這不是最新版：之後還有 1 版可以看，最新是第 2 版/)).toBeTruthy()
    expect(screen.getByRole('link', {name: '看最新版'}).getAttribute('href')).toBe('/docs/hero?v=2')
  })

  it('旁邊列出這份文件被分享過的地方，每一筆連到它那一版', async () => {
    renderAt('/docs/hero?v=1')
    const aside = (await screen.findByRole('heading', {name: '這份文件被分享過的地方'})).closest('aside')!
    const docLinks = within(aside)
      .getAllByRole('link')
      .map((a) => a.getAttribute('href') ?? '')
      .filter((h) => h.startsWith('/docs/'))
    expect(docLinks).toEqual(['/docs/hero?v=1', '/docs/hero?v=2'])
    expect(within(aside).getByText(/小芳/)).toBeTruthy()
    expect(within(aside).getByText(/NAS #企劃目錄/)).toBeTruthy()
    // 每一筆都寫由誰收錄（防冒名）：小芳那筆是上傳者乙收的，小明那筆是小明自己。
    expect(within(aside).getAllByText(/^由 .+ 收錄$/).map((e) => e.textContent)).toEqual(['由 小明 收錄', '由 上傳者乙 收錄'])
  })

  describe('改分享者', () => {
    const asUser = (subject: string, admin: boolean) => {
      const api = createFakeApi(0)
      const real = api.me.bind(api)
      api.me = async (s) => ({...(await real(s)), subject, admin})
      return api
    }
    const openForm = async () => {
      fireEvent.click(await screen.findByRole('button', {name: '改分享者（現在是 小芳）'}))
      return screen.getByRole('textbox', {name: '分享者'}) as HTMLInputElement
    }

    it('只有自己收錄的那幾筆有按鈕；管理者每一筆都有；別人的一顆都沒有', async () => {
      const names = () => screen.queryAllByRole('button', {name: /^改分享者/}).map((b) => b.getAttribute('aria-label'))
      renderAt('/docs/hero', asUser('u-bob', false))
      await screen.findByLabelText('文件內容')
      expect(names()).toEqual(['改分享者（現在是 小芳）'])
      cleanup()
      renderAt('/docs/hero', asUser('demo', true))
      await screen.findByLabelText('文件內容')
      expect(names()).toHaveLength(2)
      cleanup()
      renderAt('/docs/hero', asUser('u-carol', false))
      await screen.findByLabelText('文件內容')
      expect(names()).toEqual([])
    })

    it('帶著現在的名字打開；送出的是那一筆與去掉空白的新名字；存好後重新讀文件、焦點回到按鈕', async () => {
      const api = asUser('u-bob', false)
      const page = vi.spyOn(api, 'page')
      renderAt('/docs/hero', api)
      const box = await openForm()
      expect(box.value).toBe('小芳')
      expect(screen.getByText('收錄者仍然是 上傳者乙')).toBeTruthy()
      const save = screen.getByRole('button', {name: '儲存'}) as HTMLButtonElement
      expect(save.disabled).toBe(true) // 沒改就不用存
      fireEvent.change(box, {target: {value: ' 小美 '}})
      const reads = page.mock.calls.length
      fireEvent.click(save)
      await waitFor(() => expect(screen.queryByRole('textbox', {name: '分享者'})).toBeNull())
      expect(api.calls.setSharedBy).toEqual([{id: 'hero', sharing: '2'.repeat(32), sharedBy: '小美'}])
      await waitFor(() => expect(page.mock.calls.length).toBeGreaterThan(reads))
      expect(document.activeElement).toBe(screen.getByRole('button', {name: /^改分享者/}))
    })

    it('留白或超過 200 字存不了；取消就什麼都不送', async () => {
      const api = asUser('u-bob', false)
      renderAt('/docs/hero', api)
      const box = await openForm()
      fireEvent.change(box, {target: {value: '  '}})
      expect(await screen.findByText('請填是誰分享的')).toBeTruthy()
      fireEvent.submit(box.closest('form')!)
      fireEvent.change(box, {target: {value: '字'.repeat(201)}})
      expect(await screen.findByText('分享者最多 200 字')).toBeTruthy()
      fireEvent.submit(box.closest('form')!)
      fireEvent.click(screen.getByRole('button', {name: '取消'}))
      expect(screen.queryByRole('textbox', {name: '分享者'})).toBeNull()
      expect(api.calls.setSharedBy).toEqual([])
    })

    it('別人先改過（404）與其他失敗各說各的，填的字還在', async () => {
      for (const [error, text] of [[new ApiError(404, 'http_404', '找不到，或你沒有權限查看'), '這筆分享剛被改過，請重新整理頁面再改。'], [new ApiError(503, 'http_503', '伺服器正忙，請稍後再試'), '沒有改成：伺服器正忙，請稍後再試']] as const) {
        const api = asUser('u-bob', false)
        api.setSharedBy = () => Promise.reject(error)
        renderAt('/docs/hero', api)
        const box = await openForm()
        fireEvent.change(box, {target: {value: '小美'}})
        fireEvent.click(screen.getByRole('button', {name: '儲存'}))
        expect((await screen.findByRole('alert')).textContent).toBe(text)
        expect(box.value).toBe('小美')
        cleanup()
      }
    })
  })

  it.each(['1)', '01', '1.0', '', 'one'])('版本參數 v=%j 不合法：和「找不到」同一句話，不會默默開最新版', async (v) => {
    renderAt('/docs/hero?v=' + encodeURIComponent(v))
    expect((await screen.findByRole('alert')).textContent).toBe('找不到，或你沒有權限查看')
    expect(screen.queryByLabelText('文件內容')).toBeNull()
    expect(screen.queryByLabelText('固定連結')).toBeNull()
    expect(screen.queryByRole('button', {name: /申請/})).toBeNull()
  })

  it('可開版本有空號 [1, 3]：在第 3 版按兩版並排，比的是第 1 版與第 3 版，不會去要看不到的第 2 版', async () => {
    renderAt('/docs/gap?v=3')
    fireEvent.click(await screen.findByRole('button', {name: '兩版並排'}))
    const early = await screen.findByRole('region', {name: '較早 · 第 1 版'})
    expect(early.textContent).toContain('缺號示範的第一版')
    expect(screen.getByRole('region', {name: '最新 · 第 3 版'}).textContent).toContain('第三版')
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('之後還有幾版只算看得到的：[1, 3] 的第 1 版是「之後還有 1 版」，不是 2 版', async () => {
    renderAt('/docs/gap?v=1')
    expect(await screen.findByText(/之後還有 1 版可以看，最新是第 3 版/)).toBeTruthy()
  })

  it('「已複製」與「兩版並排」跟著文件與版本走：換版本後都回到初始', async () => {
    Object.defineProperty(navigator, 'clipboard', {value: {writeText: vi.fn().mockResolvedValue(undefined)}, configurable: true})
    renderAt('/docs/hero?v=1')
    fireEvent.click(await screen.findByRole('button', {name: '兩版並排'}))
    await screen.findByRole('region', {name: '較早 · 第 1 版'})
    fireEvent.click(screen.getByRole('link', {name: '第 2 版（最新）'}))
    await waitFor(() => expect(screen.getByRole('button', {name: '兩版並排'}).getAttribute('aria-pressed')).toBe('false'))
    fireEvent.click(await screen.findByRole('button', {name: '複製固定連結'}))
    expect(await screen.findByText('已複製')).toBeTruthy()
    fireEvent.click(screen.getByRole('link', {name: '第 1 版'}))
    await screen.findByText(/這不是最新版/)
    expect(screen.queryByText('已複製')).toBeNull()
  })

  it('「← 回搜尋」：有上一頁就走上一頁（條件原樣在）', async () => {
    const {router} = renderAt('/search?q=8+枚')
    fireEvent.click(await screen.findByRole('link', {name: '角色升星設計'}))
    fireEvent.click(await screen.findByRole('link', {name: '← 回搜尋'}))
    await waitFor(() => expect(router.state.location.pathname).toBe('/search'))
    expect(router.state.location.search).toMatchObject({q: '8 枚'})
  })

  it('「← 回搜尋」：沒有上一頁（直接貼網址進來）就帶回最近一次的條件，沒有就是空搜尋', async () => {
    renderAt('/docs/hero?v=1')
    expect((await screen.findByRole('link', {name: '← 回搜尋'})).getAttribute('href')).toBe('/search')
    cleanup()
    rememberSearch({q: '升星', sharedBy: '小明'})
    renderAt('/docs/hero?v=1')
    expect((await screen.findByRole('link', {name: '← 回搜尋'})).getAttribute('href')).toBe('/search?q=%E5%8D%87%E6%98%9F&sharedBy=%E5%B0%8F%E6%98%8E')
  })

  it('沒有固定版本的定位參數不會出現在頁面上', async () => {
    renderAt('/docs/hero?page=3')
    await screen.findByLabelText('文件內容')
    expect(screen.queryByText(/定位：/)).toBeNull()
  })

  it('讀不出表格的試算表退回一格一行的文字，也能下載原檔；來源失效單獨標出，其他狀態不出現', async () => {
    renderAt('/docs/balance?v=1')
    expect(await screen.findByText(/一格一行/)).toBeTruthy()
    expect(screen.getAllByRole('link', {name: '下載原檔'}).length).toBeGreaterThan(0)
    const notes = screen.getByLabelText('文件狀態')
    expect(within(notes).getByText('來源失效')).toBeTruthy()
    expect(within(notes).queryByText('已恢復待確認')).toBeNull()
    expect(within(notes).queryByText('收錄副本')).toBeNull()
  })

  it('已恢復待確認有自己的說明；沒有旗標時只有「收錄副本」', async () => {
    renderAt('/docs/legacy')
    const notes = await screen.findByLabelText('文件狀態')
    expect(within(notes).getByText('已恢復待確認')).toBeTruthy()
    expect(within(notes).queryByText('來源失效')).toBeNull()
    cleanup()
    renderAt('/docs/hero')
    const ok = await screen.findByLabelText('文件狀態')
    expect(within(ok).getByText('收錄副本')).toBeTruthy()
    expect(within(ok).getByRole('link', {name: '開啟原連結'}).getAttribute('href')).toMatch(/^https:/)
  })

  it('兩版並排：左邊是分享當時的那一版，右邊是最新版', async () => {
    renderAt('/docs/hero?v=1')
    fireEvent.click(await screen.findByRole('button', {name: '兩版並排'}))
    const early = await screen.findByRole('region', {name: '較早 · 第 1 版'})
    const latest = screen.getByRole('region', {name: '最新 · 第 2 版'})
    expect(early.textContent).toContain('8 枚碎片')
    expect(latest.textContent).toContain('12 枚碎片')
    expect(screen.getByRole('button', {name: '兩版並排'}).getAttribute('aria-pressed')).toBe('true')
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

  it('文件編號格式不對時不發請求，直接說明；找不到時只有一句話，沒有申請權限的按鈕', async () => {
    renderAt('/docs/' + encodeURIComponent('bad id'))
    expect((await screen.findByRole('alert')).textContent).toContain('格式不對')
    cleanup()
    renderAt('/docs/nope')
    expect((await screen.findByRole('alert')).textContent).toContain('找不到，或你沒有權限查看')
    expect(screen.queryByRole('button', {name: /申請/})).toBeNull()
    expect(screen.queryByRole('link', {name: /申請/})).toBeNull()
  })
})

describe('試算表', () => {
  const grid = () => screen.findByRole('grid')
  const cell = (row: number, col: number) => document.querySelector<HTMLElement>(`[data-row="${row}"][data-col="${col}"]`)!
  const row = () => screen.getByRole('complementary', {name: '整列內容'})
  const findBox = () => screen.getByLabelText<HTMLInputElement>('在這份表裡找')
  const result = () => findBox().parentElement!.querySelector('output')?.textContent

  it('打開就是表格：工作表分頁、格子的底色、少了什麼；不列整份文字', async () => {
    renderAt('/docs/schedule')
    expect((await grid()).getAttribute('aria-label')).toBe('工作表 甘特圖')
    expect(within(screen.getByRole('group', {name: '工作表'})).getAllByRole('button').map((b) => b.textContent)).toEqual(['甘特圖', '內容規劃', '每日紀錄', '圖表', '空的'])
    expect(cell(3, 1).textContent).toBe('第一章劇本')
    expect(cell(3, 3).style.getPropertyValue('--fill')).toBe('#b6d7a8')
    expect(screen.getByText('未顯示 1 張圖片、1 張表的篩選、1 個在這裡打不開的連結，下載原檔可以看到。')).toBeTruthy()
    expect(screen.getByText('小安 在 Discord #排程 分享，2026-12-18')).toBeTruthy()
    expect(screen.queryByText(/一格一行/)).toBeNull()
    fireEvent.click(screen.getByRole('button', {name: '空的'}))
    expect(screen.getByText('這張工作表是空的。')).toBeTruthy()
  })

  it('點一格：旁邊列出整列，包括往下合併的分類；那一格的連結打開就停在同一格', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {value: {writeText}, configurable: true})
    renderAt('/docs/schedule')
    await grid()
    expect(screen.queryByRole('complementary')).toBeNull()
    fireEvent.click(cell(5, 2))
    expect(within(row()).getByRole('heading').textContent).toBe('旁白校對C5')
    expect(row().textContent).toContain('分類劇情')
    expect(row().textContent).toContain('負責阿哲')
    expect(row().textContent).toContain('有底色：3/1')
    fireEvent.click(within(row()).getByRole('button', {name: '複製這一格的連結'}))
    await screen.findByText('已複製')
    const link = new URL(writeText.mock.calls[0]![0])
    expect(Object.fromEntries(link.searchParams)).toEqual({v: '2', sheet: '甘特圖', cell: 'C5'})
    cleanup()
    renderAt(link.pathname + link.search)
    await grid()
    expect(within(row()).getByRole('heading').textContent).toBe('旁白校對C5')
    fireEvent.keyDown(within(row()).getByRole('button', {name: '關閉'}), {key: 'Escape'})
    expect(screen.queryByRole('complementary')).toBeNull()
  })

  it('有連結的格子：表格上有底線，整列內容裡打得開，旁邊寫會到哪個網站', async () => {
    renderAt('/docs/schedule')
    await grid()
    const lined = (row: number, col: number) => cell(row, col).querySelector('span')!.style.textDecoration
    const links = () => within(row()).queryAllByRole('link').map((a) => [a.closest('dd') ? '欄位' : '標題', a.textContent, a.getAttribute('href'), a.getAttribute('target'), a.getAttribute('rel')])
    const out = (where: string, href: string) => [where, '打開連結example.invalid', href, '_blank', 'noreferrer noopener']
    expect([lined(6, 1), lined(6, 2)]).toEqual(['underline', ''])
    fireEvent.click(cell(6, 2)) // 點同一列的別格也看得到
    expect(within(row()).getByRole('heading').textContent).toBe('主角立繪C6')
    expect(links()).toEqual([out('標題', 'https://example.invalid/art/hero#v3')])
    fireEvent.click(cell(4, 1))
    expect(links()).toEqual([out('欄位', 'https://example.invalid/docs/endings')])
    fireEvent.click(cell(1, 0))
    expect(within(row()).getByRole('heading').textContent).toBe('標題列A1')
    expect(links()).toEqual([out('標題', 'https://example.invalid/meetings')])
    fireEvent.click(cell(2, 1))
    expect(links()).toEqual([])
    fireEvent.click(cell(3, 1))
    expect(links()).toEqual([])
    fireEvent.click(screen.getByRole('button', {name: '內容規劃'}))
    expect(lined(4, 4)).toBe('line-through') // 刪除線照舊，不會多出底線
  })

  it('圖片與圖表浮在格子上：點那裡選到底下的格子，旁邊放大，圖表附每個數字', async () => {
    renderAt('/docs/schedule?v=2&sheet=圖表&cell=B12')
    const area = await grid()
    expect(area.querySelectorAll('[class*=drawing] svg[role=img]').length).toBeGreaterThanOrEqual(3)
    expect([...area.querySelectorAll('[class*=floats]')].every((e) => e.getAttribute('aria-hidden') === 'true')).toBe(true)
    expect(screen.getByText(/^這張工作表上有：圖表「每月人數」在 A9 到 E17、.*圖片「港口的草圖」在 K19 到 M25。/)).toBeTruthy()
    expect(within(row()).getByRole('heading').textContent).toBe('每月人數B12')
    expect(within(row()).getByRole('img', {name: '長條圖'})).toBeTruthy()
    expect(within(row()).getAllByRole('row').slice(0, 2).map((r) => r.textContent)).toEqual(['新玩家回流', '一月12040'])
    expect(area.querySelector('[class*=floats] [class*=selected]')).toBeTruthy() // 選取框在圖的上面
    cleanup()
    renderAt('/docs/schedule?v=2&sheet=圖表&cell=L21')
    await grid()
    expect(within(row()).getByRole('heading').textContent).toBe('港口的草圖L21')
    const picture = within(row()).getByRole<HTMLImageElement>('img', {name: '港口的草圖'})
    expect(within(row()).getByRole('link', {name: '打開原圖'}).getAttribute('href')).toBe(picture.src)
    fireEvent.error(picture)
    expect(within(row()).getByText('這張圖片打不開')).toBeTruthy()
  })

  it('停在被圖蓋住又有字的格子：圖讓開，字看得到', async () => {
    const api = createFakeApi(0)
    const book = structuredClone(await api.sheets('schedule', 2))
    book.sheets[1]!.drawings = [{from: {row: 2, col: 0, x: 0, y: 0}, to: {row: 3, col: 1, x: 1, y: 1}, picture: 4}]
    api.sheets = () => Promise.resolve(book)
    const asked: number[] = []
    api.pictureUrl = (_, n, i) => (asked.push(n, i), 'data:,')
    renderAt('/docs/schedule?v=2&sheet=內容規劃&cell=A2', api)
    const faded = (area: HTMLElement) => area.querySelectorAll('[class*=faded]').length
    expect(faded(await grid())).toBeGreaterThan(0)
    expect(within(row()).getByRole('heading').textContent).toBe('第一章A2')
    expect(new Set(asked)).toEqual(new Set([2, 4])) // 這一版的第 4 張
    fireEvent.click(cell(2, 2))
    expect(faded(await grid())).toBe(0)
    expect(within(row()).queryByRole('img')).toBeNull()
  })

  it('從搜尋結果點進來，停在找到的那一格', async () => {
    renderAt('/search?q=配音')
    const link = await screen.findByRole('link', {name: '春季改版排程'})
    expect(Object.fromEntries(new URL(link.getAttribute('href')!, 'http://x').searchParams)).toEqual({v: '2', sheet: '甘特圖', cell: 'B12'})
    fireEvent.click(link)
    await grid()
    expect(within(row()).getByRole('heading').textContent).toBe('配音錄製B12')
  })

  it('連結指的格子這一版沒有：說一聲，照樣看得到表格', async () => {
    renderAt('/docs/schedule?v=1&sheet=圖表&cell=B12')
    expect((await grid()).getAttribute('aria-label')).toBe('工作表 甘特圖')
    expect(screen.getByText('連結指的是工作表「圖表」的 B12，這一版的表格裡沒有這一格。')).toBeTruthy()
    expect(screen.queryByRole('complementary')).toBeNull()
  })

  it('在表裡找：先停在這張工作表，下一個會換到別張，分頁上有各有幾個', async () => {
    renderAt('/docs/schedule')
    await grid()
    fireEvent.change(findBox(), {target: {value: '燈塔'}})
    const tabs = () => within(screen.getByRole('group', {name: '工作表'})).getAllByRole('button').map((b) => (b.getAttribute('aria-pressed') === 'true' ? '*' : '') + b.textContent)
    expect(tabs()).toEqual(['*甘特圖2', '內容規劃2', '每日紀錄', '圖表', '空的'])
    expect(result()).toBe('1/4')
    fireEvent.click(screen.getByRole('button', {name: '下一個'}))
    fireEvent.keyDown(findBox(), {key: 'Enter'})
    expect(tabs()[1]).toBe('*內容規劃2')
    expect(result()).toBe('3/4')
    expect([...document.querySelectorAll('mark')].map((m) => m.textContent)).toEqual(['燈塔', '燈塔'])
    fireEvent.change(findBox(), {target: {value: '找不到的字'}})
    expect(result()).toBe('沒有')
  })

  it('組字中的字不拿去找，選好字才找', async () => {
    renderAt('/docs/schedule')
    await grid()
    fireEvent.input(findBox(), {target: {value: 'ㄉㄥ'}, isComposing: true})
    expect(findBox().value).toBe('ㄉㄥ')
    expect(result()).toBeUndefined()
    fireEvent.input(findBox(), {target: {value: '燈塔'}, isComposing: true})
    fireEvent.compositionEnd(findBox())
    expect(result()).toBe('1/4')
  })

  it('分享紀錄收在按鈕後面；點格子就讓位給整列內容；Escape 收起來，焦點回到按鈕', async () => {
    renderAt('/docs/schedule')
    await grid()
    const open = screen.getByRole('button', {name: '分享紀錄 2'})
    fireEvent.click(open)
    const panel = screen.getByRole('complementary', {name: '文件的分享紀錄'})
    expect(within(panel).getAllByRole('listitem')).toHaveLength(2)
    expect(within(panel).getByText('收錄副本')).toBeTruthy()
    expect(within(panel).getByRole('link', {name: '上傳新版'})).toBeTruthy()
    fireEvent.keyDown(panel, {key: 'Escape'})
    expect(screen.queryByRole('complementary')).toBeNull()
    expect(document.activeElement).toBe(open)
    fireEvent.click(open)
    fireEvent.click(cell(3, 1))
    expect(screen.getAllByRole('complementary')).toHaveLength(1)
    expect(within(row()).getByRole('heading').textContent).toBe('第一章劇本B3')
  })

  it('換版本；舊版提醒有新版', async () => {
    const {router} = renderAt('/docs/schedule?v=1')
    await grid()
    expect(screen.getByText(/這不是最新版/)).toBeTruthy()
    fireEvent.click(screen.getByRole('link', {name: '看最新版'}))
    await waitFor(() => expect(router.state.location.href).toBe('/docs/schedule?v=2'))
    await waitFor(() => expect(screen.getByRole('grid').getAttribute('aria-label')).toBe('工作表 甘特圖'))
  })

  describe('兩版並排', () => {
    const compare = async (url = '/docs/schedule', api = createFakeApi(0)) => {
      const shown = renderAt(url, api)
      await grid()
      fireEvent.click(screen.getByRole('button', {name: /^分享紀錄/}))
      fireEvent.click(screen.getByRole('button', {name: '兩版並排'}))
      return shown
    }
    const old = (sheet: string) => screen.findByRole('grid', {name: `第 1 版的工作表 ${sheet}`})
    const now = (sheet: string) => screen.findByRole('grid', {name: `第 2 版（最新）的工作表 ${sheet}`})
    const item = () => screen.getByRole('complementary', {name: '變更清單'}).querySelector('[aria-current]')?.textContent
    const status = () => screen.getByRole('group', {name: '不同的地方'}).querySelector('output')!.textContent
    const press = (name: string) => fireEvent.click(screen.getByRole('button', {name}))

    it('左右各一張表格，停在第一處；一直按下一個走過每一處、換工作表，最後回到第一處', async () => {
      await compare()
      await old('甘特圖')
      await now('甘特圖')
      expect(screen.getAllByRole('grid').map((g) => g.getAttribute('aria-label')!.slice(0, 5))).toEqual(['第 1 版', '第 2 版'])
      expect(document.activeElement?.textContent).toBe('回到表格')
      const seen = [[status(), item()]]
      for (let i = 0; i < 11; i++) {
        press('下一個')
        seen.push([status(), item()])
      }
      expect(seen).toEqual([
        ['第 1 處，共 11 處', '＋旁白校對多了 1 列，第 5 列'],
        ['第 2 處，共 11 處', '≠場景：港口 · 結束改了，F6 → F7前2027/1/29後2027/2/12'],
        ['第 3 處，共 11 處', '≠場景：港口色塊改了，L6 → L7前1/18 到 1/25後1/18 到 2/8'],
        ['第 4 處，共 11 處', '≠介面圖示 · 說明改了，G7 → G8前共 48 個，已完成 8 個後共 48 個，已完成 20 個'],
        ['第 5 處，共 11 處', '－字型挑選少了 1 列，第 8 列'],
        ['第 6 處，共 11 處', '≠存檔重做 · 狀態改了，D9前進行中後完成'],
        ['第 7 處，共 11 處', '＋獎勵多了 1 欄，D 欄'],
        ['第 8 處，共 11 處', '≠第三章 · 地點改了，B4前燈塔（未定）後燈塔'],
        ['第 9 處，共 11 處', undefined],
        ['第 10 處，共 11 處', expect.stringContaining('…等 100 列多了 100 列，第 1402 到 1501 列')],
        ['第 11 處，共 11 處', undefined],
        ['第 1 處，共 11 處', '＋旁白校對多了 1 列，第 5 列'],
      ])
      press('上一個')
      expect(status()).toBe('第 11 處，共 11 處')
      expect(screen.getByRole('heading', {name: '「圖表」是第 2 版（最新）才有的'})).toBeTruthy()
      expect(screen.getByText('這一版沒有「圖表」這張工作表。')).toBeTruthy()
    })

    it('分頁說出哪張多了、少了、各有幾處；沒有不同的也打得開', async () => {
      await compare()
      await now('甘特圖')
      const tabs = within(screen.getByRole('group', {name: '工作表'})).getAllByRole('button')
      expect(tabs.map((b) => b.textContent)).toEqual(['甘特圖6', '內容規劃2', '舊分工－ 刪掉', '每日紀錄1', '圖表＋ 新增', '空的'])
      fireEvent.click(tabs[2]!)
      await old('舊分工')
      expect(screen.getByText('這一版沒有「舊分工」這張工作表。')).toBeTruthy()
      fireEvent.click(tabs[5]!)
      expect(screen.getByRole('heading', {name: '這張工作表兩版一樣'})).toBeTruthy()
      expect(status()).toBe('共 11 處不同')
      press('下一個')
      expect(status()).toBe('第 1 處，共 11 處')
    })

    it('點格子：改過的跳到那一處，沒改的寫出整段；上一個、下一個從點的地方算起；清單可以收起來', async () => {
      await compare()
      const right = await now('甘特圖')
      const cell = (text: string) => within(right).getByText(text)
      fireEvent.click(cell('共 48 個，已完成 20 個'))
      expect([status(), item()?.slice(0, 5)]).toEqual(['第 4 處，共 11 處', '≠介面圖示'])
      fireEvent.click(cell('主角立繪'))
      expect([status(), item()]).toEqual(['共 11 處不同', undefined])
      expect(screen.getByRole('complementary').querySelector('p')?.textContent).toBe('主角立繪')
      press('下一個')
      expect(status()).toBe('第 2 處，共 11 處')
      fireEvent.click(cell('主角立繪'))
      press('上一個')
      expect(status()).toBe('第 1 處，共 11 處')
      press('清單')
      expect(screen.queryByRole('complementary')).toBeNull()
      expect(screen.getByRole('button', {name: '清單'}).getAttribute('aria-expanded')).toBe('false')
    })

    it('在舊版按，比的一樣是那一版與最新版；回到表格還在原本那一版', async () => {
      const {router} = await compare('/docs/schedule?v=1')
      await old('甘特圖')
      await now('甘特圖')
      press('回到表格')
      expect((await grid()).getAttribute('aria-label')).toBe('工作表 甘特圖')
      expect(router.state.location.href).toBe('/docs/schedule?v=1')
    })

    it('有一版讀不出表格：改比文字；暫時讀不到：可以重試，也回得去', async () => {
      const api = createFakeApi(0)
      const real = api.sheets
      const fail = (error: ApiError) => (api.sheets = (id, n, signal) => (n === 1 ? Promise.reject(error) : real(id, n, signal)))
      fail(new ApiError(404, 'not_found', '找不到'))
      await compare('/docs/schedule', api)
      await waitFor(() => expect(screen.getAllByText(/一格一行/)).toHaveLength(2))
      press('兩版並排')
      await grid()
      cleanup()
      fail(new ApiError(503, 'unavailable', '暫時無法使用'))
      await compare('/docs/schedule', api)
      expect((await screen.findByRole('alert', {}, {timeout: 8000})).textContent).toContain('暫時無法使用')
      expect(screen.getByRole('button', {name: '回到表格'})).toBeTruthy()
      api.sheets = real
      press('重試')
      await old('甘特圖')
    }, 20_000)
  })

  it('表格暫時讀不到：說明並可以重試，不會當成讀不出表格', async () => {
    const api = createFakeApi(0)
    const real = api.sheets
    api.sheets = () => Promise.reject(new ApiError(503, 'unavailable', '暫時無法使用'))
    renderAt('/docs/schedule', api)
    expect((await screen.findByRole('alert', {}, {timeout: 8000})).textContent).toContain('暫時無法使用')
    api.sheets = real
    fireEvent.click(screen.getByRole('button', {name: '重試'}))
    await grid()
  }, 10_000)
})

describe('重新抓取', () => {
  const press = async () => fireEvent.click(await screen.findByRole('button', {name: '重新抓取'}))

  it('抓到新的內容：換到新的那一版，說收成第幾版，焦點留在按鈕；再按一次沒改，留在原頁', async () => {
    vi.useFakeTimers({toFake: ['Date'], now: new Date('2026-12-27T20:30:00Z')}) // 台北 12/28 04:30
    const api = createFakeApi(20)
    const {router} = renderAt('/docs/schedule?v=2&sheet=甘特圖&cell=B12', api)
    await press()
    expect((await screen.findByRole<HTMLButtonElement>('button', {name: '抓取中…'})).disabled).toBe(true)
    expect(await screen.findByText('抓到新的內容，收成第 3 版。')).toBeTruthy()
    expect(router.state.location.href).toBe('/docs/schedule?v=3')
    expect(router.history.length).toBe(1) // 取代目前這一頁，上一頁還是原本的搜尋
    expect(screen.getByRole('button', {name: '分享紀錄 3'})).toBeTruthy()
    expect(document.activeElement).toBe(screen.getByRole('button', {name: '重新抓取'}))
    await press()
    expect(await screen.findByText('內容和第 3 版相同，沒有新增版本。')).toBeTruthy()
    expect(screen.queryByText(/抓到新的內容/)).toBeNull()
    expect(api.calls.refetch).toEqual([{id: 'schedule', sharedOn: '2026-12-28'}, {id: 'schedule', sharedOn: '2026-12-28'}])
    // 剛才看過的第 2 版還在快取裡：回去看時要知道已經有新的一版。
    await act(() => router.navigate({to: '/docs/$id', params: {id: 'schedule'}, search: {v: '2'} as never}))
    expect(await screen.findByText(/這不是最新版/)).toBeTruthy()
  })

  it('抓不到：說明原因，副本還在，可以再按；結果只留在按的那一版', async () => {
    const {router} = renderAt('/docs/gap?v=1')
    await press()
    expect((await screen.findByRole('alert')).textContent).toMatch(/^沒有抓到新的內容，這裡的副本還在。不登入打不開/)
    expect(screen.getByLabelText('文件內容').textContent).toContain('缺號示範的第一版')
    expect(screen.getByRole<HTMLButtonElement>('button', {name: '重新抓取'}).disabled).toBe(false)
    fireEvent.click(screen.getByRole('link', {name: '第 3 版（最新）'}))
    await waitFor(() => expect(router.state.location.href).toBe('/docs/gap?v=3'))
    await screen.findByText(/缺號示範的第三版/)
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('在舊版上按、內容沒改：留在舊版，說和哪一版相同；檔案太大時說只收了文字', async () => {
    const api = createFakeApi(0)
    api.refetch = async () => ({version: 2, created: false, textOnly: true})
    const {router} = renderAt('/docs/schedule?v=1', api)
    await press()
    expect(await screen.findByText('內容和第 2 版相同，沒有新增版本。原檔太大，只收了文字，沒有圖片。')).toBeTruthy()
    expect(router.state.location.href).toBe('/docs/schedule?v=1')
  })

  it('換到別份文件，上一份的結果不會跟過去', async () => {
    const {router} = renderAt('/docs/gap?v=1')
    await press()
    await screen.findByRole('alert')
    await act(() => router.navigate({to: '/docs/$id', params: {id: 'schedule'}, search: {v: '1'} as never})) // 同樣是第 1 版
    await screen.findByRole('grid')
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('伺服器說沒有連結可以抓的，沒有這個按鈕', async () => {
    renderAt('/docs/hero')
    await screen.findByRole('button', {name: '複製固定連結'})
    expect(screen.queryByRole('button', {name: '重新抓取'})).toBeNull()
  })
})

describe('收錄頁', () => {
  it('預設分享日期是本機的今天，不是 UTC 的今天', async () => {
    vi.useFakeTimers({toFake: ['Date'], now: new Date('2026-12-17T20:30:00Z')}) // 台北 12/18 04:30
    renderAt('/capture')
    expect(((await screen.findByLabelText(/分享日期/)) as HTMLInputElement).value).toBe('2026-12-18')
  })

  it('沒填完不會送出，並標出缺哪些', async () => {
    const api = createFakeApi(0)
    renderAt('/capture', api)
    fireEvent.click(await screen.findByRole('button', {name: '上傳檔案'}))
    fireEvent.click(await screen.findByRole('button', {name: '送出收錄'}))
    expect(await screen.findByText('請選一個檔案')).toBeTruthy()
    expect(screen.getByText('請選群組')).toBeTruthy()
    expect(screen.getByText('請選來源')).toBeTruthy()
    expect(api.calls.capture).toHaveLength(0)
  })

  it('沒有自訂文件編號欄位；從文件頁來的才指定既有文件', async () => {
    renderAt('/capture')
    fireEvent.click(await screen.findByRole('button', {name: '上傳檔案'}))
    const form = (await screen.findByRole('button', {name: '送出收錄'})).closest('form')!
    expect(within(form).queryByLabelText(/文件編號/)).toBeNull()
    cleanup()
    renderAt('/capture?doc=hero')
    expect(await screen.findByText(/替「角色升星設計」上傳新版/)).toBeTruthy()
    expect(screen.queryByText(/收錄後成為第/)).toBeNull() // 不預告版本號，以回應為準
  })

  it('填過東西後，按取消或頁首連結離開都要先問；選留下就留在原地，欄位還在', async () => {
    const {router} = renderAt('/capture')
    const channel = (await screen.findByLabelText(/頻道或資料夾/)) as HTMLInputElement
    fireEvent.change(channel, {target: {value: '玩法設計'}})
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    fireEvent.click(screen.getByRole('link', {name: '取消'}))
    await waitFor(() => expect(confirm).toHaveBeenCalledWith(leaveMessage))
    expect(router.state.location.pathname).toBe('/capture')
    expect(channel.value).toBe('玩法設計')
    fireEvent.click(screen.getByRole('link', {name: /知識入口/}))
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(2))
    expect(router.state.location.pathname).toBe('/capture')
    confirm.mockReturnValue(true)
    fireEvent.click(screen.getByRole('link', {name: '取消'}))
    await waitFor(() => expect(router.state.location.pathname).toBe('/docs'))
  })

  it('什麼都沒填就離開，不會問', async () => {
    const {router} = renderAt('/capture')
    const confirm = vi.spyOn(window, 'confirm')
    fireEvent.click(await screen.findByRole('link', {name: '取消'}))
    await waitFor(() => expect(router.state.location.pathname).toBe('/docs'))
    expect(confirm).not.toHaveBeenCalled()
  })

  it('收錄頁的「頻道或資料夾」組字中按 Enter 不會送出表單', async () => {
    const api = createFakeApi(0)
    renderAt('/capture', api)
    const channel = await screen.findByLabelText(/頻道或資料夾/)
    // fireEvent 回傳 false 表示 keydown 被 preventDefault（瀏覽器就不會做隱含送出）
    expect(fireEvent.keyDown(channel, {key: 'Enter', isComposing: true, keyCode: 229})).toBe(false)
    expect(fireEvent.keyDown(channel, {key: 'Enter', isComposing: false, keyCode: 229})).toBe(false)
    expect(fireEvent.keyDown(channel, {key: 'Enter', isComposing: false, keyCode: 13})).toBe(true)
    expect(fireEvent.keyDown(channel, {key: 'Escape', isComposing: true, keyCode: 229})).toBe(false)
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
    renderAt('/capture')
    fireEvent.change(await screen.findByLabelText(/頻道或資料夾/), {target: {value: '玩法設計'}})
    await act(async () => notifyUnauthenticated())
    expect((await screen.findByText(/還有沒送出的內容/)).textContent).toContain('登入已失效')
    expect(nav.navigateTo).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', {name: '前往登入'}))
    expect(nav.navigateTo).toHaveBeenCalledOnce()
  })

  it('401 之後 me 又問成功：「登入已失效」消失，不會留著等下一次導覽把人整頁帶走', async () => {
    const {qc} = renderAt('/capture')
    fireEvent.change(await screen.findByLabelText(/頻道或資料夾/), {target: {value: '玩法設計'}})
    await act(async () => notifyUnauthenticated())
    await screen.findByText(/登入已失效/)
    await act(async () => {
      await qc.invalidateQueries({queryKey: ['me']})
    })
    await waitFor(() => expect(screen.queryByText(/登入已失效/)).toBeNull())
    expect(nav.navigateTo).not.toHaveBeenCalled()
  })

  it('換了身分：已輸入的內容、上一個人的快取都清掉', async () => {
    const api = createFakeApi(0)
    let subject = 'a'
    api.me = async () => ({subject, name: subject, groups: [{id: 'planning', name: '企劃組'}], admin: false, discord: false, tracker: false})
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

describe('品牌標誌', () => {
  const withLogo = (logoUrl: string) => {
    const api = createFakeApi(0)
    api.branding = async () => ({name: '知識入口', homeText: '', logoUrl})
    return api
  }
  it('外部網址不顯示：首頁與頁首都沒有圖片', async () => {
    renderAt('/docs', withLogo('https://cdn.example/logo.png'))
    await screen.findByText('你記得什麼？')
    expect(document.querySelector('img')).toBeNull()
  })
  it('本站路徑才顯示，首頁與頁首都用整理過的值', async () => {
    renderAt('/docs', withLogo('/brand/logo.svg'))
    await waitFor(() => expect(document.querySelectorAll('img[src="/brand/logo.svg"]').length).toBe(2))
  })
})

describe('線上版本', () => {
  it('頁尾寫品牌名稱與版本；假資料模式也有版本值', async () => {
    renderAt('/')
    const line = await screen.findByTestId('build-version')
    expect(line.textContent).toBe('知識入口 dev')
  })
  it('版本讀不到就不顯示，頁面照常可用', async () => {
    const api = createFakeApi(0)
    api.health = async () => {
      throw new Error('down')
    }
    renderAt('/docs', api)
    await screen.findByText('你記得什麼？')
    expect(screen.queryByTestId('build-version')).toBeNull()
  })
})

describe('文件頁的時間字眼', () => {
  it('寫「最後收錄」，不寫「最後確認」：這個時間是最近一次收錄，不是系統去原處檢查', async () => {
    renderAt('/docs/hero')
    expect(await screen.findByText(/最後收錄：/)).toBeTruthy()
    expect(screen.queryByText(/最後確認/)).toBeNull()
  })
})
