// 型別化的請求層：錯誤轉換、取消請求、401 導向登入。沒有任何畫面或框架相依。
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

let onUnauthorized = (): void => {
  window.location.assign('/auth/login?return_to=' + encodeURIComponent(window.location.pathname + window.location.search))
}
/** 測試用：換掉 401 的處理方式。 */
export function setUnauthorizedHandler(fn: () => void): void {
  onUnauthorized = fn
}

type Options = {method?: string; query?: URLSearchParams; body?: BodyInit; signal?: AbortSignal}

export async function request<T>(path: string, opts: Options = {}): Promise<T> {
  const qs = opts.query?.toString()
  const url = qs ? path + '?' + qs : path
  let res: Response
  try {
    res = await fetch(url, {
      method: opts.method ?? 'GET',
      body: opts.body,
      signal: opts.signal ?? null,
      credentials: 'same-origin',
      headers: {Accept: 'application/json'},
    })
  } catch (e) {
    if (isAbort(e)) throw e
    throw new ApiError(0, 'network', '連不上伺服器，請稍後再試')
  }
  if (res.status === 401) {
    onUnauthorized()
    throw new ApiError(401, 'unauthenticated', '需要登入')
  }
  if (!res.ok) throw await toApiError(res)
  if (res.status === 204) return undefined as T
  try {
    return (await res.json()) as T
  } catch {
    throw new ApiError(res.status, 'bad_response', '伺服器回應的格式不對')
  }
}

async function toApiError(res: Response): Promise<ApiError> {
  let code = 'http_' + res.status
  let message = res.statusText || '請求失敗'
  try {
    const body = (await res.json()) as {code?: unknown; message?: unknown}
    if (typeof body.code === 'string') code = body.code
    if (typeof body.message === 'string') message = body.message
  } catch {
    // 回應不是 JSON，就用狀態文字。
  }
  return new ApiError(res.status, code, message)
}
