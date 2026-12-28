// 請求層的共用部分：錯誤轉換與取消請求。沒有任何畫面、導覽或框架相依。
import {contract} from '../core/contract.gen.ts'
import {isLinkReason, linkReasons} from '../core/links.ts'
import type {components} from './tracker/schema.gen.ts'

/** 工單接口說的缺什麼、哪些欄位不合法（日報的都在 daily）；其他接口沒有。 */
type Details = Partial<Pick<components['schemas']['Problem'], 'missing' | 'invalid' | 'daily'>>

export class ApiError extends Error {
  readonly status: number
  /** 契約的 reason（有的話），不然是 http_<狀態碼>。 */
  readonly code: string
  readonly missing: NonNullable<Details['missing']>
  readonly invalid: NonNullable<Details['invalid']>
  readonly daily: NonNullable<Details['daily']>
  constructor(status: number, code: string, message: string, details: Details = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.missing = details.missing ?? []
    this.invalid = details.invalid ?? []
    this.daily = details.daily ?? []
  }
}

export function isAbort(e: unknown): boolean {
  return e instanceof DOMException && e.name === 'AbortError'
}

const friendly: Record<number, string> = {
  400: '請求的內容有誤',
  403: '沒有權限做這件事',
  404: '找不到，或你沒有權限查看',
  503: '伺服器正忙，請稍後再試',
  413: `檔案太大（上限 ${contract.fileMaxBytes / 1024 / 1024} MiB）`,
  422: '送出的欄位不合規定，請檢查每個欄位後再送一次',
}

/**
 * 伺服器回錯誤時，畫面一律顯示我們自己寫的中文，不顯示伺服器給的說明（problem details 的 detail 與 title 是英文，
 * 而且是給開發者看的）。要讓使用者知道哪裡錯，靠表單送出前的欄位驗證，不靠伺服器的文字。
 * 例外是連結收不了的原因（reason）：它是契約列好的代碼，不是給人看的文字，畫面照代碼說明。
 */
export function problemError(status: number, reason?: unknown): ApiError {
  if (isLinkReason(reason)) return new ApiError(status, reason, linkReasons[reason])
  return new ApiError(status, 'http_' + status, friendly[status] ?? '伺服器回應了錯誤，請稍後再試')
}

/** 登入失效（401）。api 層只丟出這個型別化的錯誤，要不要導向登入由 features 決定。 */
export function isUnauthenticated(e: unknown): boolean {
  return e instanceof ApiError && e.status === 401
}

type Outcome<T> = {data?: T; error?: unknown; response: Response}

const reasonOf = (status: number, body: unknown) => problemError(status, (body as {reason?: unknown} | undefined)?.reason)

/** toError 把狀態碼與 problem details 變成錯誤；工單接口有自己的一套（tracker/errors.ts）。 */
export async function call<T>(run: () => Promise<Outcome<T>>, toError: (status: number, body: unknown) => ApiError = reasonOf): Promise<T> {
  let out: Outcome<T>
  try {
    out = await run()
  } catch (e) {
    if (isAbort(e)) throw e
    throw new ApiError(0, 'network', '連不上伺服器，請稍後再試')
  }
  if (out.response.status === 401) throw new ApiError(401, 'unauthenticated', '需要登入')
  if (!out.response.ok) throw toError(out.response.status, out.error)
  return out.data as T
}
