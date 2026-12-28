// 清單與首頁的一列要說的話：我現在要做什麼、為什麼要先做這張。
import type {components} from '../../api/tracker/schema.gen.ts'
import {taipeiToday} from './due.ts'
import {turnName} from './labels.ts'

type S = components['schemas']
type Row = Pick<S['TicketRow'], 'turn' | 'state' | 'due' | 'rank' | 'priority'>

/** 下一步是什麼。流程的名稱可以改，所以只看位子與狀態的分類（和 ticketText.ts 一樣）。 */
export function nextStep({turn, state}: Pick<Row, 'turn' | 'state'>): string {
  if (!turn) return '已經結束'
  const {seat, mine} = turn
  if (mine) {
    if (seat === 'reporter') return '待你補充資料'
    if (seat === 'qa') return '待你確認這個問題'
    if (seat === 'reviewer') return '待你驗收，請確認處理結果'
    if (seat === 'manager') return '待你安排接手的人'
    if (state.category === 'returned') return '待你修改，請先看退回說明'
    if (state.category === 'doing') return '處理完成後可送驗'
    return '新分派給你，請確認工作內容'
  }
  // 名字以英文或數字結尾時，中英文之間空一格。
  const name = turnName(turn)
  const who = /[\w)]$/.test(name) ? `${name} ` : name
  if (seat === 'reporter') return `等${who}補充資料`
  if (seat === 'qa') return `等${who}確認這個問題`
  if (seat === 'reviewer') return `等${who}驗收`
  if (seat === 'manager') return `等${who}安排接手的人`
  if (state.category === 'returned') return `等${who}修改`
  if (state.category === 'doing') return `${who}處理中`
  return `等${who}開始處理`
}

/** 直接寫在列上的說明是哪一種。伺服器只在等驗收和被退回時給說明；沒有就不寫。 */
export function handoffTitle({handoff, state}: Pick<S['HomeRow'], 'handoff' | 'state'>): string {
  if (!handoff) return ''
  return state.category === 'review' ? '交付' : '退回'
}

export type Reason = {tone: 'late' | 'severe' | 'today'; text: string}

/** 兩個 YYYY-MM-DD 差幾天。 */
const daysBetween = (from: string, to: string) => Math.round((Date.parse(to) - Date.parse(from)) / 86_400_000)

/** 為什麼要先做：過期、等級高、優先順序高、今天到期。沒有特別原因就是空的，已結束的單也是。 */
export function reasons({due, rank, priority, state}: Omit<Row, 'turn'>, now: Date): Reason[] {
  if (state.category === 'closed') return []
  const today = taipeiToday(now)
  const out: Reason[] = []
  if (due && due < today) out.push({tone: 'late', text: `逾期 ${daysBetween(due, today)} 天`})
  if (rank === 'V' || rank === 'S') out.push({tone: 'severe', text: `${rank} 級`})
  if (priority === 'high') out.push({tone: 'late', text: '高優先'})
  if (due === today) out.push({tone: 'today', text: '今天到期'})
  return out
}
