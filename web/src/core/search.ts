// 搜尋條件：URL 與表單共用的純函式。
import {contract} from './contract.gen.ts'
import {isSource, type Source} from './sources.ts'

export type SearchQuery = {
  q: string
  sharedBy: string
  source: Source | ''
  channel: string
  from: string
  to: string
}

export const searchKeys = ['q', 'sharedBy', 'source', 'channel', 'from', 'to'] as const
export const emptySearch: SearchQuery = {q: '', sharedBy: '', source: '', channel: '', from: '', to: ''}

const dateOnly = /^\d{4}-\d{2}-\d{2}$/

export function asText(v: unknown): string {
  if (typeof v === 'string') return v.trim()
  if (typeof v === 'number' && Number.isFinite(v)) return String(v)
  return ''
}

/** 把網址上的原始值整理成條件；空值與不合法的日期不保留，網址才乾淨。 */
export function parseSearch(raw: Record<string, unknown>): Partial<SearchQuery> {
  const out: Partial<SearchQuery> = {}
  for (const key of searchKeys) {
    const value = asText(raw[key])
    if (!value) continue
    if ((key === 'from' || key === 'to') && !dateOnly.test(value)) continue
    if (key === 'source') {
      if (isSource(value)) out.source = value // 不在契約列舉裡的來源丟掉，網址才乾淨
      continue
    }
    out[key] = value
  }
  return out
}

export function withDefaults(p: Partial<SearchQuery>): SearchQuery {
  return {...emptySearch, ...p}
}

export function compactSearch(s: SearchQuery): Partial<SearchQuery> {
  return parseSearch({...s})
}

export function searchToParams(s: SearchQuery): URLSearchParams {
  const params = new URLSearchParams()
  for (const key of searchKeys) if (s[key]) params.set(key, s[key])
  return params
}

export function dateRangeError(s: Pick<SearchQuery, 'from' | 'to'>): string | null {
  if (s.from && s.to && s.from > s.to) return '起始日不能晚於結束日'
  return null
}

export type Segment = {text: string; hit: boolean}

/** 把片段依關鍵字切成「命中／沒命中」，讓畫面用標記顯示，不必拼 HTML。 */
export function splitHighlight(text: string, q: string): Segment[] {
  const words = q.split(/\s+/).filter(Boolean)
  if (!words.length) return [{text, hit: false}]
  const escaped = words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  const re = new RegExp('(' + escaped.join('|') + ')', 'gi')
  // 帶括號的 split 讓奇數位置都是命中；要先標記，再濾掉空字串。
  return text
    .split(re)
    .map((s, i) => ({text: s, hit: i % 2 === 1}))
    .filter((seg) => seg.text !== '')
}

/** 關鍵字超過契約的上限（後端會回 400）就在送出前擋下。 */
export function queryError(q: Pick<SearchQuery, 'q'>): string | null {
  return [...q.q.trim()].length > contract.searchQueryMax ? `關鍵字最多 ${contract.searchQueryMax} 字` : null
}
