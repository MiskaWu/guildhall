// 開單頁在真瀏覽器裡不好造的情況：附件傳失敗、後端拒絕、類型的欄位與必填照後端給的。
import {cleanup, fireEvent, screen, waitFor} from '@testing-library/react'
import {afterEach, describe, expect, it, vi} from 'vitest'
import {createFakeApi} from '../../api/fake.ts'
import {trackerError} from '../../api/tracker/errors.ts'
import {renderAt} from '../../test-utils.tsx'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const title = () => screen.findByRole('textbox', {name: '標題（必填）'})
const submit = () => fireEvent.click(screen.getByRole('button', {name: /^建立/}))
const png = () => new File(['x'], '截圖.png', {type: 'image/png'})
const attach = (file: File) => fireEvent.change(document.querySelector('input[type=file]')!, {target: {files: [file]}})

describe('開單', () => {
  it('附件傳失敗時說單已經開好，重試只傳附件、不再開一張', async () => {
    const api = createFakeApi(0)
    const create = vi.spyOn(api.tracker, 'create')
    const add = vi.spyOn(api.tracker, 'addFile').mockRejectedValueOnce(new Error('上傳斷線'))
    const {router} = renderAt('/tracker/new?kind=bug', api)
    fireEvent.change(await title(), {target: {value: '閃退'}})
    attach(png())
    submit()

    expect(await screen.findByText(/已經開好了。有附件還沒傳上去/)).toBeTruthy()
    expect(screen.getByText('上傳斷線')).toBeTruthy()
    expect(screen.queryByRole('button', {name: /^建立/})).toBeNull()
    expect(router.state.location.pathname).toBe('/tracker/new')

    fireEvent.click(screen.getByRole('button', {name: '重試上傳'}))
    await waitFor(() => expect(router.state.location.pathname).toMatch(/^\/tracker\/\d+$/))
    expect(create).toHaveBeenCalledTimes(1)
    expect(add).toHaveBeenCalledTimes(2)
  })

  it('還有附件沒傳上去時，離開前會問', async () => {
    const api = createFakeApi(0)
    vi.spyOn(api.tracker, 'addFile').mockRejectedValue(new Error('上傳斷線'))
    const ask = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const {router} = renderAt('/tracker/new?kind=task', api)
    fireEvent.change(await title(), {target: {value: '整理'}})
    attach(png())
    submit()
    await screen.findByText('上傳斷線')
    fireEvent.click(screen.getByRole('link', {name: /前往工單/}))
    await waitFor(() => expect(ask).toHaveBeenCalled())
    expect(router.state.location.pathname).toBe('/tracker/new')
  })

  it('必填照後端的 createNeeds；沒填就不送出', async () => {
    const api = createFakeApi(0)
    const flow = api.tracker.flow
    api.tracker.flow = async (signal) => (await flow(signal)).map((k) => ({...k, createNeeds: ['rank' as const]}))
    const create = vi.spyOn(api.tracker, 'create')
    renderAt('/tracker/new?kind=bug', api)
    await title()
    submit()
    expect(await screen.findByText('請填標題')).toBeTruthy()
    expect(screen.getByText('請選等級')).toBeTruthy()
    expect(create).not.toHaveBeenCalled()
    // 說還有幾個；補了一個就少一個，不用再按一次才知道。
    expect(screen.getByText('還有 2 個必填欄位需要確認')).toBeTruthy()
    expect(document.activeElement).toBe(await title())
    fireEvent.change(await title(), {target: {value: '閃退'}})
    expect(screen.getByText('還有 1 個必填欄位需要確認')).toBeTruthy()
    expect(screen.queryByText('請填標題')).toBeNull()
  })

  it('後端說哪個欄位不合規定，就標在那個欄位上，打的字還在', async () => {
    const api = createFakeApi(0)
    vi.spyOn(api.tracker, 'create').mockRejectedValue(trackerError(422, {reason: 'invalid', invalid: ['title']}))
    renderAt('/tracker/new?kind=task', api)
    fireEvent.change(await title(), {target: {value: '整理'}})
    submit()
    expect(await screen.findByText('標題不合規定')).toBeTruthy()
    expect(((await title()) as HTMLInputElement).value).toBe('整理')
  })

  it('錯在收起來的區塊裡：自動打開並把焦點移過去', async () => {
    const api = createFakeApi(0)
    vi.spyOn(api.tracker, 'create').mockRejectedValue(trackerError(422, {reason: 'invalid', invalid: ['milestone']}))
    renderAt('/tracker/new?kind=task', api)
    fireEvent.change(await title(), {target: {value: '整理'}})
    const [extra, more] = document.querySelectorAll<HTMLDetailsElement>('main details')
    expect([extra!.open, more!.open]).toEqual([false, false])
    submit()
    expect(await screen.findByText('版本不合規定')).toBeTruthy()
    expect([extra!.open, more!.open]).toEqual([false, true])
    expect(document.activeElement).toBe(screen.getByRole('textbox', {name: '版本'}))
  })

  it('建立後繼續新增：留在這一頁，內容清掉、專案沿用，寫一樣的也是另一張單', async () => {
    const api = createFakeApi(0)
    const create = vi.spyOn(api.tracker, 'create')
    const ask = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const {router} = renderAt('/tracker/new?kind=task', api)
    const fill = async () => fireEvent.change(await title(), {target: {value: '整理'}})
    await fill()
    fireEvent.change(screen.getByLabelText('專案'), {target: {value: '示範專案'}})
    fireEvent.change(screen.getByLabelText('完成條件'), {target: {value: '都看過'}})
    fireEvent.click(screen.getByRole('checkbox', {name: '建立後繼續新增'}))
    submit()

    const link = await screen.findByRole('link', {name: /^#\d+$/})
    expect(link.closest('[role=status]')!.textContent).toMatch(/^已建立#\d+/)
    expect(router.state.location.pathname).toBe('/tracker/new')
    expect(((await title()) as HTMLInputElement).value).toBe('')
    expect((screen.getByLabelText('完成條件') as HTMLTextAreaElement).value).toBe('')
    expect((screen.getByLabelText('專案') as HTMLInputElement).value).toBe('示範專案')
    expect(document.activeElement).toBe(await title())
    expect(screen.getByRole('button', {name: '工作任務'}).getAttribute('aria-pressed')).toBe('true')

    await fill()
    fireEvent.change(screen.getByLabelText('完成條件'), {target: {value: '都看過'}})
    submit()
    await waitFor(() => expect(create).toHaveBeenCalledTimes(2))
    const [first, second] = create.mock.calls.map(([input]) => input)
    expect(second!.fields).toEqual(first!.fields)
    expect(second!.key).not.toBe(first!.key)

    // 只剩沿用的內容，不算沒送出，離開不問。
    fireEvent.click(await screen.findByRole('link', {name: /^#\d+$/}))
    await waitFor(() => expect(router.state.location.pathname).toMatch(/^\/tracker\/\d+$/))
    expect(ask).not.toHaveBeenCalled()
  })

  it('繼續新增也要等附件：沒傳上去就留在重試的畫面，傳完才寫下一張', async () => {
    const api = createFakeApi(0)
    vi.spyOn(api.tracker, 'addFile').mockRejectedValueOnce(new Error('上傳斷線'))
    const {router} = renderAt('/tracker/new?kind=bug', api)
    fireEvent.change(await title(), {target: {value: '閃退'}})
    attach(png())
    fireEvent.click(screen.getByRole('checkbox', {name: '建立後繼續新增'}))
    submit()
    fireEvent.click(await screen.findByRole('button', {name: '重試上傳'}))
    expect(((await title()) as HTMLInputElement).value).toBe('')
    expect(screen.getByRole('link', {name: /^#\d+$/})).toBeTruthy()
    expect(screen.queryByText('截圖.png')).toBeNull()
    expect(router.state.location.pathname).toBe('/tracker/new')
  })

  it('換類型欄位跟著換，打過的字留著，不屬於這類的不送出', async () => {
    const api = createFakeApi(0)
    const create = vi.spyOn(api.tracker, 'create')
    renderAt('/tracker/new', api)
    fireEvent.click(await screen.findByRole('button', {name: 'Bug'}))
    fireEvent.change(await title(), {target: {value: '單'}})
    fireEvent.change(screen.getByRole('textbox', {name: '重現步驟'}), {target: {value: '步驟'}})
    fireEvent.click(screen.getByRole('button', {name: '工作任務'}))
    expect(screen.queryByRole('textbox', {name: '重現步驟'})).toBeNull()
    submit()
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create.mock.calls[0]![0]).toEqual({kind: 'task', fields: {title: '單'}, key: expect.any(String)})
  })
})
