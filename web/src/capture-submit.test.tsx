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

afterEach(cleanup)

async function fill() {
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
