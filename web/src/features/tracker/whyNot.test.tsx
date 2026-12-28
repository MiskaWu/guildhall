// 說明真的出現在畫面上：不能選的人、送驗的人自己要驗收、結束的單、別人同時改了人員、開單沒收到回應。
import {act, cleanup, fireEvent, screen, waitFor, within} from '@testing-library/react'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {createFakeApi} from '../../api/fake.ts'
import {ApiError, type TrackerPerson, type TrackerTicket} from '../../api/index.ts'
import {trackerError} from '../../api/tracker/errors.ts'
import {people, who} from '../../api/tracker/fakeData.ts'
import {tickets} from '../../api/tracker/fakeTicket.ts'
import {createUnsure, fileWhy, peopleWhy} from '../../core/tracker/whyNot.ts'
import {renderAt} from '../../test-utils.tsx'

beforeEach(() => localStorage.clear())
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const button = (name: string) => screen.findByRole('button', {name})
const press = async (name: string) => fireEvent.click(await button(name))
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), {target: {value}})
const turn = () => screen.findByRole('region', {name: '現在輪到誰'})

function open(first: TrackerTicket) {
  const api = createFakeApi(0)
  const server = {now: first}
  api.tracker.ticket = async () => server.now
  return {api, server, ...renderAt(`/tracker/${first.id}`, api)}
}
/** 選單打開之後看得到的選項，不能選的那幾個另外列。 */
async function options(label: string) {
  const box = await screen.findByRole('combobox', {name: label})
  await waitFor(() => {
    if (box.getAttribute('aria-expanded') !== 'true') fireEvent.click(box)
    expect(screen.getAllByRole('option').length).toBeGreaterThan(1)
  })
  const all = screen.getAllByRole('option')
  const text = (o: HTMLElement) => o.firstElementChild?.textContent // 後面是打勾的記號
  return {box, all: all.map(text), disabled: all.filter((o) => o.getAttribute('aria-disabled') === 'true').map(text)}
}

const fixing = tickets[111]!

describe('選驗收人', () => {
  it('不能選的人列在選單裡，寫著為什麼；下面說誰能驗收', async () => {
    // demo 是 PM，替負責人 ben 送驗。
    open({...fixing, assignee: who('ben'), turn: {seat: 'assignee', who: who('ben'), mine: false}})
    await press('送驗')
    const {box, all, disabled} = await options('驗收人')
    expect(all).toContain('示範QA')
    expect(disabled).toEqual(['示範使用者（這次由你送驗，要由別人驗收）'])
    const hint = document.getElementById(box.getAttribute('aria-describedby')!.split(' ').at(-1)!)
    expect(hint?.textContent).toBe('能驗收的角色是 QA、PM、管理者。這次由你送驗，驗收人要選別人。想自己驗收的話，請讓負責人自己按送驗。')
  })

  it('單子上的驗收人就是送驗的我：這一欄算沒選，說明原因，沒選別人送不出去', async () => {
    const {api} = open({...fixing, assignee: who('ben'), reviewer: who('demo'), fixedVersion: 'v1', actions: [{...fixing.actions[0]!, needs: ['reviewer', 'note']}]})
    const sent = vi.spyOn(api.tracker, 'act')
    await press('送驗')
    expect(await screen.findByText(/這次由你送驗，驗收人要選別人/)).toBeTruthy()
    expect(screen.getByRole('combobox', {name: '驗收人'}).textContent).toContain('未指定')
    type('處理說明', '修好了')
    await press('送出並通知驗收人')
    expect(await screen.findByText('請選驗收人')).toBeTruthy()
    expect(sent).not.toHaveBeenCalled()
  })

  it('沒有別人能驗收：說要請管理者做什麼', async () => {
    const {api} = open(fixing)
    api.tracker.people = async () => people.filter((p) => p.subject !== 'amy')
    await press('送驗')
    expect(await screen.findByText(/現在沒有別人能驗收。能驗收的角色是 QA、PM、管理者，請管理者到「人員」頁設定一位。/)).toBeTruthy()
  })

  it('負責人換成驗收人那一位：當場說，不用等送出', async () => {
    const {api} = open({...fixing, reviewer: who('amy')})
    const sent = vi.spyOn(api.tracker, 'edit')
    await press('編輯')
    await options('負責人')
    fireEvent.click(screen.getByRole('option', {name: '示範QA'}))
    expect(await screen.findByText('負責人和驗收人不能是同一個人，請換掉其中一位。')).toBeTruthy()
    type('為什麼改', '換人')
    await press('儲存修改')
    expect(sent).not.toHaveBeenCalled()
  })
})

describe('工單內頁', () => {
  it('沒有按鈕的人看得到為什麼、要找誰；能編輯的人知道哪些欄位現在不能改', async () => {
    open({...tickets[113]!, sender: who('demo'), editable: ['title', 'rank', 'reviewer']})
    expect(within(await turn()).getByText('這次由你送驗，所以要由別人驗收。驗收人不在的話，可以按「編輯」換一位。')).toBeTruthy()
    await press('編輯')
    expect(await screen.findByText('驗收期間不能改負責人和修正版本。要改的話，先請驗收人退回。')).toBeTruthy()
  })

  it('結束的單：不能改、附件不能動，要繼續就重開', async () => {
    open(tickets[114]!)
    expect(within(await turn()).getByText('已經結束的單不能再改，只能回覆。要繼續處理，請按「重開」。')).toBeTruthy()
    expect(within(screen.getByRole('region', {name: '附件'})).getByText(fileWhy.closed)).toBeTruthy()
  })

  it('加附件時單子剛好結束：說原因，畫面跟著更新，那句話還在', async () => {
    const {api, server} = open({...fixing, files: []})
    api.tracker.addFile = async () => {
      server.now = {...tickets[114]!, id: fixing.id, files: []}
      throw new ApiError(403, 'forbidden', fileWhy.closedAdd)
    }
    await turn()
    fireEvent.change(document.querySelector('input[type=file]')!, {target: {files: [new File(['x'], 'a.png', {type: 'image/png'})]}})
    await waitFor(async () => expect(within(await turn()).getByText(/已經結束的單不能再改/)).toBeTruthy())
    expect(screen.getByText(`沒有加上：${fileWhy.closedAdd}`)).toBeTruthy()
  })

  it('iPhone 的影片不送出去，直接說要轉檔', async () => {
    const {api} = open(fixing)
    const sent = vi.spyOn(api.tracker, 'addFile')
    await turn()
    fireEvent.change(document.querySelector('input[type=file]')!, {target: {files: [new File(['x'], 'IMG_1.MOV')]}})
    expect(await screen.findByText(`沒有加上：${fileWhy.mov}`)).toBeTruthy()
    expect(sent).not.toHaveBeenCalled()
  })
})

describe('開單', () => {
  it('沒收到回應：說再按一次不會多開，而且真的是同一個請求；改了內容就不是', async () => {
    const api = createFakeApi(0)
    const create = vi.spyOn(api.tracker, 'create').mockRejectedValue(new ApiError(0, 'network', '連不上伺服器，請稍後再試'))
    renderAt('/tracker/new?kind=task', api)
    fireEvent.change(await screen.findByRole('textbox', {name: '標題（必填）'}), {target: {value: '整理'}})
    await press('建立工作任務')
    expect((await screen.findByRole('alert')).textContent).toBe(createUnsure)
    await press('建立工作任務')
    await waitFor(() => expect(create).toHaveBeenCalledTimes(2))
    await button('建立工作任務')
    type('說明', '補一句')
    await press('建立工作任務')
    await waitFor(() => expect(create).toHaveBeenCalledTimes(3))
    const keys = create.mock.calls.map(([input]) => input.key)
    expect(keys[1]).toBe(keys[0])
    expect(keys[2]).not.toBe(keys[0])
  })

  it('一般成員開 Bug：說為什麼沒有等級與負責人', async () => {
    const api = createFakeApi(0)
    const flow = api.tracker.flow
    api.tracker.flow = async (signal) => (await flow(signal)).map((k) => ({...k, createFields: ['title', 'body'] as const}).valueOf() as typeof k)
    renderAt('/tracker/new?kind=bug', api)
    expect(await screen.findByText('不用填等級、負責人和驗收人：開單後 QA 會先確認，確認時才決定。')).toBeTruthy()
  })
})

describe('人員', () => {
  const row = async (account: string) => within(await screen.findByRole('listitem', {name: account}))

  it('別人剛停用了他：存名稱時說出來，再存一次不會把人改回在職', async () => {
    const api = createFakeApi(0)
    let list: TrackerPerson[] = people
    api.tracker.people = async () => list
    const set = vi.spyOn(api.tracker, 'setPerson').mockImplementationOnce(async () => {
      list = people.map((p) => (p.subject === 'ben' ? {...p, rev: 2, active: false} : p))
      throw trackerError(409, {reason: 'conflict'})
    })
    renderAt('/tracker/people', api)
    const ben = await row('ben')
    fireEvent.change(ben.getByLabelText('顯示名稱'), {target: {value: '小乙'}})
    fireEvent.click(ben.getByRole('button', {name: '儲存'}))
    expect((await ben.findByRole('alert')).textContent).toBe('沒有儲存：有人剛改過人員設定（停用了這個人）。畫面已經是最新的，你改的還在，請看過再存一次。')
    expect(ben.getByText('已停用')).toBeTruthy()
    set.mockImplementationOnce(async (input) => ({...list[2]!, rev: 3, name: input.displayName, active: input.active}))
    await act(async () => fireEvent.click(ben.getByRole('button', {name: '儲存'})))
    expect(set).toHaveBeenLastCalledWith({rev: 2, subject: 'ben', role: 'member', displayName: '小乙', active: false})
  })

  it('說明為什麼不能停用自己、離開的人要怎麼處理', async () => {
    renderAt('/tracker/people', createFakeApi(0))
    const me = await row('demo')
    expect(me.getByText(peopleWhy.self)).toBeTruthy()
    expect(me.queryByRole('button', {name: '停用'})).toBeNull()
    expect(screen.getByText(peopleWhy.leaving)).toBeTruthy()
  })

  it('不是管理者：說可以找誰', async () => {
    const api = createFakeApi(0)
    const me = api.tracker.me
    api.tracker.me = async (signal) => ({...(await me(signal)), canManagePeople: false})
    api.tracker.people = async () => [{...people[1]!, role: 'admin'}]
    renderAt('/tracker/people', api)
    expect(await screen.findByText('只有管理者能設定人員。要改角色、名稱，或停用離開的人，請找：示範QA。')).toBeTruthy()
  })
})
