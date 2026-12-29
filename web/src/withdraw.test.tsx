// 管理者撤下與恢復：畫面說的和伺服器做的要一致，撤下後這個分頁裡不能再看到內容。
import {onlineManager} from '@tanstack/react-query'
import {act, cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, describe, expect, it, vi} from 'vitest'
import {ApiError} from './api/index.ts'
import {createFakeApi, type FakeApi} from './api/fake.ts'
import {renderAt} from './test-utils.tsx'

vi.mock('./features/navigation.ts', () => ({navigateTo: vi.fn()}))

afterEach(() => {
  cleanup()
  sessionStorage.clear()
  onlineManager.setOnline(true)
  vi.restoreAllMocks()
})

const button = (name: string | RegExp) => screen.getByRole<HTMLButtonElement>('button', {name})
const press = async (name: string) => fireEvent.click(await screen.findByRole('button', {name}))
const question = () => screen.queryByRole('group', {name: /^要撤下/})
const goneTitle = '「角色升星設計」已經撤下'
const lost = new ApiError(0, 'network', '連不上伺服器，請稍後再試')
const refused = new ApiError(403, 'http_403', '沒有權限做這件事')

/** 撤下 hero 並等到說明的畫面。 */
async function withdrawHero() {
  await press('撤下')
  await press('確定撤下')
  await screen.findByRole('heading', {name: goneTitle})
}
const member = () => {
  const api = createFakeApi(0)
  const me = api.me.bind(api)
  api.me = async (s) => ({...(await me(s)), admin: false})
  return api
}
/** 下一次 setAccess 失敗；done 表示伺服器其實做了，只是回應沒回來。 */
function failOnce(api: FakeApi, error: Error, done = false) {
  const real = api.setAccess.bind(api)
  api.setAccess = async (id, allowed) => {
    api.setAccess = real
    if (done) await real(id, allowed)
    throw error
  }
}

describe('撤下的入口', () => {
  it('只有管理者看得到：一般文件與試算表都一樣', async () => {
    renderAt('/docs/hero')
    expect(await screen.findByRole('button', {name: '撤下'})).toBeTruthy()
    cleanup()
    renderAt('/docs/hero', member())
    await screen.findByLabelText('文件內容')
    expect(screen.queryByRole('button', {name: '撤下'})).toBeNull()
    cleanup()
    renderAt('/docs/schedule', member())
    await screen.findByRole('grid')
    fireEvent.click(button(/^分享紀錄/))
    expect(screen.queryByRole('button', {name: '撤下'})).toBeNull()
  })

  it('先問一次：用標題問、寫明後果；取消或 Escape 什麼都不送，焦點回到按鈕', async () => {
    const api = createFakeApi(0)
    renderAt('/docs/hero?v=1', api)
    const open = await screen.findByRole('button', {name: '撤下'})
    for (const leave of [() => fireEvent.click(button('取消')), () => fireEvent.keyDown(button('取消'), {key: 'Escape'})]) {
      fireEvent.click(open)
      expect(within(question()!).getByRole('heading').textContent).toBe('要撤下「角色升星設計」嗎？')
      expect(question()!.textContent).toContain('每一版都會撤下。所有人（包含管理者）都看不到，搜尋也不會出現標題。')
      expect(question()!.textContent).toContain('原檔會保留，之後可以恢復。')
      expect(question()!.textContent).not.toContain('hero')
      expect(document.activeElement).toBe(button('取消')) // 順手按到 Enter 不會撤下
      leave()
      expect(question()).toBeNull()
      expect(document.activeElement).toBe(open)
    }
    expect(api.calls.setAccess).toEqual([])
    expect(screen.getByLabelText('文件內容')).toBeTruthy()
  })

  it('試算表：問的內容在表格上方；點格子不會把問到一半的收掉；撤下後一樣有說明的畫面', async () => {
    const api = createFakeApi(0)
    renderAt('/docs/schedule', api)
    await screen.findByRole('grid')
    fireEvent.click(button(/^分享紀錄/))
    fireEvent.click(within(screen.getByRole('complementary')).getByRole('button', {name: '撤下'}))
    expect(within(question()!).getByRole('heading').textContent).toBe('要撤下「春季改版排程」嗎？')
    fireEvent.click(document.querySelector('[data-row="3"][data-col="1"]')!)
    expect(question()).toBeTruthy()
    await press('確定撤下')
    await screen.findByRole('heading', {name: '「春季改版排程」已經撤下'})
    expect(screen.queryByRole('grid')).toBeNull()
    expect(api.calls.setAccess).toEqual([{id: 'schedule', allowed: false}])
  })
})

describe('撤下之後', () => {
  it('說明的畫面：已經撤下、可以複製編號、可以恢復；內容不在畫面上，也不在快取裡', async () => {
    const api = createFakeApi(0)
    const {router, qc} = renderAt('/search?q=升星', api)
    fireEvent.click((await screen.findAllByRole('link', {name: '角色升星設計'}))[0]!)
    fireEvent.click(await screen.findByRole('link', {name: '第 1 版'}))
    await screen.findByText(/這不是最新版/)
    const tickets = vi.spyOn(api.tracker, 'me')
    await withdrawHero()
    expect(tickets).not.toHaveBeenCalled() // 工單和文件無關，不清也不重讀
    expect(api.calls.setAccess).toEqual([{id: 'hero', allowed: false}])
    expect(document.activeElement).toBe(screen.getByRole('heading', {name: goneTitle}))
    expect(screen.getByLabelText<HTMLInputElement>('文件編號').value).toBe('hero')
    expect(button('複製編號')).toBeTruthy()
    expect(document.body.textContent).not.toContain('枚碎片')
    const cached = JSON.stringify(qc.getQueryCache().findAll({queryKey: ['content']}).map((q) => [q.queryKey, q.state.data]))
    expect(cached).not.toMatch(/升星設計|枚碎片|hero/)
    // 同一份的另一版也是撤下的說明；再往回是搜尋結果，標題一刻都不會出現。
    act(() => router.history.back())
    await waitFor(() => expect(router.state.location.href).toContain('v=2'))
    expect(screen.getByRole('heading', {name: goneTitle})).toBeTruthy()
    const seen: string[] = []
    const watch = new MutationObserver(() => seen.push(document.body.textContent ?? ''))
    watch.observe(document.body, {childList: true, subtree: true, characterData: true})
    act(() => router.history.back())
    await screen.findByText('沒有符合的分享紀錄。')
    act(() => router.history.forward())
    expect((await screen.findByRole('alert')).textContent).toBe('找不到，或你沒有權限查看')
    watch.disconnect()
    expect(seen.length).toBeGreaterThan(0)
    expect(seen.join('\n').split(goneTitle).join('')).not.toMatch(/角色升星設計|枚碎片/)
  })

  it('重新整理或別人打開：和文件不存在一模一樣，管理者也是', async () => {
    const api = createFakeApi(0)
    renderAt('/docs/hero?v=1', api)
    await withdrawHero()
    const mainOf = async (url: string, as: FakeApi) => {
      cleanup()
      renderAt(url, as)
      await screen.findByRole('alert')
      return document.querySelector('main')!.innerHTML
    }
    const me = api.me
    const missing = await mainOf('/docs/not-exist?v=1', api)
    expect(await mainOf('/docs/hero?v=1', api)).toBe(missing)
    api.me = async (s) => ({...(await me(s)), subject: 'u-carol', admin: false})
    expect(await mainOf('/docs/hero?v=1', api)).toBe(missing)
    expect(missing).not.toMatch(/撤下|恢復/)
  })

  it('回應回來時人已經走到搜尋頁：那裡的標題也會消失', async () => {
    const api = createFakeApi(0)
    let answer = () => {}
    const real = api.setAccess.bind(api)
    api.setAccess = async (id, allowed) => {
      await new Promise<void>((r) => (answer = r))
      await real(id, allowed)
    }
    const {router} = renderAt('/search?q=升星', api)
    fireEvent.click((await screen.findAllByRole('link', {name: '角色升星設計'}))[0]!)
    await press('撤下')
    await press('確定撤下')
    expect((await screen.findByRole<HTMLButtonElement>('button', {name: '撤下中…'})).disabled).toBe(true)
    expect(button('取消').disabled).toBe(true)
    act(() => router.history.back())
    await screen.findAllByRole('link', {name: '角色升星設計'})
    await act(async () => answer())
    await screen.findByText('沒有符合的分享紀錄。')
    expect(screen.queryByRole('link', {name: '角色升星設計'})).toBeNull()
  })

  it('恢復：回到文件頁，標「已恢復待確認」，搜尋又找得到', async () => {
    const api = createFakeApi(0)
    const {router} = renderAt('/docs/hero?v=1', api)
    await withdrawHero()
    await press('恢復')
    expect((await screen.findByLabelText('文件內容')).textContent).toContain('8 枚碎片')
    expect(screen.getByText('已恢復待確認')).toBeTruthy()
    expect(router.state.location.href).toBe('/docs/hero?v=1')
    expect(api.calls.setAccess).toEqual([{id: 'hero', allowed: false}, {id: 'hero', allowed: true}])
    expect(question()).toBeNull()
    await act(() => router.navigate({to: '/search', search: {q: '升星'} as never}))
    expect(await screen.findAllByRole('link', {name: '角色升星設計'})).toHaveLength(2)
  })
})

describe('沒有成功', () => {
  const heldBack: [string, Error, RegExp][] = [
    ['權限剛被收回', refused, /^沒有撤下：你現在沒有管理者權限。原本看得到的人都還看得到。$/],
    ['斷線', lost, /^不確定有沒有撤下：連不上伺服器，請稍後再試；重複按不會出錯。$/],
    ['伺服器忙', new ApiError(503, 'http_503', '伺服器正忙，請稍後再試'), /^不確定有沒有撤下：伺服器正忙/],
    ['其他拒絕', new ApiError(404, 'http_404', '找不到，或你沒有權限查看'), /^沒有撤下：找不到，或你沒有權限查看。$/],
  ]
  it.each(heldBack)('撤下時%s：說清楚，留在文件上，可以再按', async (_, error, text) => {
    const api = createFakeApi(0)
    failOnce(api, error)
    const {router} = renderAt('/docs/hero?v=1', api)
    await press('撤下')
    await press('確定撤下')
    expect((await screen.findByRole('alert')).textContent).toMatch(text)
    expect(screen.queryByRole('heading', {name: goneTitle})).toBeNull()
    expect(screen.getByLabelText('文件內容').textContent).toContain('8 枚碎片')
    // 撤下的是整份：換一版看，說明還在。
    act(() => router.history.push('/docs/hero?v=2'))
    await screen.findByText(/12 枚碎片/)
    expect(screen.getByRole('alert').textContent).toMatch(text)
    await press('確定撤下')
    await screen.findByRole('heading', {name: goneTitle})
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('瀏覽器知道自己斷線：馬上說，不會擱著等連上了才自己送出去', async () => {
    const api = createFakeApi(0)
    renderAt('/docs/hero', api)
    await press('撤下')
    api.setAccess = () => Promise.reject(lost)
    act(() => onlineManager.setOnline(false))
    await press('確定撤下')
    expect((await screen.findByRole('alert')).textContent).toMatch(/^不確定有沒有撤下/)
    expect(button('確定撤下').disabled).toBe(false)
  })

  it('取消之後，上一次的失敗不會留到下一次問', async () => {
    const api = createFakeApi(0)
    failOnce(api, refused)
    renderAt('/docs/hero', api)
    await press('撤下')
    await press('確定撤下')
    await screen.findByRole('alert')
    fireEvent.click(button('取消'))
    await press('撤下')
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('其實撤下了、只是回應沒回來：之後讀到 404 就換成說明的畫面，還能恢復', async () => {
    const api = createFakeApi(0)
    failOnce(api, lost, true)
    const {qc} = renderAt('/docs/hero?v=1', api)
    await press('撤下')
    await press('確定撤下')
    await screen.findByText(/^不確定有沒有撤下/)
    await act(() => qc.invalidateQueries({queryKey: ['content']})) // 例如切回分頁時自己重讀
    await screen.findByRole('heading', {name: goneTitle})
    expect(screen.queryByText(/不確定/)).toBeNull()
    await press('恢復')
    expect(await screen.findByLabelText('文件內容')).toBeTruthy()
    expect(question()).toBeNull()
    await press('撤下') // 再問一次時，上一次的「不確定」已經過去了
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('問到一半被別人撤下、或按了被拒絕之後看不到了：都和文件不存在一樣，不說是撤下', async () => {
    for (const tried of [false, true]) {
      const api = createFakeApi(0)
      const {qc} = renderAt('/docs/hero?v=1', api)
      await press('撤下')
      if (tried) {
        failOnce(api, refused)
        await press('確定撤下')
        await screen.findByText(/^沒有撤下/)
      }
      await api.setAccess('hero', false) // 別人做的
      await act(() => qc.invalidateQueries({queryKey: ['content']}))
      expect((await screen.findByText('找不到，或你沒有權限查看')).getAttribute('role')).toBe('alert')
      expect(document.querySelector('main')!.textContent).not.toMatch(/撤下|角色升星設計/)
      cleanup()
    }
  })

  it('別人先撤下了，再按確定：說的是「已經撤下」，不說是誰撤的', async () => {
    const api = createFakeApi(0)
    renderAt('/docs/hero', api)
    await press('撤下')
    await api.setAccess('hero', false)
    await press('確定撤下')
    expect(await screen.findByRole('heading', {name: goneTitle})).toBeTruthy()
  })

  it.each([
    ['權限剛被收回', refused, /^沒有恢復：你現在沒有管理者權限。$/],
    ['斷線', lost, /^不確定有沒有恢復：連不上伺服器，請稍後再試；重複按不會出錯。$/],
  ] as [string, Error, RegExp][])('恢復時%s：說清楚，停在原來的畫面，編號還在', async (_, error, text) => {
    const api = createFakeApi(0)
    renderAt('/docs/hero', api)
    await withdrawHero()
    failOnce(api, error)
    await press('恢復')
    expect((await screen.findByRole('alert')).textContent).toMatch(text)
    expect(screen.getByRole('heading', {name: goneTitle})).toBeTruthy()
    expect(screen.getByLabelText<HTMLInputElement>('文件編號').value).toBe('hero')
    await press('恢復')
    expect(await screen.findByLabelText('文件內容')).toBeTruthy()
  })
})

describe('收錄頁的面板', () => {
  it('照編號撤下後，剛才看過的文件與搜尋結果都不在快取裡；照編號恢復又看得到', async () => {
    const api = createFakeApi(0)
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const {router, qc} = renderAt('/docs/hero?v=1', api)
    await screen.findByLabelText('文件內容')
    await act(() => router.navigate({to: '/capture'}))
    fireEvent.change(await screen.findByLabelText('文件編號'), {target: {value: 'hero'}})
    await press('撤下')
    await screen.findByText('已撤下；所有人（包含管理者）都看不到這份文件了。')
    expect(JSON.stringify(qc.getQueryCache().findAll({queryKey: ['content']}).map((q) => q.state.data))).not.toContain('升星設計')
    failOnce(api, lost)
    await press('恢復授權')
    expect((await screen.findByRole('alert')).textContent).toMatch(/^不確定有沒有恢復/)
    expect(screen.queryByText(/^已撤下/)).toBeNull()
    await press('恢復授權')
    await screen.findByText('已恢復授權；歷史需要重新確認。')
    act(() => router.history.back())
    expect(await screen.findByLabelText('文件內容')).toBeTruthy()
  })
})
