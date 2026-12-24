import {isTrackerReason, trackerReasons} from '../../core/tracker/reasons.ts'
import {fileWhy, peopleWhy} from '../../core/tracker/whyNot.ts'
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
export const removeFileError = saying(fileWhy.refusedRemove)
export const personError = saying(peopleWhy.forbidden)
