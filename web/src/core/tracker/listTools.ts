// 清單上方的四個數字、排序，以及通知面板的合併。條件本身的規則在 listQuery.ts，數字與排序由伺服器算。
import type {components} from '../../api/tracker/schema.gen.ts'
import type {ListQuery} from './listQuery.ts'
import {changeQuery} from './lists.ts'

type S = components['schemas']

/** 四個數字，順序就是畫面上的順序。待驗收本來就有「分類」這個條件，不另外做一種。 */
export const cards = [
  {key: 'open', title: '未完成', query: {scope: 'open'}},
  {key: 'review', title: '待驗收', query: {category: 'review'}},
  {key: 'late', title: '逾期', query: {scope: 'late'}},
  {key: 'severe', title: 'V／S 未結案', query: {scope: 'severe'}},
] as const satisfies readonly {key: string; title: string; query: ListQuery}[]
export type CardKey = (typeof cards)[number]['key']

/** 現在套用的是哪一個數字。 */
export const activeCard = ({scope, category}: ListQuery): CardKey | undefined => (scope ? cards.find((c) => c.key === scope)?.key : category === 'review' ? 'review' : undefined)

/** 按下數字：換成它；已經是它就拿掉。分類和狀態跟它說的是同一件事，一起換掉，其他條件留著。 */
export const toggleCard = (query: ListQuery, key: CardKey): ListQuery =>
  changeQuery(query, {scope: '', category: '', state: '', ...(activeCard(query) === key ? {} : cards.find((c) => c.key === key)!.query)})

export const scopeLabels: Record<S['Scope'], string> = {open: '只看未完成', late: '只看逾期', severe: '只看 V／S 級未結案', soon: '只看三天內到期'}

export type SortKey = Exclude<S['Sort'], `-${string}`>

/** 可以排序的欄位，順序同清單的欄位；up、down 是兩個方向的白話。沒有值的單兩個方向都在最後。 */
export const sortColumns: readonly {key: SortKey; title: string; up: string; down: string}[] = [
  {key: 'kind', title: '類型', up: '照類型順序', down: '類型順序倒過來'},
  {key: 'number', title: '工單', up: '編號小到大', down: '編號大到小'},
  {key: 'state', title: '狀態', up: '照流程順序', down: '流程順序倒過來'},
  {key: 'assignee', title: '負責人', up: '照名稱順序', down: '名稱順序倒過來'},
  {key: 'reviewer', title: '驗收人', up: '照名稱順序', down: '名稱順序倒過來'},
  {key: 'priority', title: '優先順序', up: '高到低', down: '低到高'},
  {key: 'due', title: '期限', up: '近到遠', down: '遠到近'},
]
export const usualOrder = '最近更新的在前'

/** 這一欄現在往哪個方向排。 */
export const directionOf = (sort: S['Sort'] | undefined, key: SortKey): 'up' | 'down' | undefined => (sort === key ? 'up' : sort === `-${key}` ? 'down' : undefined)

/** 按欄位標題：第一次順著排，第二次倒過來，第三次回到預設（空字串）。 */
export function nextSort(sort: S['Sort'] | undefined, key: SortKey): S['Sort'] | '' {
  const now = directionOf(sort, key)
  return now === 'up' ? `-${key}` : now === 'down' ? '' : key
}

/** 欄位標題要讀給人聽的話：現在怎麼排、再按一下會怎樣。 */
export function sortHint({title, up, down, key}: (typeof sortColumns)[number], sort: S['Sort'] | undefined): string {
  const now = directionOf(sort, key)
  if (now === 'up') return `${title}，目前${up}，再按一下改成${down}`
  if (now === 'down') return `${title}，目前${down}，再按一下回到預設`
  return `${title}，按一下排序：${up}`
}

/** 手機的「排序」選單。 */
export const sortOptions: readonly {value: S['Sort']; label: string}[] = sortColumns.flatMap(({key, title, up, down}) => [
  {value: key, label: `${title}：${up}`},
  {value: `-${key}` as const, label: `${title}：${down}`},
])

/** 同一張單的通知合成一則，照最新的那一則排。upTo 是裡面最新的事件，標已讀時到它為止。 */
/** mentioned：還沒看的裡面有人提到我，而列上寫的是更新的另一件事。 */
export type NoticeGroup = {latest: S['Notice']; count: number; unread: number; upTo: number; mentioned: boolean}
export function groupNotices(notices: readonly S['Notice'][]): NoticeGroup[] {
  const groups = new Map<string, NoticeGroup>()
  for (const n of notices) {
    const key = n.ticket === null ? `notice ${n.id}` : `ticket ${n.ticket}` // 日報的通知各自一則
    const g = groups.get(key) ?? {latest: n, count: 0, unread: 0, upTo: 0, mentioned: false}
    const [latest, other] = n.id > g.latest.id ? [n, g.latest] : [g.latest, n]
    groups.set(key, {
      latest,
      mentioned: latest.reason !== 'mention' && (g.mentioned || (other.reason === 'mention' && !other.read)),
      count: g.count + 1,
      unread: g.unread + (n.read ? 0 : 1),
      upTo: Math.max(g.upTo, n.event?.id ?? 0),
    })
  }
  return [...groups.values()].sort((a, b) => b.latest.id - a.latest.id)
}

/** 合併之後說有幾則：只有一則就不用說。 */
export const groupSize = ({count, unread, mentioned}: Pick<NoticeGroup, 'count' | 'unread' | 'mentioned'>): string =>
  count < 2 ? '' : [`共 ${count} 則`, ...(unread && unread < count ? [`${unread} 則未讀`] : []), ...(mentioned ? ['有人提到你'] : [])].join('，')
