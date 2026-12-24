// 契約代碼對應的中文。類型與狀態的名稱來自流程檔（伺服器給），不在這裡。
import type {components} from '../../api/tracker/schema.gen.ts'

type S = components['schemas']
export type Field = S['Field']
export type Need = S['Need']

/** 契約多一個代碼而這裡沒補，編譯就過不了。 */
export const fieldLabels: Record<Field, string> = {
  title: '標題',
  body: '說明',
  steps: '重現步驟',
  actual: '實際結果',
  expected: '預期結果',
  acceptance: '完成條件',
  rank: '等級',
  priority: '優先順序',
  project: '專案',
  milestone: '版本',
  foundVersion: '發現版本',
  fixedVersion: '修正版本',
  due: '期限',
  assignee: '負責人',
  reviewer: '驗收人',
}

const chosen: readonly Field[] = ['assignee', 'reviewer', 'rank', 'priority', 'due']

/** 必填的欄位空著時的提示：用挑的說「請選」，用打的說「請填」。 */
export const askFor = (f: Field): string => `請${chosen.includes(f) ? '選' : '填'}${fieldLabels[f]}`

export const needLabels: Record<Need, string> = {
  assignee: fieldLabels.assignee,
  reviewer: fieldLabels.reviewer,
  rank: fieldLabels.rank,
  fixedVersion: fieldLabels.fixedVersion,
  acceptance: fieldLabels.acceptance,
  note: '處理說明',
}

export const roleLabels: Record<S['Role'], string> = {member: '成員', qa: 'QA', pm: 'PM', producer: '製作人', admin: '管理者'}

export const categoryLabels: Record<S['Category'], string> = {todo: '待處理', doing: '處理中', review: '待驗收', returned: '退回', closed: '已結束'}

export const priorityLabels: Record<'high' | 'normal' | 'low', string> = {high: '高', normal: '中', low: '低'}

type Turn = NonNullable<S['TicketRow']['turn']>

/** 「輪到誰」的那個誰。 */
export function turnName(turn: Turn): string {
  if (turn.mine) return '你'
  if (turn.seat === 'qa') return '全體 QA'
  if (turn.seat === 'manager') return '管理職'
  return turn.who?.name ?? '管理職'
}
