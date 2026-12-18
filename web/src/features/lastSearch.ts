// 最近一次的搜尋條件，放在這個分頁的 sessionStorage：從文件頁回搜尋時，沒有上一頁可退就帶回它（沒有就是空搜尋）。
import type {SearchQuery} from '../core/search.ts'

const KEY = 'guildhall:lastSearch'

export function rememberSearch(search: Partial<SearchQuery>): void {
  try {
    sessionStorage.setItem(KEY, JSON.stringify(search))
  } catch {
    // 沒有儲存空間（隱私模式）就算了，回搜尋會是空搜尋。
  }
}

export function lastSearch(): Partial<SearchQuery> {
  try {
    const raw = sessionStorage.getItem(KEY)
    return raw ? (JSON.parse(raw) as Partial<SearchQuery>) : {}
  } catch {
    return {}
  }
}
