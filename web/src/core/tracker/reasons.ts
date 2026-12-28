// 工單接口拒絕時的原因，每種一句給人看的話。
import type {components} from '../../api/tracker/schema.gen.ts'

export type TrackerReason = NonNullable<components['schemas']['Problem']['reason']>

/** 契約多一種原因而這裡沒補，編譯就過不了。 */
export const trackerReasons: Record<TrackerReason, string> = {
  conflict: '這張單剛被別人改過，請看過新的內容再送一次。',
  unavailable_action: '這張單的狀態已經變了，現在不能這樣做。',
  missing: '還有必填的欄位沒填。',
  invalid: '有欄位的內容不合規定，請檢查後再送一次。',
  self_review: '誰做的、誰送驗的，都不能當這次的驗收人。請選另一位。',
  forbidden: '你現在不能做這件事：可能是你的角色被改了，或這張單剛剛變了。',
  inactive: '你的帳號在 Team Tracker 已經停用，請找管理者。',
  not_today: '只能寫今天的日報。',
}

export function isTrackerReason(code: unknown): code is TrackerReason {
  return typeof code === 'string' && Object.hasOwn(trackerReasons, code)
}
