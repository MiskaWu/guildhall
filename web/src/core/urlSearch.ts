// 網址查詢字串只有一種形式：純 URLSearchParams（?v=1），不用路由器預設的 JSON（?v=%221%22）。
// 內建連結、「複製固定連結」與直接貼上的網址因此長得一樣。
import {parseConnectQuery} from './connect.ts'
import {isDocId} from './docId.ts'
import {parseDocQuery} from './docQuery.ts'
import {asText, parseSearch} from './search.ts'
import {parseStandupQuery, parseTeamQuery} from './tracker/daily.ts'
import {parseHomeQuery, parseListQuery, parseNewQuery} from './tracker/listQuery.ts'
import {parseOverviewQuery} from './tracker/overview.ts'

/** 收錄頁：?doc=<編號> 是替既有文件上傳新版；沒有就是收錄新文件。 */
export function parseCaptureQuery(raw: Record<string, unknown>): {doc?: string} {
  const doc = asText(raw.doc)
  return isDocId(doc) ? {doc} : {}
}

/**
 * 網址參數的規則：一頁一張表，各頁只看自己的參數，不互相套用（例如搜尋頁之後要分頁，page 不會被文件頁的規則丟掉）。
 * 新增頁面或參數時，在這裡加一張表或一行；頁面讀 Route.useSearch()，拿到的就是這張表整理過的值。
 */
export const searchRules = {search: parseSearch, doc: parseDocQuery, capture: parseCaptureQuery, connect: parseConnectQuery, trackerHome: parseHomeQuery, trackerList: parseListQuery, trackerNew: parseNewQuery, trackerOverview: parseOverviewQuery, trackerTeamDaily: parseTeamQuery, trackerStandup: parseStandupQuery} as const

/**
 * 把整理規則包成路由的 validateSearch。路由器會把驗證前的原始參數合併進頁面的值（當初 e2e 偶爾紅就是這樣漏進來的），
 * 所以規則沒收下的參數要明確蓋成 undefined：頁面讀到的值裡，只有規則收下的才有內容。
 */
export function strictly<T extends object>(parse: (raw: Record<string, unknown>) => T): (raw: Record<string, unknown>) => T {
  return (raw) => ({...Object.fromEntries(Object.keys(raw).map((k) => [k, undefined])), ...parse(raw)}) as T
}

/** 只把查詢字串拆成純字串；要不要收由各頁的規則決定。 */
export function parseSearchString(search: string): Record<string, string> {
  return Object.fromEntries(new URLSearchParams(search))
}

export function stringifySearchObject(search: Record<string, unknown>): string {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(search)) {
    if (value === undefined || value === null) continue // 空字串要留：?v= 是「有給卻不合法」，不能悄悄變成沒給
    params.set(key, String(value))
  }
  const s = params.toString()
  return s ? '?' + s : ''
}
