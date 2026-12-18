import {documentLink, type DocumentTarget} from './target.mts'
import {asText} from './search.ts'

// 文件頁的查詢參數：v、page、sheet、cell（與 target.mts 的連結格式一致）。
export type DocQuery = {v?: string; page?: string; sheet?: string; cell?: string}

const positiveInt = /^[1-9][0-9]*$/
const a1 = /^[A-Z]+[1-9][0-9]*$/i

export function parseDocQuery(raw: Record<string, unknown>): DocQuery {
  const out: DocQuery = {}
  const v = asText(raw.v)
  if (positiveInt.test(v)) out.v = v
  // 定位一定要配固定版本，否則會悄悄指到最新版。
  if (!out.v) return out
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
