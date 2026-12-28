// 工單文字的簡單格式：粗體、連結、行內程式碼、清單、引用，加上標註。存的是純文字（規則 26、37），只有顯示時才解讀。
//
// 只產生資料，不產生 HTML；畫面照著組成元件，所以內容裡的 HTML 一定是文字。
// 沒有用到格式的文字，拆開再接回去要和原本一字不差（換行與「1. 2. 3.」都在），舊的單才不會變樣。
// 每一行最多走固定幾趟，不回頭重找；引用最多三層，更深的照原樣當文字：再長、再亂的內容都不會卡住。

/** 標註在文字裡的位置，單位同 JavaScript 字串（UTF-16）。 */
export type Mark = {at: number; length: number; person: {subject: string; name: string}}

export type Inline =
  | {kind: 'text'; text: string}
  | {kind: 'code'; text: string}
  | {kind: 'link'; text: string; href: string}
  | {kind: 'mention'; person: Mark['person']}
  | {kind: 'bold'; children: Inline[]}

export type Item = {/** 編號清單是原本打的字，例如「3. 」；沒有編號的是空的。 */ marker: string; /** 縮排幾層。 */ level: number; children: Inline[]}
export type Block = {kind: 'text'; children: Inline[]} | {kind: 'list'; ordered: boolean; items: Item[]} | {kind: 'quote'; children: Block[]}

const maxQuotes = 3
const maxLevel = 4

/** 一行在原文裡的範圍；end 不含換行，next 是下一行的開頭。 */
type Line = {start: number; end: number; next: number}

export function parseMarkup(text: string, marks: readonly Mark[] = []): Block[] {
  const lines: Line[] = []
  for (let start = 0; start < text.length; ) {
    const at = text.indexOf('\n', start)
    const end = at < 0 ? text.length : at
    lines.push({start, end, next: at < 0 ? end : end + 1})
    start = lines.at(-1)!.next
  }
  return blocks(text, lines, inlineReader(text, usable(text, marks)), 0)
}

/** 位置不對的標註不理它，那段就是一般文字。 */
function usable(text: string, marks: readonly Mark[]): Mark[] {
  let from = 0
  return marks.filter((m) => {
    if (m.at < from || m.length < 2 || text[m.at] !== '@' || m.at + m.length > text.length || text.slice(m.at, m.at + m.length).includes('\n')) return false
    from = m.at + m.length
    return true
  })
}

const ordered = /^([ \t]*)(\d{1,3}[.)][ \t]+)(?=\S)/
const bullet = /^([ \t]*)[-*][ \t]+(?=\S)/
/** 記號只在行首，看前面這麼多字就夠；整行都是空白時才不會每次掃到底。 */
const headLength = 80

function blocks(text: string, lines: readonly Line[], read: (from: number, to: number) => Inline[], depth: number): Block[] {
  const out: Block[] = []
  let quoted: Line[] = []
  const endQuote = () => {
    if (quoted.length) out.push({kind: 'quote', children: blocks(text, quoted, read, depth + 1)})
    quoted = []
  }
  for (const line of lines) {
    const {start, end, next} = line
    const head = text.slice(start, Math.min(end, start + headLength))
    if (depth < maxQuotes && (head.startsWith('> ') || (head === '>' && quoted.length))) {
      quoted.push({...line, start: Math.min(start + 2, end)})
      continue
    }
    endQuote()
    const numbered = ordered.exec(head)
    const item = numbered ?? bullet.exec(head)
    if (item) {
      const indent = item[1]!.replaceAll('\t', '  ').length
      const entry: Item = {marker: numbered?.[2] ?? '', level: Math.min(maxLevel, Math.floor(indent / 2)), children: read(start + item[0].length, next)}
      const last = out.at(-1)
      if (last?.kind === 'list' && last.ordered === !!numbered) last.items.push(entry)
      else out.push({kind: 'list', ordered: !!numbered, items: [entry]})
      continue
    }
    const children = read(start, next)
    const last = out.at(-1)
    if (last?.kind === 'text') append(last.children, children)
    else out.push({kind: 'text', children})
  }
  endQuote()
  return out
}

/** 接在後面，相鄰的文字併成一段。 */
function append(to: Inline[], more: readonly Inline[]) {
  for (const x of more) {
    const last = to.at(-1)
    if (x.kind === 'text' && last?.kind === 'text') to[to.length - 1] = {kind: 'text', text: last.text + x.text}
    else if (x.kind !== 'text' || x.text) to.push(x)
  }
}

/** 讀一行裡的一段。行是照順序讀的，所以標註的指標只往前走。 */
function inlineReader(text: string, marks: readonly Mark[]) {
  let nextMark = 0
  return (from: number, to: number): Inline[] => {
    const atoms: Inline[] = []
    let at = from
    while (nextMark < marks.length && marks[nextMark]!.at < from) nextMark++
    for (; nextMark < marks.length && marks[nextMark]!.at < to; nextMark++) {
      const m = marks[nextMark]!
      append(atoms, codesAndLinks(text.slice(at, m.at)))
      atoms.push({kind: 'mention', person: m.person})
      at = m.at + m.length
    }
    append(atoms, codesAndLinks(text.slice(at, to)))
    return bolds(atoms)
  }
}

/** 行內程式碼先認，裡面的記號與網址都不解讀；接著是 [文字](網址)，剩下的再找直接貼上的網址。 */
function codesAndLinks(s: string): Inline[] {
  const out: Inline[] = []
  let plain = 0
  const flush = (to: number) => append(out, bareLinks(s.slice(plain, to)))
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (c === '`') {
      const end = s.indexOf('`', i + 1)
      if (end < 0) break // 後面不會再有成對的，也就沒有程式碼；連結由下面那一趟處理
      if (end === i + 1) {
        i = end
        continue
      }
      flush(i)
      out.push({kind: 'code', text: s.slice(i + 1, end)})
      plain = end + 1
      i = end
    } else if (c === '[') {
      const found = namedLink(s, i)
      if (!found) continue
      flush(i)
      out.push(found.link)
      plain = found.end
      i = found.end - 1
    }
  }
  // 落單的反引號後面還可能有 [文字](網址)。
  for (let i = s.indexOf('[', plain); i >= 0; i = s.indexOf('[', i + 1)) {
    const found = namedLink(s, i)
    if (!found) continue
    flush(i)
    out.push(found.link)
    plain = found.end
    i = found.end - 1
  }
  flush(s.length)
  return out
}

/** 文字與網址都碰到下一個 [ 就放棄，所以每一段最多被看一次。 */
function namedLink(s: string, open: number): {link: Inline; end: number} | null {
  let i = open + 1
  while (i < s.length && s[i] !== ']' && s[i] !== '[') i++
  const label = s.slice(open + 1, i)
  if (s[i] !== ']' || s[i + 1] !== '(' || !label.trim()) return null
  const from = i + 2
  let depth = 0
  for (i = from; i < s.length && !/[\s<>"[]/.test(s[i]!); i++) {
    if (s[i] === '(') depth++
    else if (s[i] === ')' && depth-- === 0) {
      const href = webAddress(s.slice(from, i))
      return href === null ? null : {link: {kind: 'link', text: label, href}, end: i + 1}
    }
  }
  return null
}

/** 只收 http 與 https；其他的（javascript:、data:、站內路徑）一律不是連結。 */
export function webAddress(raw: string): string | null {
  if (!/^https?:\/\//i.test(raw)) return null
  try {
    const {protocol} = new URL(raw)
    return protocol === 'http:' || protocol === 'https:' ? raw : null
  } catch {
    return null
  }
}

/** 直接貼上的網址也能點。句尾的標點、包在外面的粗體記號不算進網址。 */
function bareLinks(s: string): Inline[] {
  return s.split(/(https?:\/\/[^\s<>"'，。、；：！？）」』】]*[^\s<>"'，。、；：！？）」』】.,;:!?)\]])/).flatMap((part, i): Inline[] => {
    if (i % 2 === 0) return part ? [{kind: 'text', text: part}] : []
    const cut = part.indexOf('**')
    const address = cut < 0 ? part : part.slice(0, cut)
    const rest = cut < 0 ? '' : part.slice(cut)
    if (webAddress(address) === null) return [{kind: 'text', text: part}]
    return [{kind: 'link', text: address, href: address}, ...(rest ? [{kind: 'text' as const, text: rest}] : [])]
  })
}

/** 剛好兩個星號才是粗體的記號；開頭的後面、結尾的前面不能是空白。沒有成對的就是文字。 */
function bolds(atoms: readonly Inline[]): Inline[] {
  // 先把文字切在記號上，記號自己一段。
  const parts = atoms.flatMap((a): (Inline | '**')[] => (a.kind === 'text' ? a.text.split(/(\*+)/).flatMap((t): (Inline | '**')[] => (t === '**' ? ['**'] : t ? [{kind: 'text', text: t}] : [])) : [a]))
  const spaced = (p: Inline | '**' | undefined, side: 'before' | 'after') => p === undefined || p === '**' || (p.kind === 'text' && (side === 'after' ? /^\s/ : /\s$/).test(p.text))
  const out: Inline[] = []
  /** 還沒等到結尾的粗體。 */
  let open: Inline[] | null = null
  const star: Inline = {kind: 'text', text: '**'}
  parts.forEach((p, i) => {
    if (p !== '**') return append(open ?? out, [p])
    if (open?.length && !spaced(parts[i - 1], 'before')) {
      out.push({kind: 'bold', children: open})
      open = null
    } else if (!open && !spaced(parts[i + 1], 'after')) open = []
    else append(open ?? out, [star])
  })
  if (open) append(out, [star, ...(open as Inline[])])
  return out
}
