// 工單內頁上的句子：現在輪到誰做什麼、歷程的每一筆。
import type {components} from '../../api/tracker/schema.gen.ts'
import {fieldLabels, turnName} from './labels.ts'

type S = components['schemas']
type Ticket = Pick<S['Ticket'], 'turn' | 'state'>

/** 流程的名稱可以改，所以只看程式認得的東西：位子與狀態的分類。 */
function duty({seat}: S['Turn'], category: S['Category']): string {
  if (seat === 'reporter') return '補充資料'
  if (seat === 'qa') return '確認這個問題'
  if (seat === 'reviewer') return '驗收'
  // 只有原本該處理的人空缺或停用時，才會輪到管理職（規則 20）。
  if (seat === 'manager') return '安排接手的人，原本的位子空著或已停用'
  if (category === 'doing') return '繼續處理，做完送驗'
  if (category === 'returned') return '看過退回的原因，改好再送驗'
  return '開始處理'
}

export function turnSentence(t: Ticket): string {
  return t.turn ? `現在輪到${turnName(t.turn)}：${duty(t.turn, t.state.category)}` : '這張單已經結束'
}

export function eventSentence(e: S['Event']): string {
  switch (e.kind) {
    case 'created':
      return '開了這張單'
    case 'commented':
      return '留言'
    case 'moved':
      return `按了「${e.action}」，從「${e.from}」到「${e.to}」`
    case 'edited':
      return `改了${e.changes.map((c) => fieldLabels[c.field]).join('、')}`
    case 'file_added':
      return `加了附件「${e.note}」`
    case 'file_removed':
      return `移除附件「${e.note}」`
  }
}

/** 契約沒有說「加附件」那一筆是哪個檔案，用檔名、加的人與最接近的時間對；一個檔案只對一筆，移除掉的對不到。 */
export function filesByEvent(events: readonly S['Event'][], files: readonly S['File'][]): Map<number, S['File']> {
  const pairs = events
    .filter((e) => e.kind === 'file_added')
    .flatMap((e) =>
      files.filter((f) => f.name === e.note && f.addedBy.subject === e.actor.subject).map((f) => ({e, f, apart: Math.abs(Date.parse(f.added) - Date.parse(e.at))})),
    )
    .sort((a, b) => a.apart - b.apart)
  const found = new Map<number, S['File']>()
  const used = new Set<string>()
  for (const {e, f} of pairs) {
    if (found.has(e.id) || used.has(f.id)) continue
    found.set(e.id, f)
    used.add(f.id)
  }
  return found
}

/** 把純文字切成一般文字與網址，網址才做成連結。句尾的標點不算進網址。 */
export function splitLinks(text: string): {text: string; link: boolean}[] {
  return text
    .split(/(https?:\/\/[^\s<>"'，。、；：！？）」』】]*[^\s<>"'，。、；：！？）」』】.,;:!?)\]])/)
    .map((part, i) => ({text: part, link: i % 2 === 1}))
    .filter((p) => p.text !== '')
}

/** 期限過了沒：台北時區的今天比期限晚。 */
export function isOverdue(due: string | null, now: Date): boolean {
  return due !== null && new Intl.DateTimeFormat('sv-SE', {timeZone: 'Asia/Taipei'}).format(now) > due
}
