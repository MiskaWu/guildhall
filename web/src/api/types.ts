// 暫定型別。等 api/openapi.yaml 進 main，改成由契約產生。
import type {Branding} from '../core/branding.ts'
import type {SearchQuery} from '../core/search.ts'

export type {Branding, SearchQuery}

export type Group = {id: string; name: string}
export type Me = {id: string; name: string; groups: Group[]}

/** 一筆「分享」：誰、在哪裡、哪天分享了哪一版；收錄時間是系統記下的另一個時間。 */
export type ShareRecord = {
  id: string
  sharedBy: string
  source: string
  channel: string
  sharedAt: string // 日曆日 YYYY-MM-DD
  capturedAt: string // ISO 時間點
  version: number // 這次分享的是第幾版
  originalUrl?: string
  groupId: string
}

export type SearchHit = {
  docId: string
  title: string
  author: string // 文件作者，不是分享者
  share: ShareRecord
  latestVersion: number
  snippet: string
}
export type SearchResult = {items: SearchHit[]}

export type VersionInfo = {n: number; capturedAt: string; contentType: string; fileName: string}
export type DocDetail = {
  id: string
  title: string
  author: string
  latestVersion: number
  versions: VersionInfo[]
  shares: ShareRecord[]
}
export type DocVersion = VersionInfo & {text?: string}

export type CaptureInput = {
  file: File
  source: string
  channel: string
  sharedBy: string
  sharedAt: string
  originalUrl?: string
  groupId: string
  target: {kind: 'new'} | {kind: 'version'; docId: string}
}
export type CaptureResult = {docId: string; version: number}

export interface Api {
  me(signal?: AbortSignal): Promise<Me>
  branding(signal?: AbortSignal): Promise<Branding>
  search(query: SearchQuery, signal?: AbortSignal): Promise<SearchResult>
  doc(id: string, signal?: AbortSignal): Promise<DocDetail>
  version(id: string, n: number, signal?: AbortSignal): Promise<DocVersion>
  rawUrl(id: string, n: number): string
  capture(input: CaptureInput, signal?: AbortSignal): Promise<CaptureResult>
}
