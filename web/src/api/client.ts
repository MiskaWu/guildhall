// 請求層的共用部分：錯誤轉換與取消請求。沒有任何畫面、導覽或框架相依。
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export function isAbort(e: unknown): boolean {
  return e instanceof DOMException && e.name === 'AbortError'
}

const friendly: Record<number, string> = {
  400: '請求的內容有誤',
  403: '沒有權限做這件事',
  404: '找不到，或你沒有權限查看',
  409: '這份文件已被撤下，不能再上傳',
  413: '檔案太大（上限 8 MiB）',
  422: '送出的欄位不合規定',
}

/** 契約的錯誤是 problem details；畫面用中文，伺服器的說明附在後面。 */
export function problemError(status: number, body?: unknown): ApiError {
  let detail = ''
  if (body && typeof body === 'object') {
    const p = body as {title?: unknown; detail?: unknown}
    if (typeof p.detail === 'string') detail = p.detail
    else if (typeof p.title === 'string') detail = p.title
  }
  const base = friendly[status] ?? '伺服器回應了錯誤'
  const shown = detail && status !== 404 ? `${base}（${detail}）` : base
  return new ApiError(status, 'http_' + status, shown)
}

/** 登入失效（401）。api 層只丟出這個型別化的錯誤，要不要導向登入由 features 決定。 */
export function isUnauthenticated(e: unknown): boolean {
  return e instanceof ApiError && e.status === 401
}

type Outcome<T> = {data?: T; error?: unknown; response: Response}

export async function call<T>(run: () => Promise<Outcome<T>>): Promise<T> {
  let out: Outcome<T>
  try {
    out = await run()
  } catch (e) {
    if (isAbort(e)) throw e
    throw new ApiError(0, 'network', '連不上伺服器，請稍後再試')
  }
  if (out.response.status === 401) throw new ApiError(401, 'unauthenticated', '需要登入')
  if (!out.response.ok) throw problemError(out.response.status, out.error)
  return out.data as T
}
