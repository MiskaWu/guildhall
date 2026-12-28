// 送出收錄：畫面送出去的內容對不對。Ark 的下拉選單與檔案欄位在 jsdom 裡操作不了（要真瀏覽器），
// 這裡把它們換成原生元件，只看表單送出的資料；這兩個元件本身留給 Playwright。
import {cleanup, fireEvent, screen, waitFor} from '@testing-library/react'
import {afterEach, describe, expect, it, vi} from 'vitest'
import {createFakeApi} from './api/fake.ts'
import {renderAt} from './test-utils.tsx'

vi.mock('./ui/SelectField.tsx', () => ({
  SelectField: (p: {label: string; options: {value: string; label: string}[]; value: string; onChange: (v: string) => void}) => (
    <label>
      {p.label}
      <select aria-label={p.label} value={p.value} onChange={(e) => p.onChange(e.target.value)}>
        <option value="" />
        {p.options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
    </label>
  ),
}))

vi.mock('./ui/FileDrop.tsx', () => ({
  FileDrop: (p: {label: string; onChange: (f: File | null) => void; error?: string | null}) => (
    <label>
      {p.label}
      <input type="file" onChange={(e) => p.onChange(e.target.files?.[0] ?? null)} />
      {p.error ? <span>{p.error}</span> : null}
    </label>
  ),
}))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

async function fill() {
  const upload = await screen.findByRole('heading', {name: '收錄一次分享'}).then(() => screen.queryByRole('button', {name: '上傳檔案'}))
  if (upload) fireEvent.click(upload) // 從文件頁來的只有上傳檔案，沒有這顆
  const form = (await screen.findByRole('button', {name: '送出收錄'})).closest('form')!
  const file = new File(['hello'], 'new.md', {type: 'text/markdown'})
  fireEvent.change(form.querySelector('input[type=file]')!, {target: {files: [file]}})
  fireEvent.change(screen.getByLabelText('誰看得到（群組）'), {target: {value: 'planning'}})
  fireEvent.change(screen.getByLabelText('來源'), {target: {value: 'nas'}})
  fireEvent.change(screen.getByLabelText(/頻道或資料夾/), {target: {value: ' 企劃目錄 '}})
  fireEvent.change(screen.getByLabelText(/分享日期/), {target: {value: '2026-12-18'}})
  return file
}

describe('送出收錄', () => {
  it('網址前後有空白、頻道照習慣加 #：驗證通過，送出的是整理過的值', async () => {
    const api = createFakeApi(0)
    renderAt('/capture', api)
    await fill()
    fireEvent.change(screen.getByLabelText(/原連結/), {target: {value: ' https://example.invalid/post '}})
    fireEvent.change(screen.getByLabelText(/頻道或資料夾/), {target: {value: ' #玩法設計 '}})
    fireEvent.click(screen.getByRole('button', {name: '送出收錄'}))
    await waitFor(() => expect(api.calls.capture).toHaveLength(1))
    expect(api.calls.capture[0]).toMatchObject({url: 'https://example.invalid/post', channel: '玩法設計'})
  })

  it('新文件：不送 doc，空的選填欄位不送，成功後連到釘住的版本', async () => {
    const api = createFakeApi(0)
    renderAt('/capture', api)
    const file = await fill()
    fireEvent.click(screen.getByRole('button', {name: '送出收錄'}))
    await waitFor(() => expect(api.calls.capture).toHaveLength(1))
    const sent = api.calls.capture[0]!
    expect(sent).toEqual({file, group: 'planning', source: 'nas', sharedOn: '2026-12-18', channel: '企劃目錄'})
    expect('doc' in sent).toBe(false)
    expect((await screen.findByText(/已收錄為第 1 版/)).closest('p')!.querySelector('a')!.getAttribute('href')).toBe('/docs/doc-100?v=1')
  })

  it('從文件頁來（?doc=）：指定既有文件，連結指向新版', async () => {
    const api = createFakeApi(0)
    renderAt('/capture?doc=hero', api)
    await fill()
    fireEvent.click(screen.getByRole('button', {name: '送出收錄'}))
    await waitFor(() => expect(api.calls.capture[0]?.doc).toBe('hero'))
    expect((await screen.findByText(/已收錄為第 3 版/)).closest('p')!.querySelector('a')!.getAttribute('href')).toBe('/docs/hero?v=3')
  })

  it('伺服器拒絕時說明原因，內容留著', async () => {
    const api = createFakeApi(0)
    const {ApiError} = await import('./api/index.ts')
    api.capture = () => Promise.reject(new ApiError(413, 'http_413', '檔案太大（上限 8 MiB）'))
    renderAt('/capture', api)
    await fill()
    fireEvent.click(screen.getByRole('button', {name: '送出收錄'}))
    expect((await screen.findByRole('alert')).textContent).toContain('檔案太大')
    expect((screen.getByLabelText(/頻道或資料夾/) as HTMLInputElement).value).toBe(' 企劃目錄 ')
  })
})

describe('貼連結收錄', () => {
  const link = (n: number) => `https://docs.google.com/document/d/${n}/edit`
  const closed = 'https://docs.google.com/document/d/private/edit'
  async function paste(text: string) {
    fireEvent.change(await screen.findByLabelText('連結'), {target: {value: text}})
    fireEvent.change(screen.getByLabelText('誰看得到（群組）'), {target: {value: 'planning'}})
    fireEvent.change(screen.getByLabelText(/分享日期/), {target: {value: '2026-12-18'}})
  }
  const press = () => fireEvent.click(screen.getByRole('button', {name: '收錄這些連結'}))
  const rows = () => screen.getAllByRole('listitem').map((li) => li.textContent)

  it('一個一個送，每個都帶同樣的分享資料；沒選來源記成雲端硬碟', async () => {
    const api = createFakeApi(0)
    renderAt('/capture', api)
    await paste(`規格 ${link(1)}\n機率 ${link(2)}`)
    fireEvent.change(screen.getByLabelText(/^分享者/), {target: {value: ' 小明 '}})
    fireEvent.change(screen.getByLabelText(/頻道或資料夾/), {target: {value: '#規格'}})
    press()
    await screen.findByText('收好 2 個。')
    const same = {group: 'planning', source: 'drive', sharedOn: '2026-12-18', sharedBy: '小明', channel: '規格'}
    expect(api.calls.captureLink).toEqual([{...same, url: link(1)}, {...same, url: link(2)}])
    expect(screen.getAllByRole('link', {name: '新收錄的文件'})[0]!.getAttribute('href')).toBe('/docs/doc-100?v=1')
    // 收好的從輸入框拿掉，分享資料留給下一批；離開時不問。
    expect((screen.getByLabelText('連結') as HTMLTextAreaElement).value).toBe('')
    expect((screen.getByLabelText(/^分享者/) as HTMLInputElement).value).toBe(' 小明 ')
    const confirm = vi.spyOn(window, 'confirm')
    fireEvent.click(screen.getByRole('link', {name: '取消'}))
    await waitFor(() => expect(screen.queryByLabelText('連結')).toBeNull())
    expect(confirm).not.toHaveBeenCalled()
  })

  it('一個失敗不影響其他的；失敗的說原因、留在輸入框，再送只送它', async () => {
    const api = createFakeApi(0)
    renderAt('/capture', api)
    await paste([link(1), closed, 'https://example.com/a', link(2)].join('\n'))
    // 說收好了的那一刻就真的結束了：按鈕能再按，離開也不會被攔。
    const seen: string[] = []
    const watch = new MutationObserver(() => seen.push(`${screen.queryByText(/^收好/) ? '收好了' : '還在收'}，${screen.queryByRole('button', {name: '收錄中…'}) ? '不能按' : '能按'}`))
    watch.observe(document.body, {childList: true, subtree: true, characterData: true})
    press()
    await screen.findByText(/收好 2 個；2 個沒有收成/)
    watch.disconnect()
    expect(seen).toContain('還在收，不能按')
    expect(seen).toContain('收好了，能按')
    expect(seen).not.toContain('收好了，不能按')
    expect(rows()[1]).toContain('不登入打不開')
    expect(rows()[2]).toContain('這種連結還不收')
    expect((screen.getByLabelText('連結') as HTMLTextAreaElement).value).toBe(`${closed}\nhttps://example.com/a`)
    press()
    await waitFor(() => expect(api.calls.captureLink).toHaveLength(6))
    expect(api.calls.captureLink.slice(4).map((c) => c.url)).toEqual([closed, 'https://example.com/a'])
  })

  it('內容沒變、只收了文字，都照實說', async () => {
    const api = createFakeApi(0)
    api.captureLink = async ({url}) => ({doc: 'hero', version: 2, created: url !== link(1), title: url, textOnly: url === link(2)})
    renderAt('/capture', api)
    await paste(`${link(1)} ${link(2)}`)
    press()
    await screen.findByText('收好 2 個。')
    expect(rows()[0]).toContain('內容和第 2 版相同，沒有新增版本')
    expect(rows()[1]).toMatch(/已收錄為第 2 版。原檔太大，只收了文字/)
  })

  it('送到一半登入失效：停下來，還沒收的都留著', async () => {
    const api = createFakeApi(0)
    const {ApiError} = await import('./api/index.ts')
    const sent: string[] = []
    api.captureLink = async ({url}) => {
      sent.push(url)
      if (url === link(2)) throw new ApiError(401, 'unauthenticated', '需要登入')
      return {doc: 'hero', version: 1, created: true, title: '一', textOnly: false}
    }
    renderAt('/capture', api)
    await paste([link(1), link(2), link(3)].join('\n'))
    press()
    await screen.findByText('收好 1 個；2 個還沒送。')
    expect(sent).toEqual([link(1), link(2)])
    expect((screen.getByLabelText('連結') as HTMLTextAreaElement).value).toBe(`${link(2)}\n${link(3)}`)
    expect(await screen.findByText(/登入已失效/)).toBeTruthy()
  })

  it('第一個就遇到登入失效：說都還沒送，不停在「正在收」', async () => {
    const api = createFakeApi(0)
    const {ApiError} = await import('./api/index.ts')
    api.captureLink = () => Promise.reject(new ApiError(401, 'unauthenticated', '需要登入'))
    renderAt('/capture', api)
    await paste(`${link(1)}\n${link(2)}`)
    press()
    await screen.findByText('收好 0 個；2 個還沒送。')
  })

  it('離開這一頁之後，剩下的不再送', async () => {
    const api = createFakeApi(0)
    const sent: string[] = []
    let release = () => {}
    api.captureLink = async ({url}) => {
      sent.push(url)
      await new Promise<void>((r) => (release = r))
      return {doc: 'hero', version: 1, created: true, title: '一', textOnly: false}
    }
    renderAt('/capture', api)
    await paste(`${link(1)}\n${link(2)}`)
    press()
    await screen.findByText('正在收第 1 個，共 2 個。')
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    fireEvent.click(screen.getByRole('link', {name: '取消'}))
    await waitFor(() => expect(screen.queryByRole('button', {name: '收錄中…'})).toBeNull())
    release()
    await new Promise((r) => setTimeout(r, 20))
    expect(sent).toEqual([link(1)])
  })

  it('切換收法，填過的不會不見；從文件頁來的只能上傳檔案', async () => {
    renderAt('/capture')
    await paste(link(1))
    fireEvent.click(screen.getByRole('button', {name: '上傳檔案'}))
    expect((screen.getByLabelText('誰看得到（群組）') as HTMLSelectElement).value).toBe('planning')
    fireEvent.click(screen.getByRole('button', {name: '貼連結'}))
    expect((screen.getByLabelText('連結') as HTMLTextAreaElement).value).toBe(link(1))
    cleanup()
    renderAt('/capture?doc=hero')
    await screen.findByRole('button', {name: '送出收錄'})
    expect(screen.queryByRole('button', {name: '貼連結'})).toBeNull()
  })
})
