// 工單文字的格式解讀：該變的變、舊的單不變樣、惡意與壞掉的內容不會執行也不會卡住。
import {describe, expect, it} from 'vitest'
import {parseMarkup, webAddress, type Block, type Inline, type Mark} from './markup.ts'

const amy = {subject: 'amy', name: '甲'}
/** 畫面上看得到的字。沒有用到格式的內容，看起來要和原本一字不差。 */
const words = (list: readonly (Block | Inline)[]): string =>
  list
    .map((x): string => {
      if (x.kind === 'mention') return `@${x.person.name}`
      if (x.kind === 'list') return x.items.map((i) => i.marker + words(i.children)).join('')
      if (x.kind === 'quote' || x.kind === 'bold' || (x.kind === 'text' && 'children' in x)) return words(x.children)
      return (x as {text: string}).text
    })
    .join('')
/** 內容只有一段文字時，直接看裡面。 */
const line = (text: string, marks: Mark[] = []): Inline[] => {
  const [only, ...rest] = parseMarkup(text, marks)
  expect(rest).toEqual([])
  return only?.kind === 'text' ? only.children : []
}
const t = (text: string): Inline => ({kind: 'text', text})
const everyLink = (list: readonly (Block | Inline)[]): string[] =>
  list.flatMap((x) => (x.kind === 'link' ? [x.href] : x.kind === 'list' ? x.items.flatMap((i) => everyLink(i.children)) : 'children' in x ? everyLink(x.children) : []))

describe('認得的格式', () => {
  it('粗體、行內程式碼、連結', () => {
    expect(line('先**存檔**再按 `Esc`，見 [規格](https://example.invalid/a_(b)?x=1)。')).toEqual([
      t('先'),
      {kind: 'bold', children: [t('存檔')]},
      t('再按 '),
      {kind: 'code', text: 'Esc'},
      t('，見 '),
      {kind: 'link', text: '規格', href: 'https://example.invalid/a_(b)?x=1'},
      t('。'),
    ])
  })

  it('直接貼上的網址可以點，句尾標點與外面的粗體記號不算進去', () => {
    expect(line('看 https://example.invalid/a?b=1，還有(http://example.invalid/x).')).toEqual([
      t('看 '),
      {kind: 'link', text: 'https://example.invalid/a?b=1', href: 'https://example.invalid/a?b=1'},
      t('，還有('),
      {kind: 'link', text: 'http://example.invalid/x', href: 'http://example.invalid/x'},
      t(').'),
    ])
    expect(line('**https://example.invalid/x**')).toEqual([{kind: 'bold', children: [{kind: 'link', text: 'https://example.invalid/x', href: 'https://example.invalid/x'}]}])
  })

  it('清單：編號照原本打的字，縮排分層', () => {
    expect(parseMarkup('要做：\n- 甲\n  - 乙\n3. 丙\n4) 丁')).toEqual([
      {kind: 'text', children: [t('要做：\n')]},
      {kind: 'list', ordered: false, items: [{marker: '', level: 0, children: [t('甲\n')]}, {marker: '', level: 1, children: [t('乙\n')]}]},
      {kind: 'list', ordered: true, items: [{marker: '3. ', level: 0, children: [t('丙\n')]}, {marker: '4) ', level: 0, children: [t('丁')]}]},
    ])
  })

  it('引用裡面還可以有清單與粗體；中間空一行的引用接在一起', () => {
    expect(parseMarkup('> 他說\n>\n> 1. **先**看\n好')).toEqual([
      {
        kind: 'quote',
        children: [
          {kind: 'text', children: [t('他說\n\n')]},
          {kind: 'list', ordered: true, items: [{marker: '1. ', level: 0, children: [{kind: 'bold', children: [t('先')]}, t('看\n')]}]},
        ],
      },
      {kind: 'text', children: [t('好')]},
    ])
  })

  it('程式碼裡的記號與網址都照原樣', () => {
    expect(line('`**a** https://example.invalid [x](https://example.invalid)`')).toEqual([{kind: 'code', text: '**a** https://example.invalid [x](https://example.invalid)'}])
  })
})

describe('標註', () => {
  it('只有給了位置的才是標註；一樣的字沒給就是文字；名字用現在的', () => {
    const text = '@舊名 和 @舊名 看'
    expect(line(text, [{at: 6, length: 3, person: amy}])).toEqual([t('@舊名 和 '), {kind: 'mention', person: amy}, t(' 看')])
    expect(line(text)).toEqual([t(text)])
  })

  it('名字裡的記號不解讀；清單、引用、粗體裡的標註位置都對', () => {
    const text = '> 1. **@a**b** 好**\n- @c'
    const got = parseMarkup(text, [{at: 7, length: 7, person: amy}, {at: text.indexOf('@c'), length: 2, person: {subject: 'c', name: '丙'}}])
    expect(got).toEqual([
      {kind: 'quote', children: [{kind: 'list', ordered: true, items: [{marker: '1. ', level: 0, children: [{kind: 'bold', children: [{kind: 'mention', person: amy}, t(' 好')]}, t('\n')]}]}]},
      {kind: 'list', ordered: false, items: [{marker: '', level: 0, children: [{kind: 'mention', person: {subject: 'c', name: '丙'}}]}]},
    ])
  })

  it('位置不對的不理它', () => {
    const text = 'a@b\n@c'
    for (const [at, length] of [[0, 2], [1, 1], [1, 4], [4, 9], [99, 2]] as const) expect(words(parseMarkup(text, [{at, length, person: amy}])), `${at}+${length}`).toBe(text)
    expect(words(parseMarkup('@abcd', [{at: 0, length: 5, person: amy}, {at: 0, length: 3, person: amy}]))).toBe('@甲')
  })
})

describe('舊的單不變樣', () => {
  it.each([
    '第二次進場仍會發生：\n1. 離開房間\n2. 再加入同一個房間\n\n預期第二次進場也看到正確的血量。\n',
    '1. 進入第一關\n3. 編號跳號\n3. 編號重複\n10) 括號',
    '\n\n開頭空行，  中間空白\t和 tab，結尾空行\n\n',
    '1.離開房間\n1.2 版\n2026. 年份不是編號\n#12 和 #標題',
    '2*3*4=24，a_b_c，`沒有結尾，**也沒有，[ ]，[x]，(y)，-5 HP，>_<，->，**** 密碼 ***',
    '<b>粗</b> &amp; <script>alert(1)</script> <img src=x onerror=alert(1)>',
    '+ 5 攻擊\n+ 3 防禦',
  ])('%j', (text) => {
    expect(words(parseMarkup(text))).toBe(text)
  })

  it('HTML 只會是文字，不會變成別的東西', () => {
    const text = '<a href="https://example.invalid" onclick="x()">點我</a>'
    expect(line(text).map((x) => x.kind)).toEqual(['text', 'link', 'text'])
    expect(everyLink(parseMarkup(text))).toEqual(['https://example.invalid'])
  })
})

describe('惡意的內容', () => {
  it.each(['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'data:text/html,<script>1</script>', 'vbscript:x', '//example.invalid', '/tracker/1', 'file:///etc/passwd', 'https:example.invalid', 'java\nscript:alert(1)', 'https://', ' https://example.invalid', 'blob:https://example.invalid/1'])('%j 不是連結', (address) => {
    expect(webAddress(address)).toBeNull()
    expect(everyLink(parseMarkup(`[點我](${address})`)).filter((href) => !/^https:\/\/example\.invalid/.test(href))).toEqual([])
  })

  it('每一個連結都是 http 或 https', () => {
    expect(everyLink(parseMarkup('[a](javascript:alert(1)) [b](HTTPS://example.invalid) [[c](http://example.invalid/1)]\n- [d](data:x)\n> **[e](https://example.invalid/2)**'))).toEqual(['HTTPS://example.invalid', 'http://example.invalid/1', 'https://example.invalid/2'])
  })

  it('引用巢狀到很深：只到三層，剩下的照原樣', () => {
    const deep = '> '.repeat(5000) + '底'
    let [at, depth] = [parseMarkup(deep), 0]
    while (at[0]?.kind === 'quote') [at, depth] = [at[0].children, depth + 1]
    expect(depth).toBe(3)
    expect(words(at)).toBe('> '.repeat(4997) + '底')
  })

  it('清單縮排很深也只到固定的層數', () => {
    const [list] = parseMarkup(' '.repeat(60) + '- 底')
    expect(list).toEqual({kind: 'list', ordered: false, items: [{marker: '', level: 4, children: [t('底')]}]})
  })

  // 契約最長的一欄是 20,000 字。會重頭再找的寫法，下面這些要好幾秒到好幾分鐘；現在都是幾毫秒。
  it('超長一行與沒有收尾的記號都很快', {timeout: 20_000}, () => {
    const n = 20_000
    const fill = (s: string) => s.repeat(Math.ceil(n / s.length)).slice(0, n)
    const slow = ['a', '**a ', '**', '*', '`', '`a', '[', '[a](', '[a](https://x', '[a](https://x(', 'https://', 'https://.', '@', '> ', '- ', '1. ', ' ', '\t', '\n', '\n> ', '\n- **a', '(((', '<b>', '`**[a](https://a.b)'].flatMap((s) => {
      const text = fill(s)
      // 取三次裡最快的：別的測試同時在跑時，偶爾會被卡一下。
      const took = Math.min(
        ...[1, 2, 3].map(() => {
          const from = performance.now()
          parseMarkup(text)
          return performance.now() - from
        }),
      )
      return took > 500 ? [`${JSON.stringify(s)} ${Math.round(took)} ms`] : []
    })
    expect(slow).toEqual([])
  })

  it('沒有收尾的記號就是文字', () => {
    for (const text of ['**沒有收尾', '`沒有收尾', '[沒有收尾](https://example.invalid', '[沒有收尾', '前 ** 後 **', '**\n**']) {
      const got = parseMarkup(text)
      expect(words(got), text).toBe(text)
      expect(JSON.stringify(got), text).not.toMatch(/"bold"|"code"/)
    }
  })
})
