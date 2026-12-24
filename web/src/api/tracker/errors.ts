import {trackerContract} from '../../core/tracker/contract.gen.ts'
import {isTrackerReason, trackerReasons} from '../../core/tracker/reasons.ts'
import {ApiError, problemError} from '../client.ts'
import type {components} from './schema.gen.ts'

type Problem = Partial<components['schemas']['Problem']>

/** 工單接口的錯誤：有原因代碼就照代碼說明，並帶上缺的與不合法的欄位。 */
export function trackerError(status: number, body?: unknown): ApiError {
  const {reason, missing, invalid} = (body ?? {}) as Problem
  if (isTrackerReason(reason)) return new ApiError(status, reason, trackerReasons[reason], {missing, invalid})
  return problemError(status)
}

const refusedFile: Record<number, string> = {
  409: '這張單的附件已經到上限，請先移除用不到的。',
  413: `檔案太大（上限 ${trackerContract.fileMaxBytes / 1024 / 1024} MiB）。大的影片請放在別處，貼上連結。`,
  415: '只收圖片（PNG、JPEG、GIF、WebP）與影片（MP4、WebM）。',
}

/** 附件被拒絕時契約只給狀態碼。 */
export function fileError(status: number, body?: unknown): ApiError {
  const e = trackerError(status, body)
  return isTrackerReason(e.code) || !refusedFile[status] ? e : new ApiError(status, e.code, refusedFile[status])
}
