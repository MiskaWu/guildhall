import {documentLink, type DocumentTarget} from './target.mts'
import {asText} from './search.ts'

// 文件頁的查詢參數：v、page、sheet、cell（與 target.mts 的連結格式一致）。
// v 是「釘住版本」：有給卻不合法（?v=01、?v=1.0、?v=、?v=one）時不能當成沒給而默默開最新版。
// 所以 v 原樣留在值裡（網址不會被改寫），由 pinnedVersion 判斷：沒給、合法、或不合法。
export type DocQuery = {v?: string; page?: string; sheet?: string; cell?: string}

const positiveInt = /^[1-9][0-9]*$/
const a1 = /^[A-Z]+[1-9][0-9]*$/i

/** 網址上的 v：沒給是 null（開最新版）、合法是版本號、有給卻不合法是 'invalid'（照「找不到」處理）。 */
export function pinnedVersion(q: Pick<DocQuery, 'v'>): number | null | 'invalid' {
  if (q.v === undefined) return null
  if (!positiveInt.test(q.v)) return 'invalid'
  const n = Number(q.v)
  return Number.isSafeInteger(n) ? n : 'invalid'
}

export function parseDocQuery(raw: Record<string, unknown>): DocQuery {
  const out: DocQuery = {}
  if (raw.v === undefined) return out
  // 不修剪空白：' 1' 不是版本號；不是字串也不是整數的值當成空字串（一樣不合法）。
  out.v = typeof raw.v === 'string' ? raw.v : typeof raw.v === 'number' && Number.isInteger(raw.v) ? String(raw.v) : ''
  if (pinnedVersion(out) === 'invalid') return out
  // 定位一定要配固定版本，否則會悄悄指到最新版。
  const page = asText(raw.page)
  const sheet = asText(raw.sheet)
  const cell = asText(raw.cell)
  if (positiveInt.test(page)) out.page = page
  else if (sheet && a1.test(cell)) {
    out.sheet = sheet
    out.cell = cell.toUpperCase()
  }
  return out
}

/** 用目前顯示的版本號（沒有 v 時是最新版）與定位，組出固定連結的目標。 */
export function pinnedTarget(documentId: string, version: number, q: DocQuery): DocumentTarget {
  const versionId = String(version)
  if (q.v === versionId) {
    if (q.page) return {documentId, versionId, anchor: {kind: 'page', page: Number(q.page)}}
    if (q.sheet && q.cell) return {documentId, versionId, anchor: {kind: 'cell', sheetId: q.sheet, cell: q.cell}}
  }
  return {documentId, versionId}
}

export function pinnedLink(documentId: string, version: number, q: DocQuery): string {
  return documentLink(pinnedTarget(documentId, version, q))
}
