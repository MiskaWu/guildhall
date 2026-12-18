// 網址查詢字串只有一種形式：純 URLSearchParams（?v=1），不用路由器預設的 JSON（?v=%221%22）。
// 內建連結、「複製固定連結」與直接貼上的網址因此長得一樣。
export function parseSearchString(search: string): Record<string, string> {
  return Object.fromEntries(new URLSearchParams(search))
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
