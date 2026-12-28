// 工單內頁的邏輯：別人同時改的時候怎麼合、草稿怎麼存、畫面上的句子。
import {describe, expect, it} from 'vitest'
import type {components} from '../../api/tracker/schema.gen.ts'
import {emptyDraft, readDraft, writeDraft, type Draft} from './ticketDraft.ts'
import {differenceSince, fieldsToSend, lockedFields, mustShowFirst, setField, startPending, stillMissing, valuesOf} from './ticketMerge.ts'
import {isOverdue} from './due.ts'
import {categoryFinder, eventSentence, eventTag, filesByEvent, hasWords, isReviewEvent, latestHandoff, mentionsMe, notePrompt, outcomeText, submitText, turnSentence} from './ticketText.ts'

type S = components['schemas']
const amy = {subject: 'amy', name: '甲'}
const ben = {subject: 'ben', name: '乙'}
const doing: S['State'] = {key: 'doing', name: '處理中', category: 'doing'}
const ticket: S['Ticket'] = {
  ...{id: 1, rev: 4, kind: 'task', state: doing, turn: {seat: 'assignee', who: amy, mine: true}, title: '標題', body: '原文', steps: '', actual: '', expected: '', acceptance: ''},
  ...{rank: '', priority: 'normal', project: '', milestone: '', foundVersion: '', fixedVersion: '', due: '2026-12-31', reporter: ben, assignee: amy, reviewer: null},
  ...{created: '2026-12-20T00:00:00Z', updated: '2026-12-20T00:00:00Z', closed: null, sender: null, editable: ['title', 'body', 'due', 'reviewer'], actions: [], files: [], links: [], events: []},
}
const edit = (field: 'title' | 'body' | 'due' | 'reviewer', value: string, p = startPending(ticket)) => setField(p, valuesOf(ticket), field, value)

describe('別人同時改了這張單', () => {
  const later: S['Ticket'] = {...ticket, rev: 5, body: '別人寫的', priority: 'high'}

  it('只送我動過的欄位；別人改的不會被我的舊值蓋回去', () => {
    const p = edit('title', '新標題')
    expect(fieldsToSend(p, later, later.editable)).toEqual({title: '新標題'})
  })

  it('指得出別人改了什麼、哪一欄兩邊都改了', () => {
    const d = differenceSince(ticketBase(), later, edit('body', '我寫的').mine)
    expect(d).toEqual({state: null, fields: [{field: 'body', before: '原文', after: '別人寫的', mine: '我寫的'}, {field: 'priority', before: 'normal', after: 'high'}]})
  })

  it('沒看過就要先看；看過這一版才送；之後又變就再看一次', () => {
    const p = edit('title', '新標題')
    expect(mustShowFirst(p, ticket)).toBe(false)
    expect(mustShowFirst(p, later)).toBe(true)
    expect(mustShowFirst({...p, seen: 5}, later)).toBe(false)
    expect(mustShowFirst({...p, seen: 5}, {...later, rev: 6})).toBe(true)
  })

  it('版本變了但看不出差別（改了又改回來），不用多按一次', () => {
    expect(mustShowFirst(edit('title', '新標題'), {...ticket, rev: 6})).toBe(false)
  })

  it('狀態變了也算差別', () => {
    expect(differenceSince(ticketBase(), {...ticket, rev: 5, state: {...doing, name: '待驗收'}})).toEqual({state: {before: '處理中', after: '待驗收'}, fields: []})
  })

  it('打了字的欄位變成不能改：不送，但說得出是哪一欄', () => {
    const p = edit('title', '新標題', edit('body', '我寫的'))
    expect(fieldsToSend(p, later, ['title'])).toEqual({title: '新標題'})
    expect(lockedFields(p, ['title'])).toEqual(['body'])
  })

  it('改回原樣等於沒改；清掉期限與人員送 null，清掉文字送空字串', () => {
    expect(edit('title', '標題', edit('title', 'x')).mine).toEqual({})
    expect(fieldsToSend(edit('due', ''), ticket, ['due'])).toEqual({due: null})
    expect(fieldsToSend(edit('body', ''), ticket, ['body'])).toEqual({body: ''})
  })

  it('只有空白不算填了', () => {
    const p = {...edit('reviewer', 'ben'), note: ' \n'}
    expect(stillMissing(p, ['reviewer', 'acceptance', 'note'], valuesOf(ticket))).toEqual(['acceptance', 'note'])
  })

  const ticketBase = () => startPending(ticket).base
})

describe('草稿', () => {
  const memory = () => {
    const kept = new Map<string, string>()
    return {kept, open: () => ({getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v), removeItem: (k: string) => void kept.delete(k)})}
  }
  const tags = [{at: 1, length: 2, subject: 'ben'}]
  const draft: Draft = {comment: '請@乙看', tags, act: {...startPending(ticket, '請@乙', tags), key: 'fail', name: '退回'}, edit: edit('title', '新標題')}

  it('存了讀得回來；換一個人或換一張單讀不到', () => {
    const {open} = memory()
    expect(writeDraft(open, 'amy', 1, draft)).toBe(true)
    expect(readDraft(open, 'amy', 1)).toEqual(draft)
    expect(readDraft(open, 'ben', 1)).toEqual(emptyDraft)
    expect(readDraft(open, 'amy', 2)).toEqual(emptyDraft)
  })

  it('清空後不留東西；只打開表單沒打字也不存', () => {
    const {kept, open} = memory()
    writeDraft(open, 'amy', 1, draft)
    writeDraft(open, 'amy', 1, {comment: ' ', act: null, edit: startPending(ticket)})
    expect(kept.size).toBe(0)
  })

  it('讀回來的草稿一律當成還沒看過新的內容', () => {
    const {open} = memory()
    writeDraft(open, 'amy', 1, {...draft, edit: {...draft.edit!, seen: 9}})
    expect(readDraft(open, 'amy', 1).edit?.seen).toBe(4)
  })

  it('不能用的儲存空間：寫回報失敗、讀當成沒有，都不丟錯', () => {
    const broken = () => {
      throw new DOMException('denied', 'SecurityError')
    }
    expect(writeDraft(broken, 'amy', 1, draft)).toBe(false)
    expect(readDraft(broken, 'amy', 1)).toEqual(emptyDraft)
  })

  it.each(['', '{', 'null', '[]', '3', '{"comment":5,"act":{"key":"x"},"edit":{"base":{"rev":"1"}}}'])('壞掉的內容 %s 當成沒有', (raw) => {
    expect(readDraft(() => ({getItem: () => raw, setItem: () => {}, removeItem: () => {}}), 'amy', 1)).toEqual(emptyDraft)
  })
})

describe('畫面上的句子', () => {
  it('輪到誰、要做什麼', () => {
    expect(turnSentence(ticket)).toBe('現在輪到你：繼續處理，做完送驗')
    expect(turnSentence({...ticket, turn: {seat: 'reviewer', who: ben, mine: false}})).toBe('現在輪到乙：驗收')
    expect(turnSentence({...ticket, turn: {seat: 'qa', who: null, mine: false}})).toBe('現在輪到全體 QA：確認這個問題')
    expect(turnSentence({...ticket, turn: null})).toBe('這張單已經結束')
  })

  const event = (id: number, over: Partial<S['Event']>): S['Event'] => ({id, at: '2026-12-22T03:00:00Z', actor: amy, kind: 'file_added', note: 'image.png', action: '', from: '', to: '', changes: [], mentions: [], link: 0, ...over})
  const file = (id: string, added: string): S['File'] => ({id, name: 'image.png', type: 'image/png', size: 1, addedBy: amy, added, removable: true})

  it('歷程', () => {
    expect(eventSentence(event(1, {kind: 'moved', action: '送驗', from: '處理中', to: '待驗收'}))).toBe('按了「送驗」，從「處理中」到「待驗收」')
    expect(eventSentence(event(1, {kind: 'edited', changes: [{field: 'title', before: 'a', after: 'b'}, {field: 'due', before: '', after: '2026-12-31'}]}))).toBe('改了標題、期限')
    expect(eventSentence(event(1, {kind: 'linked', link: 7, note: '別張單'}))).toBe('關聯了工單 #7「別張單」')
    expect(eventSentence(event(1, {kind: 'unlinked', link: 7, note: '別張單'}))).toBe('移除了和工單 #7「別張單」的關聯')
  })

  it('有沒有人寫的話：檔名與別張單的標題不算；提及我只看標註的是誰，不看名字', () => {
    expect((['commented', 'moved', 'edited', 'created', 'file_added', 'file_removed', 'linked', 'unlinked'] as const).filter((kind) => hasWords(event(1, {kind})))).toEqual(['commented', 'moved', 'edited'])
    expect(hasWords(event(1, {kind: 'moved', note: ''}))).toBe(false)
    const said = event(1, {kind: 'commented', note: '@甲 看', mentions: [{at: 0, length: 2, person: {subject: 'other', name: '甲'}}]})
    expect([mentionsMe(said, 'other'), mentionsMe(said, 'amy'), mentionsMe(event(2, {note: '@甲'}), 'amy')]).toEqual([true, false, false])
  })

  const state = (name: string, category: S['Category']): S['State'] => ({key: name, name, category})
  const review = state('待驗收', 'review')
  const returned = state('沒過', 'returned')
  const closed = state('完成', 'closed')
  const moved = (id: number, from: string, to: string, note = '', action = '按鈕') => event(id, {kind: 'moved', from, to, note, action})

  it('等驗收與被退回時，給最近一次換狀態的說明；中間的留言不算，沒寫說明就沒有', () => {
    const events = [moved(1, '處理中', '待驗收', '第一次'), moved(2, '待驗收', '沒過', '還是會黑\n第二關'), event(3, {kind: 'commented', note: '收到'})]
    expect(latestHandoff({state: returned, events})).toEqual({title: '最新退回說明', event: events[1]})
    const again = [...events, moved(4, '沒過', '待驗收', '第二次')]
    expect(latestHandoff({state: review, events: again})).toMatchObject({title: '最新交付說明', event: {id: 4}})
    expect(latestHandoff({state: review, events: [...again, moved(5, '沒過', '待驗收', ' ')]})).toBeNull()
    expect(latestHandoff({state: doing, events: again})).toBeNull()
    expect(latestHandoff({state: closed, events: again})).toBeNull()
  })

  it('按動作的表單照狀態的分類說話，動作叫什麼名字都一樣', () => {
    const move = (from: S['Category'], to: S['State'], name = '隨便') => ({from, action: {name, to}})
    const people = {assignee: '甲', assigneeChanged: false, reviewer: '乙', canPick: true}
    const submit = move('doing', review)
    expect([submitText(submit), notePrompt(submit)]).toEqual(['送出並通知驗收人', '這次完成或修正了什麼？怎麼確認？還有什麼要注意？'])
    expect(outcomeText(submit, people)).toBe('會交給「乙」驗收，負責人仍是「甲」。')
    expect(outcomeText(submit, {...people, assigneeChanged: true})).toBe('會交給「乙」驗收，負責人改成「甲」。')
    expect(outcomeText(submit, {...people, assignee: ''})).toBe('會交給「乙」驗收。')
    expect(outcomeText(submit, {...people, reviewer: ''})).toBe('選好驗收人，送出後會通知對方。')
    expect(outcomeText(submit, {...people, reviewer: '', canPick: false})).toBe('送出後狀態會變成「待驗收」。')

    const back = move('review', returned)
    expect([submitText(back), notePrompt(back)]).toEqual(['送出並退回負責人', '哪裡沒通過？預期應該怎樣？'])
    expect(outcomeText(back, people)).toBe('會退回給負責人「甲」。')
    expect(outcomeText(back, {...people, assignee: ''})).toBe('送出後狀態會變成「沒過」。')

    // 重開也會到「退回」這一類，但不是驗收沒過。
    const reopen = move('closed', returned, '重開')
    expect([submitText(reopen), notePrompt(reopen), outcomeText(reopen, people)]).toEqual(['確認重開', '為什麼要重開？現在是什麼情況？', '送出後狀態會變成「沒過」。'])
    expect([submitText(move('todo', doing, '確認有效')), submitText(move('todo', closed, '不做了')), notePrompt(move('todo', doing))]).toEqual(['確認有效', '確認不做了', undefined])
  })

  it('歷程的標籤與「送驗與驗收」：看狀態的分類；對不到名稱的舊紀錄用動作的名稱', () => {
    const find = categoryFinder([doing, review, returned, closed])
    const tag = (e: S['Event']) => eventTag(e, find)
    expect(tag(moved(1, '處理中', '待驗收'))).toEqual({text: '送驗', category: 'review'})
    expect(tag(moved(1, '待驗收', '沒過'))).toEqual({text: '退回', category: 'returned'})
    expect(tag(moved(1, '待驗收', '完成'))).toEqual({text: '驗收通過', category: 'closed'})
    expect(tag(moved(1, '完成', '沒過', '', '重開'))).toEqual({text: '重開', category: 'returned'})
    expect(tag(moved(1, '以前的名字', '也改掉了', '', '送出去'))).toEqual({text: '送出去', category: undefined})
    expect((['created', 'commented', 'edited', 'file_added', 'file_removed', 'linked', 'unlinked'] as const).map((kind) => tag(event(1, {kind})).text)).toEqual(['開單', '進度回覆', '修改', '附件', '附件', '關聯', '關聯'])

    const all = [event(1, {kind: 'created', to: '處理中'}), moved(2, '處理中', '待驗收'), event(3, {kind: 'commented'}), moved(4, '待驗收', '沒過'), moved(5, '沒過', '處理中'), moved(6, '完成', '沒過')]
    expect(all.filter((e) => isReviewEvent(e, find)).map((e) => e.id)).toEqual([2, 4])
  })

  it('同名的檔案移除了一個：剩下的那個對到自己那一筆，不會掛到被移除的那筆', () => {
    const events = [event(1, {at: '2026-12-22T03:00:00Z'}), event(2, {at: '2026-12-22T04:00:00Z'}), event(3, {at: '2026-12-22T04:00:00Z', actor: ben})]
    const found = filesByEvent(events, [file('second', '2026-12-22T04:00:00Z')])
    expect([...found].map(([id, f]) => [id, f.id])).toEqual([[2, 'second']])
  })

  it('期限當天還沒過期，以台北的日期算', () => {
    expect(isOverdue('2026-12-24', new Date('2026-12-24T15:59:00Z'))).toBe(false)
    expect(isOverdue('2026-12-24', new Date('2026-12-24T16:00:00Z'))).toBe(true)
    expect(isOverdue(null, new Date())).toBe(false)
  })
})
