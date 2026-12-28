// 團隊總覽的資料整理（internal/tracker/port.go 規則 50 到 54）。數字都是伺服器算好的；這裡決定連到哪、怎麼說。
import type {components} from '../../api/tracker/schema.gen.ts'
import type {ListQuery} from './listQuery.ts'

type S = components['schemas']
export type ProgressRow = S['Progress']
export type RankCounts = Record<'V' | 'S' | 'A' | 'B' | 'C' | 'none', number>

/** 網址參數：?tab= 是開著的分頁，沒寫或不認得就是人員進度。 */
export const overviewTabs = [
  {key: 'people', title: '人員進度'},
  {key: 'quality', title: '品質分析'},
] as const
export type OverviewTab = (typeof overviewTabs)[number]['key']
export function parseOverviewQuery(raw: Record<string, unknown>): {tab?: OverviewTab} {
  const tab = overviewTabs.find((t) => t.key === raw.tab)?.key
  return tab ? {tab} : {}
}

export type CountKey = 'todo' | 'doing' | 'returned' | 'review' | 'dueSoon' | 'overdue'

/** 人員進度的數字欄，順序就是畫面上的順序。 */
export const progressColumns: readonly {key: CountKey; title: string; how: string}[] = [
  {key: 'todo', title: '待處理', how: '他是負責人、還沒開始做的單。'},
  {key: 'doing', title: '進行中', how: '他是負責人、正在做的單。'},
  {key: 'returned', title: '被退回', how: '他是負責人、驗收沒過或重開的單。'},
  {key: 'review', title: '等他驗收', how: '別人送驗、他是驗收人的單。'},
  {key: 'dueSoon', title: '快到期', how: '上面這些單裡，期限是今天到三天後的。'},
  {key: 'overdue', title: '已逾期', how: '上面這些單裡，期限在今天以前的。'},
]

export const longestHow = '手上每張單在目前狀態待了幾天，取最久的一張。從最後一次換狀態那天算起（台北日期），留言和改欄位不重新計算。'

/** 清單的「在誰手上」：沒有人的那一列用減號（port.go 的 Nobody）。 */
export const nobody = '-'

/** 點數字要開的清單，筆數就是那個數字（port.go 規則 34）。 */
export function progressLink(row: ProgressRow, key: CountKey): ListQuery {
  const holder = row.who?.subject ?? nobody
  return key === 'dueSoon' ? {holder, scope: 'soon'} : key === 'overdue' ? {holder, scope: 'late'} : {holder, category: key}
}

export const rankKeys = ['V', 'S', 'A', 'B', 'C', 'none'] as const

/** 等級分布上面那一句。 */
export function severeSentence({V, S}: RankCounts): string {
  return V + S ? `V／S 級還有 ${V + S} 張 Bug 沒結案（V ${V}、S ${S}）。` : 'V／S 級的 Bug 目前都結案了。'
}

/** 長條的長度，百分比；最大的那個是滿的，0 就是沒有。 */
export const share = (value: number, max: number): number => (value > 0 && max > 0 ? (value / max) * 100 : 0)

/** 週一的日期寫成「12/21 起」。 */
export const weekName = (start: string): string => `${Number(start.slice(5, 7))}/${Number(start.slice(8, 10))} 起`
