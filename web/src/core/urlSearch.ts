// 網址查詢字串只有一種形式：純 URLSearchParams（?v=1），不用路由器預設的 JSON（?v=%221%22）。
// 內建連結、「複製固定連結」與直接貼上的網址因此長得一樣。
import {isDocId} from './docId.ts'
import {parseDocQuery} from './docQuery.ts'
import {asText, parseSearch} from './search.ts'

/** 收錄頁：?doc=<編號> 是替既有文件上傳新版；沒有就是收錄新文件。 */
export function parseCaptureQuery(raw: Record<string, unknown>): {doc?: string} {
  const doc = asText(raw.doc)
  return isDocId(doc) ? {doc} : {}
}

/**
 * 網址參數的唯一關口：只留下各頁認得而且合法的值，其餘（未知參數、不合法的來源或日期、沒有 v 的定位）一律丟掉。
 * 路由器把這個當整體的 parseSearch，所以每個頁面讀到的 Route.useSearch() 都已經乾淨；
 * 路由器會把驗證前的原始參數合併進頁面的值，不經過這裡就會漏進來（當初 e2e 偶爾紅就是這樣）。
 * 新增頁面參數時，在這裡加一行。
 */
export function cleanSearch(raw: Record<string, unknown>): Record<string, string> {
  return {...parseSearch(raw), ...parseDocQuery(raw), ...parseCaptureQuery(raw)} as Record<string, string>
}

export function parseSearchString(search: string): Record<string, string> {
  return cleanSearch(Object.fromEntries(new URLSearchParams(search)))
}

export function stringifySearchObject(search: Record<string, unknown>): string {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(search)) {
    if (value === undefined || value === null || value === '') continue
    params.set(key, String(value))
  }
  const s = params.toString()
  return s ? '?' + s : ''
}
