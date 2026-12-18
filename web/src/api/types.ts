// 型別來自 api/openapi.yaml（schema.gen.ts 由 `pnpm run gen:api` 產生，不手改）。
import type {SearchQuery} from '../core/search.ts'
import type {components, operations} from './schema.gen.ts'

type S = components['schemas']
export type Branding = S['Branding']
export type Me = S['Me']
export type Sharing = S['Sharing']
export type Result = S['Result']
export type Version = S['Version']
export type Page = S['Page']
export type Problem = S['Problem']
export type SearchResult = operations['search']['responses'][200]['content']['application/json']

export type CaptureInput = {
  file: File
  group: string
  source: string
  sharedOn: string
  channel?: string
  sharedBy?: string
  url?: string
  /** 沒給就是新文件，由伺服器指定編號。 */
  doc?: string
  title?: string
  author?: string
}
export type CaptureResult = {doc: string; version: number; created: boolean}

export type SearchParams = SearchQuery

export interface Api {
  me(signal?: AbortSignal): Promise<Me>
  branding(signal?: AbortSignal): Promise<Branding>
  search(query: SearchParams, signal?: AbortSignal): Promise<SearchResult>
  /** version 為 null 時開最新版。 */
  page(id: string, version: number | null, signal?: AbortSignal): Promise<Page>
  rawUrl(id: string, n: number): string
  capture(input: CaptureInput, signal?: AbortSignal): Promise<CaptureResult>
  setAccess(id: string, allowed: boolean, signal?: AbortSignal): Promise<void>
}
