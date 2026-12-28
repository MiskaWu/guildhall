import {isTrackerReason, trackerReasons} from '../../core/tracker/reasons.ts'
import {dailyWhy, fileWhy, linkWhy, peopleWhy, tagWhy} from '../../core/tracker/whyNot.ts'
import {ApiError, problemError} from '../client.ts'
import type {components} from './schema.gen.ts'

type Problem = Partial<components['schemas']['Problem']>

/** 工單接口的錯誤：有原因代碼就照代碼說明，並帶上缺的與不合法的欄位。 */
export function trackerError(status: number, body?: unknown): ApiError {
  const {reason, missing, invalid} = (body ?? {}) as Problem
  if (isTrackerReason(reason)) return new ApiError(status, reason, trackerReasons[reason], {missing, invalid})
  return problemError(status)
}

const refusedFile: Record<number, string> = {409: fileWhy.full, 413: fileWhy.tooLarge, 415: fileWhy.type}

/** 加附件被拒絕時契約只給狀態碼；沒有權限只有一種可能，就是單子已經結束。 */
export function fileError(status: number, body?: unknown): ApiError {
  const e = trackerError(status, body)
  if (e.code === 'forbidden') return new ApiError(status, e.code, fileWhy.closedAdd)
  return isTrackerReason(e.code) || !refusedFile[status] ? e : new ApiError(status, e.code, refusedFile[status])
}

/** 同一個原因在別的地方要說得更準。 */
const saying = (forbidden: string) => (status: number, body?: unknown) => {
  const e = trackerError(status, body)
  return e.code === 'forbidden' ? new ApiError(status, e.code, forbidden) : e
}
/** 帶標註的留言或說明：指不出是哪個欄位的「不合規定」，就是標註的人不行。 */
export function tagError(status: number, body?: unknown): ApiError {
  const e = trackerError(status, body)
  return e.code === 'invalid' && !e.invalid.length ? new ApiError(status, e.code, tagWhy.refused) : e
}

/** 關聯：409 沒有原因代碼，是其中一張滿了；哪一張由畫面照自己這張的數量說。 */
export function linkError(status: number, body?: unknown): ApiError {
  const e = trackerError(status, body)
  if (e.code === 'forbidden') return new ApiError(status, e.code, linkWhy.forbidden)
  return isTrackerReason(e.code) || status !== 409 ? e : new ApiError(status, 'full', linkWhy.otherFull)
}
export const removeFileError = saying(fileWhy.refusedRemove)
export const personError = saying(peopleWhy.forbidden)

/** 日報的錯誤：同樣的原因代碼，說的是日報，不是工單；缺的與不合法的欄位在 daily。 */
export function dailyError(status: number, body?: unknown): ApiError {
  const e = trackerError(status, body)
  const {daily} = (body ?? {}) as Problem
  const said: Record<string, string> = {conflict: dailyWhy.conflict, unavailable_action: dailyWhy.noWayBack, not_today: dailyWhy.notToday, missing: dailyWhy.missing, invalid: daily?.includes('day') ? dailyWhy.future : dailyWhy.invalid}
  return new ApiError(e.status, e.code, said[e.code] ?? e.message, {daily})
}
