// 打字中的一段話：文字，加上哪幾段是標註（規則 35）。標註記的是人的代號，不是名字，所以同名、改名都指得對。
//
// 文字每變一次，位置就跟著移；改到標註自己的字，那一段就變回普通文字。
import type {components} from '../../api/tracker/schema.gen.ts'
import {trackerContract} from './contract.gen.ts'

type S = components['schemas']

/** 位置的單位同 JavaScript 字串（UTF-16）；送出時才換成契約的單位。 */
export type Tagged = {at: number; length: number; subject: string}
export type Said = {text: string; tags: readonly Tagged[]}

export const nothingSaid: Said = {text: '', tags: []}

/** 在 at 拿掉 remove 個字、放進 insert。 */
export function splice({text, tags}: Said, at: number, remove: number, insert: string): Said {
  const end = at + remove
  const shift = insert.length - remove
  return {
    text: text.slice(0, at) + insert + text.slice(end),
    tags: tags.flatMap((t) => (end <= t.at ? [{...t, at: t.at + shift}] : at >= t.at + t.length ? [t] : [])),
  }
}

/** 輸入框的內容變成 next：找出變了哪一段。caret 是改完之後游標的位置，同樣的字連在一起時靠它分辨是哪一個。 */
export function retype(now: Said, next: string, caret = next.length): Said {
  const old = now.text
  const short = Math.min(old.length, next.length)
  let tail = 0
  const maxTail = Math.min(short, next.length - Math.min(caret, next.length))
  while (tail < maxTail && old[old.length - 1 - tail] === next[next.length - 1 - tail]) tail++
  let head = 0
  while (head < short - tail && old[head] === next[head]) head++
  return splice(now, head, old.length - tail - head, next.slice(head, next.length - tail))
}

export function join(a: Said, b: Said): Said {
  if (!a.text || !b.text) return a.text ? a : b
  const from = a.text.length + 1
  return {text: `${a.text}\n${b.text}`, tags: [...a.tags, ...b.tags.map((t) => ({...t, at: t.at + from}))]}
}

/** 前後的空白去掉，標註跟著移。 */
export function trimmed(said: Said): Said {
  const end = said.text.trimEnd().length
  const start = said.text.length - said.text.trimStart().length
  return end <= start ? nothingSaid : splice(splice(said, end, said.text.length - end, ''), 0, start, '')
}

/** 送出的樣子：前後的空白去掉，位置換成契約的單位（Unicode 字元）。沒有標註就不帶。 */
export function toSend(said: Said): {text: string; mentions?: S['Mentions']} {
  const {text: sent, tags} = trimmed(said)
  if (!tags.length) return {text: sent}
  let [from, chars] = [0, 0]
  const mentions = tags.map((t) => {
    chars += [...sent.slice(from, t.at)].length
    from = t.at
    return {at: chars, length: [...sent.slice(t.at, t.at + t.length)].length, person: t.subject}
  })
  return {text: sent, mentions}
}

/** 契約的位置換成 JavaScript 字串的位置，給顯示用。 */
export function fromWire(text: string, mentions: S['Event']['mentions']): {at: number; length: number; person: S['Who']}[] {
  if (!mentions.length) return []
  const starts: number[] = []
  let i = 0
  for (const c of text) {
    starts.push(i)
    i += c.length
  }
  starts.push(i)
  return mentions.flatMap(({at, length, person}) => {
    const [from, to] = [starts[at], starts[at + length]]
    return from === undefined || to === undefined ? [] : [{at: from, length: to - from, person}]
  })
}

/** 暫存在瀏覽器的內容可能是壞的：位置對不上文字的不要。 */
export function parseTags(raw: unknown, text: string): Tagged[] {
  let from = 0
  return (Array.isArray(raw) ? (raw as unknown[]) : []).flatMap((v) => {
    const {at, length, subject} = (v ?? {}) as Record<string, unknown>
    if (!Number.isInteger(at) || !Number.isInteger(length) || typeof subject !== 'string') return []
    const t: Tagged = {at: at as number, length: length as number, subject}
    if (t.at < from || t.length < 2 || t.at + t.length > text.length || text[t.at] !== '@') return []
    from = t.at + t.length
    return [t]
  })
}

// ---- 打 @ 找人 ----

/** 名字最長這麼多字；@ 離游標更遠就不是在找人。 */
const maxQuery = 30

/** 游標前面正在打的「@…」。email 裡的 @、已經選好的標註都不算。 */
export function asking({text, tags}: Said, caret: number): {at: number; query: string} | null {
  const before = text.slice(Math.max(0, caret - maxQuery - 1), caret)
  const found = /(^|[^A-Za-z0-9._%+-])@([^\s@]*)$/.exec(before)
  if (!found) return null
  const at = caret - found[2]!.length - 1
  return tags.some((t) => at >= t.at && at < t.at + t.length) ? null : {at, query: found[2]!}
}

type Person = Pick<S['Person'], 'subject' | 'name' | 'account' | 'active'>

/** 可以標註的人：沒停用、名字或帳號有打的那幾個字；開頭就符合的排前面。 */
export function findPeople<P extends Person>(people: readonly P[], query: string): P[] {
  const q = query.toLowerCase()
  const at = (p: P) => Math.min(...[p.name, p.account].map((s) => s.toLowerCase().indexOf(q)).map((i) => (i < 0 ? Infinity : i)))
  const found = people.filter((p) => p.active && at(p) < Infinity)
  return [...found.filter((p) => at(p) === 0), ...found.filter((p) => at(p) > 0)]
}

export const canTagMore = ({tags}: Said): boolean => tags.length < trackerContract.mentionsMax

/** 選了一個人：把「@…」換成他的名字，後面空一格。回傳新的內容與游標位置。 */
export function tag(now: Said, asked: {at: number; query: string}, person: Pick<Person, 'subject' | 'name'>): {said: Said; caret: number} {
  const label = `@${person.name.replace(/\s+/g, ' ').trim()}`
  const said = splice(now, asked.at, asked.query.length + 1, `${label} `)
  const tags = [...said.tags, {at: asked.at, length: label.length, subject: person.subject}].sort((a, b) => a.at - b.at)
  return {said: {...said, tags}, caret: asked.at + label.length + 1}
}
