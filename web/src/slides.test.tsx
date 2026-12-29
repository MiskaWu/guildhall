import {cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {ApiError} from './api/index.ts'
import {createFakeApi} from './api/fake.ts'
import {renderAt} from './test-utils.tsx'
import {openPdf, warmUp, type Pdf} from './viewers/pdf.ts'

// jsdom 不會畫圖、也沒有版面：PDF.js 換成假的，畫出來的樣子在真瀏覽器驗（e2e/fake/slides.spec.ts）。
vi.mock('./viewers/pdf.ts', () => ({openPdf: vi.fn(), warmUp: vi.fn()}))

const close = vi.fn()
const pdfOf = (pages: number, broken = 0): Pdf => ({
  pages,
  ratio: 16 / 9,
  draw: async (page) => {
    if (page === broken) throw new Error('畫不出來')
    const canvas = document.createElement('canvas')
    canvas.dataset.drawn = String(page)
    return canvas
  },
  close,
})

beforeEach(() => {
  vi.mocked(openPdf).mockReset().mockImplementation(async () => pdfOf(8))
  close.mockReset()
  class Seen {
    constructor(readonly tell: (all: {isIntersecting: boolean}[]) => void) {}
    observe() {
      this.tell([{isIntersecting: true}])
    }
    disconnect() {}
  }
  vi.stubGlobal('IntersectionObserver', Seen)
  vi.stubGlobal('ResizeObserver', Seen)
  Object.defineProperty(HTMLElement.prototype, 'clientWidth', {configurable: true, value: 400})
})

afterEach(cleanup)

const stage = () => screen.findByRole('group', {name: '投影片的內容'})
const drawn = () => waitFor(() => expect(document.querySelectorAll('section[data-page] canvas')).toHaveLength(8))
const at = () => screen.getByLabelText('正在看第幾張').textContent
const words = () => screen.getByRole('complementary', {name: '這一張的文字'})
const findBox = () => screen.getByLabelText<HTMLInputElement>('在這份簡報裡找')
const found = () => findBox().parentElement!.querySelector('output')?.textContent
const withApi = (change: Partial<ReturnType<typeof createFakeApi>>) => Object.assign(createFakeApi(0), change)

describe('簡報的文件頁', () => {
  it('畫面還在產生時先列文字，好了就換成畫面：一張一頁、順序對得上，隱藏的標出來', async () => {
    let ready!: (pdf: ArrayBuffer) => void
    const preview = vi.fn(() => new Promise<ArrayBuffer>((ok) => (ready = ok)))
    renderAt('/docs/plan', withApi({preview}))
    expect((await stage()).textContent).toContain('HERO_07 從二星升到三星需要 12 枚碎片')
    expect(screen.getByRole('region', {name: '第 4 張'}).textContent).toContain('這一張沒有字')
    expect(screen.getByText(/正在產生畫面/)).toBeTruthy()
    expect(screen.queryByRole('navigation', {name: '投影片'})).toBeNull()
    expect(at()).toBe('1 / 8')
    await waitFor(() => expect(preview).toHaveBeenCalledWith('plan', 2, expect.anything()))
    expect(warmUp).toHaveBeenCalled() // 等轉檔的時候就先載入畫圖的程式
    let opened!: (pdf: Pdf) => void
    vi.mocked(openPdf).mockImplementation(() => new Promise((ok) => (opened = ok)))
    ready(new ArrayBuffer(1))
    await waitFor(() => expect(openPdf).toHaveBeenCalled())
    expect(screen.getByText(/正在產生畫面/)).toBeTruthy() // PDF 到了、還沒打開：一樣是還在產生
    opened(pdfOf(8))
    await drawn()
    expect([...document.querySelectorAll('section[data-page]')].map((s) => s.querySelector('canvas')!.dataset.drawn)).toEqual(['1', '2', '3', '4', '5', '6', '7', '8'])
    expect(screen.queryByText(/正在產生畫面/)).toBeNull()
    expect((await stage()).textContent).not.toContain('HERO_07')
    expect(screen.getByRole('region', {name: '第 6 張（放映時隱藏）'})).toBeTruthy()
    expect(within(screen.getByRole('navigation', {name: '投影片'})).getAllByRole('button')).toHaveLength(8)
    expect(screen.getByText('小安 在 雲端硬碟 #企劃 分享，2026-12-20')).toBeTruthy()
    expect(close).not.toHaveBeenCalled()
    cleanup()
    expect(close).toHaveBeenCalledTimes(1) // 離開就放掉
  })

  it('翻頁：按鈕到頭尾就停，縮圖點了就到那一張', async () => {
    renderAt('/docs/plan')
    await drawn()
    const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', {name})
    expect(button('上一張').disabled).toBe(true)
    fireEvent.click(button('下一張'))
    expect(at()).toBe('2 / 8')
    const thumbs = within(screen.getByRole('navigation', {name: '投影片'}))
    fireEvent.click(thumbs.getByRole('button', {name: '第 8 張'}))
    expect(at()).toBe('8 / 8')
    expect(thumbs.getByRole('button', {name: '第 8 張'}).getAttribute('aria-current')).toBe('true')
    expect(button('下一張').disabled).toBe(true)
    expect(button('上一張').disabled).toBe(false)
  })

  it('點一張：旁邊是它的文字；那一張的連結打開就停在同一張', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {value: {writeText}, configurable: true})
    renderAt('/docs/plan')
    await drawn()
    expect(screen.queryByRole('complementary')).toBeNull()
    fireEvent.click(screen.getByRole('button', {name: '看第 3 張的文字'}))
    expect(words().textContent).toContain('流程\n進入營地\n選角色\n確認升星')
    expect(at()).toBe('3 / 8')
    fireEvent.click(within(words()).getByRole('button', {name: '複製這一張的連結'}))
    await screen.findByText('已複製')
    const link = new URL(writeText.mock.calls[0]![0])
    expect(link.pathname + link.search).toBe('/docs/plan?v=2&page=3')
    fireEvent.click(screen.getByRole('button', {name: '下一張'})) // 開著翻頁，文字跟著換
    expect(within(words()).getByRole('heading').textContent).toBe('第 4 張')
    expect(words().textContent).toContain('這一張沒有字。')
    fireEvent.keyDown(words(), {key: 'Escape'})
    expect(screen.queryByRole('complementary')).toBeNull()
    cleanup()
    renderAt(link.pathname + link.search)
    await drawn()
    expect(at()).toBe('3 / 8')
  })

  it('從搜尋結果點進來，停在找到的那一張', async () => {
    renderAt('/search?q=里程碑')
    const link = await screen.findByRole('link', {name: '春季改版企劃'})
    expect(link.getAttribute('href')).toBe('/docs/plan?v=2&page=7')
    fireEvent.click(link)
    await drawn()
    expect(at()).toBe('7 / 8')
  })

  it('連結指的那一張這一版沒有：說一聲，從第一張看起', async () => {
    renderAt('/docs/plan?v=1&page=7')
    await stage()
    expect(screen.getByText('連結指的是第 7 張，這一版只有 2 張。')).toBeTruthy()
    expect(at()).toBe('1 / 2')
  })

  it('在簡報裡找：從正在看的這一張往後，到底了回到最前面；文字裡標出來', async () => {
    renderAt('/docs/plan?v=2&page=3')
    await drawn()
    fireEvent.change(findBox(), {target: {value: '升星'}})
    expect([at(), found()]).toEqual(['3 / 8', '2/2'])
    fireEvent.click(screen.getByRole('button', {name: '看第 3 張的文字'}))
    expect(words().querySelector('mark')?.textContent).toBe('升星')
    fireEvent.click(screen.getByRole('button', {name: '下一個'}))
    expect([at(), found()]).toEqual(['2 / 8', '1/2'])
    fireEvent.keyDown(findBox(), {key: 'Enter', shiftKey: true})
    expect([at(), found()]).toEqual(['3 / 8', '2/2'])
    const thumbs = within(screen.getByRole('navigation', {name: '投影片'})).getAllByRole('button')
    expect(thumbs.flatMap((b, i) => ('hit' in b.dataset ? [i + 1] : []))).toEqual([2, 3])
    expect([...document.querySelectorAll<HTMLElement>('section[data-found]')].map((s) => s.dataset.page)).toEqual(['3'])
    fireEvent.change(findBox(), {target: {value: '不存在'}})
    expect(found()).toBe('沒有')
    expect(at()).toBe('3 / 8')
  })

  it('分享紀錄打開時，這一張的文字先讓開；點投影片就收起來', async () => {
    renderAt('/docs/plan')
    await drawn()
    fireEvent.click(screen.getByRole('button', {name: '看第 2 張的文字'}))
    fireEvent.click(screen.getByRole('button', {name: '分享紀錄 2'}))
    expect(screen.getByRole('complementary', {name: '文件的分享紀錄'}).textContent).toContain('米娜')
    expect(screen.queryByRole('complementary', {name: '這一張的文字'})).toBeNull()
    fireEvent.click(screen.getByRole('button', {name: '看第 5 張的文字'}))
    expect(within(words()).getByRole('heading').textContent).toBe('第 5 張')
    expect(screen.queryByRole('complementary', {name: '文件的分享紀錄'})).toBeNull()
  })

  it('管理者在這一頁撤下：文字與畫面都不見；恢復之後回到簡報，畫面重新要一次', async () => {
    const api = createFakeApi(0)
    const preview = vi.spyOn(api, 'preview')
    renderAt('/docs/plan', api)
    await drawn()
    fireEvent.click(screen.getAllByRole('button', {name: '撤下'})[0]!)
    fireEvent.click(screen.getByRole('button', {name: '確定撤下'}))
    await screen.findByRole('heading', {name: '「春季改版企劃」已經撤下'})
    expect(screen.queryByRole('group', {name: '投影片的內容'})).toBeNull()
    expect(close).toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', {name: '恢復'}))
    await drawn()
    expect(preview).toHaveBeenCalledTimes(2)
  })

  it('兩版並排比的是文字', async () => {
    renderAt('/docs/plan')
    await stage()
    fireEvent.click(screen.getByRole('button', {name: '分享紀錄 2'}))
    fireEvent.click(screen.getByRole('button', {name: '兩版並排（比文字）'}))
    expect(await screen.findAllByText('這裡把簡報寫成文字，照放映的順序。')).toHaveLength(2)
    expect(screen.getByRole('region', {name: '最新 · 第 2 版'}).textContent).toContain('[第 7 張]\n里程碑')
  })
})

describe('沒有畫面的簡報：文字都還在，並說明為什麼', () => {
  const noted = async (text: string) => {
    const note = await screen.findByText(new RegExp(text))
    expect((await stage()).textContent).toContain('春季改版企劃')
    expect(screen.queryByRole('navigation', {name: '投影片'})).toBeNull()
    return note
  }

  it('轉不出來', async () => {
    renderAt('/docs/plan?v=1')
    const note = await noted('這份簡報轉不出畫面')
    expect(within(note).queryByRole('button')).toBeNull() // 再試也一樣
    fireEvent.change(findBox(), {target: {value: '營地'}})
    expect(screen.getByRole('region', {name: '第 2 張'}).querySelector('mark')?.textContent).toBe('營地')
  })

  it('這個網站沒有轉檔的服務：不去要畫面', async () => {
    const api = createFakeApi(0)
    const preview = vi.fn()
    renderAt('/docs/plan', Object.assign(api, {preview, slides: async () => ({slides: [{text: '春季改版企劃', hidden: false}], preview: false})}))
    await noted('這裡沒有簡報的畫面')
    expect(preview).not.toHaveBeenCalled()
  })

  it('轉檔的服務沒空：可以再試一次', async () => {
    const busy = new ApiError(503, 'http_503', '伺服器正忙')
    const preview = vi.fn().mockRejectedValueOnce(busy).mockRejectedValueOnce(busy).mockResolvedValue(new ArrayBuffer(1))
    renderAt('/docs/plan', withApi({preview}))
    const note = await waitFor(() => noted('畫面還沒準備好'), {timeout: 5000})
    fireEvent.click(within(note).getByRole('button', {name: '再試一次'}))
    await drawn()
    expect(preview).toHaveBeenCalledTimes(3)
  })

  it('畫面和文字的張數對不上、或 PDF 打不開：寧可不給畫面', async () => {
    vi.mocked(openPdf).mockImplementation(async () => pdfOf(7))
    renderAt('/docs/plan')
    await noted('這份簡報的畫面打不開')
    expect(close).toHaveBeenCalled()
    cleanup()
    vi.mocked(openPdf).mockRejectedValue(new Error('壞掉的 PDF'))
    renderAt('/docs/plan')
    await noted('這份簡報的畫面打不開')
  })

  it('只有一張畫不出來：其他的照常，那一張請人看文字', async () => {
    vi.mocked(openPdf).mockImplementation(async () => pdfOf(8, 5))
    renderAt('/docs/plan')
    await waitFor(() => expect(within(screen.getByRole('region', {name: '第 5 張'})).getByText('這一張畫不出來，點一下看文字')).toBeTruthy())
    expect(document.querySelectorAll('section[data-page] canvas')).toHaveLength(7)
  })

  it('連一張一張的文字都讀不出來：照一般文件顯示整份文字，也能下載', async () => {
    renderAt('/docs/plan', withApi({slides: async () => Promise.reject(new ApiError(404, 'http_404', '找不到'))}))
    expect(await screen.findByText('這裡把簡報寫成文字，照放映的順序。')).toBeTruthy()
    expect(screen.getAllByRole('link', {name: '下載原檔'}).length).toBeGreaterThan(0)
  })
})
