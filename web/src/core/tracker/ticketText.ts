// 工單內頁上的句子：現在輪到誰做什麼、歷程的每一筆。
import type {components} from '../../api/tracker/schema.gen.ts'
import {fieldLabels, turnName} from './labels.ts'

type S = components['schemas']
type Category = S['Category']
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
    case 'linked':
      return `關聯了工單 #${e.link}「${e.note}」`
    case 'unlinked':
      return `移除了和工單 #${e.link}「${e.note}」的關聯`
  }
}

/** 這一筆裡有沒有人寫的話；其他種類的 note 是檔名或標題，已經寫在 eventSentence 裡。 */
export const hasWords = ({kind, note}: S['Event']): boolean => note !== '' && (kind === 'commented' || kind === 'moved' || kind === 'edited')

/** 「提及我」要留下的。 */
export const mentionsMe = (e: S['Event'], me: string): boolean => e.mentions.some((m) => m.person.subject === me)

/** 等驗收或被退回時，接手的人第一個要看的：這次交付了什麼，或哪裡沒通過。最近一次換狀態沒寫說明就沒有。 */
export function latestHandoff({state, events}: Pick<S['Ticket'], 'state' | 'events'>): {title: string; event: S['Event']} | null {
  if (state.category !== 'review' && state.category !== 'returned') return null
  const event = events.findLast((e) => e.kind === 'moved')
  return event?.note.trim() ? {title: state.category === 'review' ? '最新交付說明' : '最新退回說明', event} : null
}

// ---- 按動作時的表單。只看狀態的分類，不看流程取的名稱 ----

type Move = {from: Category; action: Pick<S['Action'], 'name' | 'to'>}

/** 這個動作會把單子送去驗收。 */
export const sendsToReview = ({from, action}: Move): boolean => action.to.category === 'review' && from !== 'review'
/** 驗收沒過，退給負責人。從結束重開也會到「退回」這一類，但沒有人驗過，不算。 */
const sendsBack = ({from, action}: Move): boolean => action.to.category === 'returned' && from === 'review'

export function submitText(m: Move): string {
  if (sendsToReview(m)) return '送出並通知驗收人'
  if (sendsBack(m)) return '送出並退回負責人'
  return m.action.name.startsWith('確認') ? m.action.name : `確認${m.action.name}`
}

/** 說明那一格的提示：寫什麼對下一個人有用。 */
export function notePrompt(m: Move): string | undefined {
  if (sendsToReview(m)) return '這次完成或修正了什麼？怎麼確認？還有什麼要注意？'
  if (sendsBack(m)) return '哪裡沒通過？預期應該怎樣？'
  if (m.from === 'closed') return '為什麼要重開？現在是什麼情況？'
  return undefined
}

/** 送出前的一句話：按下去會怎樣。名字是空的就是還沒選；canPick 是表單上有沒有驗收人這一欄。 */
export function outcomeText(m: Move, people: {assignee: string; assigneeChanged: boolean; reviewer: string; canPick: boolean}): string {
  const {assignee, reviewer} = people
  if (sendsToReview(m)) {
    if (reviewer) return `會交給「${reviewer}」驗收${assignee ? `，負責人${people.assigneeChanged ? '改成' : '仍是'}「${assignee}」` : ''}。`
    if (people.canPick) return '選好驗收人，送出後會通知對方。'
  }
  if (sendsBack(m) && assignee) return `會退回給負責人「${assignee}」。`
  return `送出後狀態會變成「${m.action.to.name}」。`
}

// ---- 歷程的標籤 ----

/** 歷程只記狀態的名稱，用流程檔對回分類；流程改過名字的舊紀錄會對不到。 */
export function categoryFinder(states: readonly S['State'][]): (name: string) => Category | undefined {
  const found = new Map(states.map((s) => [s.name, s.category]))
  return (name) => found.get(name)
}

/** category 是標籤的顏色，沒有就是中性的。 */
export function eventTag(e: S['Event'], categoryOf: (name: string) => Category | undefined): {text: string; category?: Category} {
  switch (e.kind) {
    case 'created':
      return {text: '開單'}
    case 'commented':
      return {text: '進度回覆'}
    case 'edited':
      return {text: '修改'}
    case 'file_added':
    case 'file_removed':
      return {text: '附件'}
    case 'linked':
    case 'unlinked':
      return {text: '關聯'}
    case 'moved': {
      const [from, to] = [categoryOf(e.from), categoryOf(e.to)]
      if (to === 'review' && from !== 'review') return {text: '送驗', category: to}
      if (from === 'review' && to === 'returned') return {text: '退回', category: to}
      if (from === 'review' && to === 'closed') return {text: '驗收通過', category: to}
      return {text: e.action, category: to}
    }
  }
}

/** 「送驗與驗收」要留下的：進了驗收，或從驗收出來。 */
export const isReviewEvent = (e: S['Event'], categoryOf: (name: string) => Category | undefined): boolean =>
  e.kind === 'moved' && (categoryOf(e.from) === 'review' || categoryOf(e.to) === 'review')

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
