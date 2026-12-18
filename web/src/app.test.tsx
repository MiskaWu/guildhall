import {QueryClientProvider} from '@tanstack/react-query'
import {RouterProvider} from '@tanstack/react-router'
import {cleanup, fireEvent, render, screen, waitFor, within} from '@testing-library/react'
import {afterEach, describe, expect, it} from 'vitest'
import {makeQueryClient} from './features/queries.ts'
import {makeTestRouter} from './router.tsx'

afterEach(cleanup)

function renderAt(url: string) {
  const router = makeTestRouter(url)
  render(
    <QueryClientProvider client={makeQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return router
}

describe('主要流程（假資料）', () => {
  it('首頁搜尋 → 找到小明那筆 → 打開第 1 版 → 有固定連結', async () => {
    const router = renderAt('/')
    const box = await screen.findByRole('searchbox', {name: /關鍵字/})
    fireEvent.change(box, {target: {value: '8 枚'}})

    // 組字中的 Enter 被擋下（瀏覽器就不會做隱含送出），路由還留在首頁。
    expect(fireEvent.keyDown(box, {key: 'Enter', isComposing: true, keyCode: 229})).toBe(false)
    expect(router.state.location.pathname).toBe('/')
    // 組字結束後的 Enter 放行，送出表單。
    expect(fireEvent.keyDown(box, {key: 'Enter', isComposing: false, keyCode: 13})).toBe(true)
    fireEvent.submit(box.closest('form')!)

    await waitFor(() => expect(router.state.location.pathname).toBe('/search'))
    const card = await screen.findByRole('heading', {name: '角色升星設計'})
    const item = card.closest('li')!
    expect(within(item).getByText(/分享者：小明/)).toBeTruthy()
    expect(within(item).getByText(/分享日期：2026-11-18/)).toBeTruthy()
    expect(within(item).getByText(/文件作者：企劃甲/)).toBeTruthy()
    expect(within(item).getByText('這次分享的是第 1 版')).toBeTruthy()
    expect(within(item).getByText(/之後有新版（目前最新是第 2 版）/)).toBeTruthy()

    fireEvent.click(within(item).getAllByRole('link', {name: '角色升星設計'}).at(-1)!)
    expect(await screen.findByLabelText('文件內容')).toBeTruthy()
    expect(screen.getByLabelText('文件內容').textContent).toContain('8 枚碎片')
    expect((screen.getByLabelText('固定連結') as HTMLInputElement).value).toMatch(/\/docs\/hero\?v=1$/)
    expect(screen.getByText('固定在第 1 版')).toBeTruthy()
  })

  it('沒有 v 的文件網址顯示最新版，並明講是最新版', async () => {
    renderAt('/docs/hero')
    expect(await screen.findByText('目前最新版（第 2 版）')).toBeTruthy()
    expect((await screen.findByLabelText('文件內容')).textContent).toContain('12 枚碎片')
    expect((screen.getByLabelText('固定連結') as HTMLInputElement).value).toMatch(/\/docs\/hero\?v=2$/)
  })

  it('Office 檔提供下載原檔，來源失效單獨標出', async () => {
    renderAt('/docs/balance?v=1')
    expect(await screen.findByText(/還不能預覽/)).toBeTruthy()
    expect(screen.getAllByRole('link', {name: '下載原檔'}).length).toBeGreaterThan(0)
    const notes = screen.getByLabelText('文件狀態')
    expect(within(notes).getByText('來源已失效')).toBeTruthy()
    expect(within(notes).queryByText('授權已恢復，待重新確認')).toBeNull()
  })

  it('已恢復待確認和來源失效分開顯示', async () => {
    renderAt('/search')
    const legacy = (await screen.findByRole('heading', {name: '舊任務表'})).closest('li')!
    expect(within(legacy).getByText('授權已恢復，待重新確認')).toBeTruthy()
    expect(within(legacy).queryByText('來源已失效')).toBeNull()
  })

  it('文件編號格式不對時不發請求，直接說明', async () => {
    renderAt('/docs/' + encodeURIComponent('bad id'))
    expect((await screen.findByRole('alert')).textContent).toContain('格式不對')
  })

  it('日期區間顛倒時擋住送出並說明', async () => {
    renderAt('/search?from=2026-12-02&to=2026-11-18')
    expect((await screen.findByRole('alert')).textContent).toContain('起始日不能晚於結束日')
    expect((screen.getByRole('button', {name: '搜尋'}) as HTMLButtonElement).disabled).toBe(true)
  })

  it('收錄表單沒填完不會送出，並標出缺哪些', async () => {
    renderAt('/capture')
    fireEvent.click(await screen.findByRole('button', {name: '送出收錄'}))
    expect(await screen.findByText('請選一個檔案')).toBeTruthy()
    expect(screen.getByText('請選來源')).toBeTruthy()
    expect(screen.getByText('請選群組')).toBeTruthy()
  })
})
