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
const submit = () => fireEvent.click(screen.getByRole('button', {name: '開單'}))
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
    expect(screen.queryByRole('button', {name: '開單'})).toBeNull()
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
