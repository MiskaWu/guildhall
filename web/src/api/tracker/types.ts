// 型別來自 api/tracker.yaml（schema.gen.ts 由 `pnpm run gen:api` 產生，不手改）。
import type {ListQuery} from '../../core/tracker/listQuery.ts'
import type {components, operations} from './schema.gen.ts'

type S = components['schemas']
type Ok<K extends keyof operations, C extends number> = operations[K]['responses'] extends Record<C, {content: {'application/json': infer T}}> ? T : never
type Body<K extends keyof operations> = operations[K] extends {requestBody: {content: {'application/json': infer T}}} ? T : never

export type TrackerKind = S['Kind']
export type TrackerRole = S['Role']
export type TrackerWho = S['Who']
export type TrackerPerson = S['Person']
export type TrackerState = S['State']
export type TrackerTurn = S['Turn']
export type TrackerAction = S['Action']
export type TrackerField = S['Field']
export type TrackerNeed = S['Need']
export type TrackerFields = S['Fields']
export type TrackerFlowKind = S['FlowKind']
export type TrackerRow = S['TicketRow']
export type TrackerHomeRow = S['HomeRow']
export type TrackerTicket = S['Ticket']
export type TrackerFile = S['File']
export type TrackerEvent = S['Event']
export type TrackerNotice = S['Notice']
export type TrackerDaily = S['Daily']
export type TrackerDailyTicket = S['DailyTicket']
export type TrackerTeamEntry = S['TeamDailyEntry']
export type TrackerLink = S['Link']

export type TrackerMe = Ok<'trackerMe', 200>
export type TrackerHome = Ok<'trackerHome', 200>
export type TrackerPage = Ok<'trackerTickets', 200>
export type TrackerCounts = Ok<'trackerCounts', 200>
export type TrackerNotices = Ok<'trackerNotices', 200>
export type TrackerPeopleOverview = Ok<'trackerProgress', 200>
export type TrackerQualityOverview = Ok<'trackerQuality', 200>
export type TrackerMyDaily = Ok<'trackerDaily', 200>
export type TrackerTeamDaily = Ok<'trackerTeamDaily', 200>
export type TrackerDailyInput = Body<'trackerSaveDaily'>
export type TrackerPersonInput = Body<'trackerSetPerson'>
export type TrackerCreateInput = Body<'trackerCreate'>
export type TrackerEditInput = Body<'trackerEdit'>
export type TrackerActInput = Body<'trackerAct'>
export type TrackerCommentInput = Body<'trackerComment'>

/**
 * Team Tracker 的請求。被拒絕時丟出 ApiError：code 是契約的原因（core/tracker/reasons.ts），
 * 缺的必填在 missing，值不合法的欄位在 invalid。網站沒開這個功能時全部是 404，先看 Me.tracker。
 */
export interface TrackerApi {
  me(signal?: AbortSignal): Promise<TrackerMe>
  flow(signal?: AbortSignal): Promise<TrackerFlowKind[]>
  people(signal?: AbortSignal): Promise<TrackerPerson[]>
  setPerson(input: TrackerPersonInput, signal?: AbortSignal): Promise<TrackerPerson>
  home(signal?: AbortSignal): Promise<TrackerHome>
  /** 清單上方的四個數字，算的是全部工單。 */
  counts(signal?: AbortSignal): Promise<TrackerCounts>
  /** after 是上一頁的 next。 */
  tickets(query: ListQuery, after?: string, signal?: AbortSignal): Promise<TrackerPage>
  create(input: TrackerCreateInput, signal?: AbortSignal): Promise<TrackerTicket>
  ticket(id: number, signal?: AbortSignal): Promise<TrackerTicket>
  edit(id: number, input: TrackerEditInput, signal?: AbortSignal): Promise<TrackerTicket>
  act(id: number, action: string, input: TrackerActInput, signal?: AbortSignal): Promise<TrackerTicket>
  comment(id: number, input: TrackerCommentInput, signal?: AbortSignal): Promise<TrackerEvent>
  /** 加與移除關聯，都回 id 那張單。滿了的時候 code 是 full。 */
  link(id: number, other: number, signal?: AbortSignal): Promise<TrackerTicket>
  unlink(id: number, other: number, signal?: AbortSignal): Promise<TrackerTicket>
  /** 附件被拒絕時沒有原因代碼，訊息已經說明是太大、類型不收還是滿了。 */
  addFile(id: number, file: File, signal?: AbortSignal): Promise<TrackerFile>
  removeFile(file: string, signal?: AbortSignal): Promise<void>
  /** 圖片與影片的 src。 */
  fileUrl(file: string): string
  notices(signal?: AbortSignal): Promise<TrackerNotices>
  /** 把編號從 from（不給就是最早的）到 upTo 的通知標成已讀。 */
  readNotices(ids: {from?: number; upTo: number}, signal?: AbortSignal): Promise<void>
  /** 把這張單的通知標成已讀，到編號 upTo 的事件為止；之後才發生的還是未讀。 */
  readTicket(id: number, upTo: number, signal?: AbortSignal): Promise<void>
  /** 團隊總覽：人員進度與品質分析。 */
  peopleOverview(signal?: AbortSignal): Promise<TrackerPeopleOverview>
  qualityOverview(signal?: AbortSignal): Promise<TrackerQualityOverview>
  /** 我今天的日報與過去的；before 是上一頁的 next。日報被拒絕時，有問題的欄位在 ApiError.daily。 */
  daily(before?: string, signal?: AbortSignal): Promise<TrackerMyDaily>
  saveDaily(input: TrackerDailyInput, signal?: AbortSignal): Promise<TrackerDaily>
  /** 大家某一天已提交的日報；不給日期就是今天。 */
  teamDaily(day?: string, signal?: AbortSignal): Promise<TrackerTeamDaily>
}
