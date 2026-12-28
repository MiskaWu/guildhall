// 打字時標註的位置，與格式按鈕。
import {describe, expect, it} from 'vitest'
import {trackerContract} from './contract.gen.ts'
import {applyFormat, type Format} from './format.ts'
import {asking, canTagMore, findPeople, fromWire, join, nothingSaid, parseTags, retype, splice, tag, toSend, trimmed, type Said} from './said.ts'

const amy = {subject: 'amy', name: '小美'}
/** 用【】標出標註，寫測試時看得懂：'請【@小美】看'。 */
function said(marked: string): Said {
  let text = ''
  const tags = []
  for (const part of marked.split(/(【[^】]*】)/)) {
    if (part.startsWith('【')) tags.push({at: text.length, length: part.length - 2, subject: 'amy'})
    text += part.replace(/^【|】$/g, '')
  }
  return {text, tags}
}
const show = ({text, tags}: Said) => tags.toReversed().reduce((s, x) => `${s.slice(0, x.at)}【${s.slice(x.at, x.at + x.length)}】${s.slice(x.at + x.length)}`, text)
/** 游標寫成 |。 */
const typed = (before: string, after: string) => show(retype(said(before), after.replace('|', ''), after.indexOf('|')))

describe('打字時標註跟著移', () => {
  it.each([
    ['前面加字', '【@小美】看', '請|@小美看', '請【@小美】看'],
    ['後面加字', '【@小美】看', '@小美看一下|', '【@小美】看一下'],
    ['緊接在名字後面打字', '【@小美】', '@小美的單|', '【@小美】的單'],
    ['刪掉名字最後一個字，就變回文字', '【@小美】看', '@小|看', '@小看'],
    ['在名字中間打字，就變回文字', '【@小美】', '@小小|美', '@小小美'],
    ['整段換掉', '請【@小美】看', '好|', '好'],
    ['一樣的兩個，刪掉前面那個', '【@小美】【@小美】', '|@小美', '【@小美】'],
    ['一樣的兩個，在中間插字', '【@小美】【@小美】', '@小美、|@小美', '【@小美】、【@小美】'],
  ])('%s', (_, before, after, want) => expect(typed(before, after)).toBe(want))

  it('一樣的字連在一起，靠游標分辨動的是哪一個', () => {
    // 只有後面那個是標註；刪的是前面那個，標註要留著。
    expect(typed('@小美【@小美】', '|@小美')).toBe('【@小美】')
    expect(typed('@小美【@小美】', '@小美|')).toBe('@小美')
  })

  it('隨便怎麼改，留下來的標註都還是原本的字', () => {
    let seed = 7
    const next = (n: number) => (seed = (seed * 48271) % 2147483647) % n
    for (let i = 0; i < 3000; i++) {
      const now = said('ab【@小美】@小美a【@小美】b@')
      const [at, cut] = [next(now.text.length + 1), next(5)]
      const insert = ['', 'a', '@小美', '\n', '美'][next(5)]!
      const text = now.text.slice(0, at) + insert + now.text.slice(at + cut)
      const got = retype(now, text, next(2) ? at + insert.length : next(text.length + 1))
      expect(got.text).toBe(text)
      for (const x of got.tags) expect(text.slice(x.at, x.at + x.length)).toBe('@小美')
    }
  })

  it('接在一起、去掉前後空白', () => {
    expect(show(join(said('【@小美】一'), said('二【@小美】')))).toBe('【@小美】一\n二【@小美】')
    expect(join(nothingSaid, said('【@小美】'))).toEqual(said('【@小美】'))
    expect(show(trimmed(said(' \n 請【@小美】 \n')))).toBe('請【@小美】')
    expect(trimmed(said(' \n '))).toEqual(nothingSaid)
  })
})

describe('送出與讀回', () => {
  it('位置換成字元數（表情符號算一個），去掉前面的空白；讀回來是同一段', () => {
    const now = said('  👍🏽請【@小美】和【@小美】看 ')
    const sent = toSend(now)
    expect(sent).toEqual({text: '👍🏽請@小美和@小美看', mentions: [{at: 3, length: 3, person: 'amy'}, {at: 7, length: 3, person: 'amy'}]})
    const back = fromWire(sent.text, sent.mentions!.map((m) => ({...m, person: amy})))
    expect(back.map((m) => sent.text.slice(m.at, m.at + m.length))).toEqual(['@小美', '@小美'])
  })

  it('沒有標註就不帶；位置超出文字的不要', () => {
    expect(toSend(said(' 好 '))).toEqual({text: '好'})
    expect(fromWire('@a', [{at: 0, length: 9, person: amy}, {at: 5, length: 2, person: amy}])).toEqual([])
  })

  it('暫存裡壞掉的標註不要', () => {
    const good = {at: 1, length: 2, subject: 'amy'}
    expect(parseTags([good, null, 3, {...good, at: 0}, {...good, at: 1.5}, {...good, subject: 1}, {at: 4, length: 9, subject: 'x'}], 'a@b @c')).toEqual([good])
    expect(parseTags([good, good], 'a@b')).toEqual([good])
    expect(parseTags([{...good, at: 0}], 'a@b')).toEqual([]) // 那裡不是 @
    expect(parseTags('x', 'a')).toEqual([])
  })
})

describe('打 @ 找人', () => {
  it.each([
    ['@', {at: 0, query: ''}],
    ['請@小', {at: 1, query: '小'}],
    ['一行\n@a', {at: 3, query: 'a'}],
    ['me@example', null],
    ['@小美 看', null],
    ['沒有', null],
  ])('%j', (text, want) => expect(asking({text, tags: []}, text.length)).toEqual(want))

  it('已經選好的不再問；從中間看只看游標前面', () => {
    expect(asking(said('【@小美】'), 3)).toBeNull()
    expect(asking({text: '@小美看', tags: []}, 2)).toEqual({at: 0, query: '小'})
  })

  const people = [
    {subject: '1', name: '王小美', account: 'may', active: true},
    {subject: '2', name: '小美', account: 'mei', active: true},
    {subject: '3', name: '小明', account: 'ming', active: false},
  ]
  it('名字與帳號都能找，開頭符合的在前，停用的不列', () => {
    expect(findPeople(people, '小').map((p) => p.subject)).toEqual(['2', '1'])
    expect(findPeople(people, 'ME').map((p) => p.subject)).toEqual(['2'])
    expect(findPeople(people, '').map((p) => p.subject)).toEqual(['1', '2'])
    expect(findPeople(people, '明')).toEqual([])
  })

  it('選了就換成名字、後面空一格，並記住是誰', () => {
    const {said: got, caret} = tag(said('請@小看【@小美】'), {at: 1, query: '小'}, {subject: 'x', name: ' 王  小美\n'})
    expect(got).toEqual({text: '請@王 小美 看@小美', tags: [{at: 1, length: 5, subject: 'x'}, {at: 8, length: 3, subject: 'amy'}]})
    expect(got.text.slice(0, caret)).toBe('請@王 小美 ')
  })

  it('一則的數量有上限', () => {
    const many = (n: number) => said('【@小美】'.repeat(n))
    expect([canTagMore(many(trackerContract.mentionsMax - 1)), canTagMore(many(trackerContract.mentionsMax))]).toEqual([true, false])
  })
})

describe('格式按鈕', () => {
  /** 選取範圍寫成 ‹ ›；結果也是。 */
  const press = (format: Format, marked: string) => {
    const from = marked.indexOf('‹')
    const range = {from, to: marked.indexOf('›') - 1}
    const {said: got, select} = applyFormat(format, said(marked.replace(/[‹›]/g, '')), range)
    return `${got.text.slice(0, select.from)}‹${got.text.slice(select.from, select.to)}›${got.text.slice(select.to)}`
  }
  it.each<[Format, string, string]>([
    ['bold', '先‹存檔 ›再走', '先**‹存檔›** 再走'],
    ['bold', '先**‹存檔›**再走', '先‹存檔›再走'],
    ['bold', '先‹**存檔**›再走', '先‹存檔›再走'],
    ['bold', '‹›', '**‹粗體文字›**'],
    ['bold', '‹一\n\n二›', '**‹一**\n\n**二›**'],
    ['code', '按 ‹Esc›', '按 `‹Esc›`'],
    ['link', '看‹規格›', '看[規格](‹https://›)'],
    ['link', '看‹https://example.invalid›', '看[‹連結文字›](https://example.invalid)'],
    ['link', '看‹›', '看[‹連結文字›](https://)'],
    ['bullets', '一‹›', '- 一‹›'],
    ['bullets', '‹一\n二\n›三', '‹- 一\n- 二\n›三'],
    ['numbers', '‹一\n\n二›', '1. ‹一\n\n2. 二›'],
    ['numbers', '- 一\n- ‹›二', '- 一\n1. ‹›二'],
    ['bullets', '- ‹一›', '‹一›'],
    ['quote', '1. ‹一›', '> 1. ‹一›'],
  ])('%s %j', (format, before, after) => {
    if (format === 'bullets' && before.startsWith('‹')) return expect(press(format, before).replace(/[‹›]/g, '')).toBe(after.replace(/[‹›]/g, ''))
    expect(press(format, before)).toBe(after)
  })

  it('標註不會因為加格式而掉', () => {
    const now = said('請【@小美】看')
    expect(show(applyFormat('bold', now, {from: 1, to: 4}).said)).toBe('請**【@小美】**看')
    expect(show(applyFormat('bullets', now, {from: 0, to: 0}).said)).toBe('- 請【@小美】看')
    expect(show(splice(now, 2, 1, ''))).toBe('請@美看')
  })
})
