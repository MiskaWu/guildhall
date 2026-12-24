// 工單內頁的邏輯：別人同時改的時候怎麼合、草稿怎麼存、畫面上的句子。
import {describe, expect, it} from 'vitest'
import type {components} from '../../api/tracker/schema.gen.ts'
import {emptyDraft, readDraft, writeDraft, type Draft} from './ticketDraft.ts'
import {differenceSince, fieldsToSend, lockedFields, mustShowFirst, setField, startPending, stillMissing, valuesOf} from './ticketMerge.ts'
import {isOverdue} from './due.ts'
import {eventSentence, filesByEvent, splitLinks, turnSentence} from './ticketText.ts'

type S = components['schemas']
const amy = {subject: 'amy', name: '甲'}
const ben = {subject: 'ben', name: '乙'}
const doing: S['State'] = {key: 'doing', name: '處理中', category: 'doing'}
const ticket: S['Ticket'] = {
  ...{id: 1, rev: 4, kind: 'task', state: doing, turn: {seat: 'assignee', who: amy, mine: true}, title: '標題', body: '原文', steps: '', actual: '', expected: '', acceptance: ''},
  ...{rank: '', priority: 'normal', project: '', milestone: '', foundVersion: '', fixedVersion: '', due: '2026-12-31', reporter: ben, assignee: amy, reviewer: null},
  ...{created: '2026-12-20T00:00:00Z', updated: '2026-12-20T00:00:00Z', closed: null, sender: null, editable: ['title', 'body', 'due', 'reviewer'], actions: [], files: [], events: []},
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
  const draft: Draft = {comment: '打到一半', act: {...startPending(ticket, '原因'), key: 'fail', name: '退回'}, edit: edit('title', '新標題')}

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

  const event = (id: number, over: Partial<S['Event']>): S['Event'] => ({id, at: '2026-12-22T03:00:00Z', actor: amy, kind: 'file_added', note: 'image.png', action: '', from: '', to: '', changes: [], ...over})
  const file = (id: string, added: string): S['File'] => ({id, name: 'image.png', type: 'image/png', size: 1, addedBy: amy, added, removable: true})

  it('歷程', () => {
    expect(eventSentence(event(1, {kind: 'moved', action: '送驗', from: '處理中', to: '待驗收'}))).toBe('按了「送驗」，從「處理中」到「待驗收」')
    expect(eventSentence(event(1, {kind: 'edited', changes: [{field: 'title', before: 'a', after: 'b'}, {field: 'due', before: '', after: '2026-12-31'}]}))).toBe('改了標題、期限')
  })

  it('同名的檔案移除了一個：剩下的那個對到自己那一筆，不會掛到被移除的那筆', () => {
    const events = [event(1, {at: '2026-12-22T03:00:00Z'}), event(2, {at: '2026-12-22T04:00:00Z'}), event(3, {at: '2026-12-22T04:00:00Z', actor: ben})]
    const found = filesByEvent(events, [file('second', '2026-12-22T04:00:00Z')])
    expect([...found].map(([id, f]) => [id, f.id])).toEqual([[2, 'second']])
  })

  it('網址切出來，句尾標點留在外面；危險的協定不變成連結', () => {
    expect(splitLinks('看 https://example.invalid/a?b=1，還有(http://example.invalid/x).')).toEqual([
      {text: '看 ', link: false},
      {text: 'https://example.invalid/a?b=1', link: true},
      {text: '，還有(', link: false},
      {text: 'http://example.invalid/x', link: true},
      {text: ').', link: false},
    ])
    expect(splitLinks('javascript:alert(1)')).toEqual([{text: 'javascript:alert(1)', link: false}])
  })

  it('期限當天還沒過期，以台北的日期算', () => {
    expect(isOverdue('2026-12-24', new Date('2026-12-24T15:59:00Z'))).toBe(false)
    expect(isOverdue('2026-12-24', new Date('2026-12-24T16:00:00Z'))).toBe(true)
    expect(isOverdue(null, new Date())).toBe(false)
  })
})
