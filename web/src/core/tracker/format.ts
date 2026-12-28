// 輸入框上方的格式按鈕：把選取的字變成有格式的，或變回來。記號的寫法見 markup.ts。
import {splice, type Said} from './said.ts'

export type Format = 'bold' | 'link' | 'bullets' | 'numbers' | 'quote' | 'code'
type Range = {from: number; to: number}
type Result = {said: Said; select: Range}

const wraps = {bold: {mark: '**', sample: '粗體文字'}, code: {mark: '`', sample: '程式碼'}} as const

export function applyFormat(format: Format, said: Said, range: Range): Result {
  if (format === 'bold' || format === 'code') return wrap(said, range, wraps[format])
  if (format === 'link') return link(said, range)
  return prefix(said, range, format)
}

/** 選取的前後多半會多選到空白，記號要貼著字才有用。 */
function trimmed(text: string, {from, to}: Range): Range {
  while (from < to && /\s/.test(text[from]!)) from++
  while (to > from && /\s/.test(text[to - 1]!)) to--
  return {from, to}
}

function wrap(said: Said, range: Range, {mark, sample}: {mark: string; sample: string}): Result {
  const {text} = said
  const n = mark.length
  let {from, to} = trimmed(text, range)
  // 選取的是整個「**字**」也好、只有裡面的字也好，再按一次就是拿掉。
  if (to - from > 2 * n && text.startsWith(mark, from) && text.endsWith(mark, to)) [from, to] = [from + n, to - n]
  if (from < to && text.slice(0, from).endsWith(mark) && text.startsWith(mark, to))
    return {said: splice(splice(said, to, n, ''), from - n, n, ''), select: {from: from - n, to: to - n}}
  if (from === to) return {said: splice(said, from, 0, mark + sample + mark), select: {from: from + n, to: from + n + sample.length}}
  // 格式不跨行：選了好幾行就每一行各自包起來。
  let [out, shift] = [said, 0]
  for (const line of linesIn(text, {from, to})) {
    const part = trimmed(text, {from: Math.max(line.from, from), to: Math.min(line.to, to)})
    if (part.from === part.to) continue
    out = splice(splice(out, part.to + shift, 0, mark), part.from + shift, 0, mark)
    shift += 2 * n
  }
  return {said: out, select: {from: from + n, to: to + shift - n}}
}

function link(said: Said, range: Range): Result {
  const {from, to} = trimmed(said.text, range)
  const picked = said.text.slice(from, to)
  const [label, address] = ['連結文字', 'https://']
  if (/^https?:\/\/\S+$/i.test(picked)) return {said: splice(splice(said, to, 0, ')'), from, 0, `[${label}](`), select: {from: from + 1, to: from + 1 + label.length}}
  if (picked && !picked.includes('\n')) return {said: splice(splice(said, to, 0, `](${address})`), from, 0, '['), select: {from: to + 3, to: to + 3 + address.length}}
  return {said: splice(said, to, 0, `[${label}](${address})`), select: {from: to + 1, to: to + 1 + label.length}}
}

const prefixes = {
  bullets: {has: /^[-*+] /, text: () => '- '},
  numbers: {has: /^\d{1,3}[.)] /, text: (i: number) => `${i + 1}. `},
  quote: {has: /^> /, text: () => '> '},
} as const

function prefix(said: Said, range: Range, format: keyof typeof prefixes): Result {
  const {has, text: make} = prefixes[format]
  const lines = linesIn(said.text, range)
  const filled = lines.length > 1 ? lines.filter((l) => said.text.slice(l.from, l.to).trim()) : lines
  const off = filled.length > 0 && filled.every((l) => has.test(said.text.slice(l.from, l.to)))
  let [out, shift, first] = [said, 0, 0]
  filled.forEach((l, i) => {
    const old = said.text.slice(l.from, l.to)
    // 換一種清單時，原本的記號先拿掉，不會疊成「- 1. 」。
    const listed = format === 'quote' ? has.exec(old) : (prefixes.bullets.has.exec(old) ?? prefixes.numbers.has.exec(old))
    const [remove, insert] = [listed?.[0].length ?? 0, off ? '' : make(i)]
    out = splice(out, l.from + shift, remove, insert)
    shift += insert.length - remove
    if (i === 0) first = shift
  })
  const from = Math.max(lines[0]!.from, range.from + first)
  return {said: out, select: {from, to: Math.max(from, range.to + shift)}}
}

/** 選取範圍碰到的每一行；整行選起來時尾巴的換行，不算碰到下一行。 */
function linesIn(text: string, range: Range): Range[] {
  const {from} = range
  const to = range.to > from && text[range.to - 1] === '\n' ? range.to - 1 : range.to
  const out: Range[] = []
  let start = from === 0 ? 0 : text.lastIndexOf('\n', from - 1) + 1
  for (;;) {
    const at = text.indexOf('\n', start)
    const end = at < 0 ? text.length : at
    out.push({from: start, to: end})
    if (at < 0 || end >= to) return out
    start = end + 1
  }
}
