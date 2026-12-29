// 型別來自 api/openapi.yaml（schema.gen.ts 由 `pnpm run gen:api` 產生，不手改）。
import type {SearchQuery} from '../core/search.ts'
import type {components, operations} from './schema.gen.ts'
import type {TrackerApi} from './tracker/types.ts'

type S = components['schemas']
export type Branding = S['Branding']
export type Me = S['Me']
export type Health = operations['health']['responses'][200]['content']['application/json']
export type Group = S['Group']
export type Sharing = S['Sharing']
export type Result = S['Result']
export type Version = S['Version']
export type Page = S['Page']
export type Workbook = S['Workbook']
export type Deck = S['Deck']
export type Problem = S['Problem']
export type DiscordLink = S['DiscordLink']
export type SearchResult = operations['search']['responses'][200]['content']['application/json']

type CaptureBody = operations['capture']['requestBody']['content']['multipart/form-data']
/** 契約的欄位；file 在契約裡是 string（二進位），這裡換成實際的 File。 */
export type CaptureInput = Omit<CaptureBody, 'file'> & {file: File}
export type LinkInput = operations['captureLink']['requestBody']['content']['application/json']
export type LinkCaptured = operations['captureLink']['responses'][201]['content']['application/json']
export type RefetchInput = operations['refetch']['requestBody']['content']['application/json']
export type Refetched = operations['refetch']['responses'][200]['content']['application/json']
export type CaptureResult = operations['capture']['responses'][201]['content']['application/json']

export type SearchParams = SearchQuery

export interface Api {
  me(signal?: AbortSignal): Promise<Me>
  branding(signal?: AbortSignal): Promise<Branding>
  /** GET /healthz：線上是哪一版（公開，不需登入）。 */
  health(signal?: AbortSignal): Promise<Health>
  search(query: SearchParams, signal?: AbortSignal): Promise<SearchResult>
  /** version 為 null 時開最新版。 */
  page(id: string, version: number | null, signal?: AbortSignal): Promise<Page>
  /** 試算表的表格。不是試算表、或讀不出表格是 404。 */
  sheets(id: string, n: number, signal?: AbortSignal): Promise<Workbook>
  /** 簡報每一張的文字。不是簡報、或讀不出來是 404。 */
  slides(id: string, n: number, signal?: AbortSignal): Promise<Deck>
  /** 簡報轉成的 PDF，一張一頁；只有 Deck.preview 時有用。第一次要等轉檔。轉不出來是 404，轉檔的服務沒空是 503。 */
  preview(id: string, n: number, signal?: AbortSignal): Promise<ArrayBuffer>
  rawUrl(id: string, n: number): string
  /** 試算表裡的一張圖片；i 是契約 Drawing 的 picture。 */
  pictureUrl(id: string, n: number, i: number): string
  capture(input: CaptureInput, signal?: AbortSignal): Promise<CaptureResult>
  /** 收錄一個 Google 文件的連結。連結本身收不了時，ApiError.code 是契約的 LinkReason。 */
  captureLink(input: LinkInput, signal?: AbortSignal): Promise<LinkCaptured>
  /** 把這份文件的 Google 連結再抓一次；只有 Page.refetchable 時有用。抓不到時 ApiError.code 是契約的 LinkReason。 */
  refetch(id: string, input: RefetchInput, signal?: AbortSignal): Promise<Refetched>
  setAccess(id: string, allowed: boolean, signal?: AbortSignal): Promise<void>
  /** 更正一筆分享（Sharing.id）是誰分享的。那筆已經被別人改過就是 404。 */
  setSharedBy(doc: string, sharing: string, sharedBy: string, signal?: AbortSignal): Promise<void>
  /** 我連結的 Discord 帳號。 */
  links(signal?: AbortSignal): Promise<DiscordLink[]>
  /** 機器人給的票是哪個 Discord 帳號的；過期或不對是 404。 */
  linkTicket(ticket: string, signal?: AbortSignal): Promise<{handle: string}>
  /** 確認連結。回傳接下來要整頁前往的登入網址。 */
  startLink(ticket: string, signal?: AbortSignal): Promise<{location: string}>
  /** 取消我所有的 Discord 連結。 */
  unlink(signal?: AbortSignal): Promise<void>
  /** POST /auth/logout：結束伺服器端的登入。 */
  logout(signal?: AbortSignal): Promise<void>
  /** Team Tracker（工單）；契約是另一份 api/tracker.yaml。 */
  tracker: TrackerApi
}
