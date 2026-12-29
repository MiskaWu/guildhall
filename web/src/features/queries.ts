import {MutationCache, QueryCache, QueryClient, useQuery, type Query} from '@tanstack/react-query'
import {ApiError, isUnauthenticated} from '../api/index.ts'
import {resolveBranding} from '../core/branding.ts'
import {isDocId} from '../core/docId.ts'
import type {SearchQuery} from '../core/search.ts'
import {useApi} from './apiContext.tsx'
import {notifyUnauthenticated} from './authEvents.ts'
import {useSession} from './session.tsx'

export function makeQueryClient(): QueryClient {
  const onError = (error: unknown) => {
    if (isUnauthenticated(error)) notifyUnauthenticated()
  }
  return new QueryClient({
    queryCache: new QueryCache({onError}),
    mutationCache: new MutationCache({onError}),
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        // 請求本身有錯（4xx，含 401）重試也不會好；只對暫時性失敗重試一次。
        retry: (count, error) => !(error instanceof ApiError && error.status >= 400 && error.status < 500) && count < 1,
      },
    },
  })
}

// 內容類的查詢都以 ['content', 身分, …] 當 key：換了身分就是另一份快取，不會看到上一個人的資料。
export const contentKey = (subject: string, ...rest: unknown[]) => ['content', subject, ...rest] as const

/**
 * 撤下或恢復一份文件之後，讀過的文件內容全部丟掉：不在畫面上的直接刪（不能等重讀，重讀之前會先顯示舊的），
 * 還在畫面上的清空重讀。以後多了新的查詢也自動涵蓋；工單和文件無關，不動它，寫到一半的內容才不會不見。
 */
export function forgetDocs(qc: QueryClient): void {
  const docs = {queryKey: ['content'], predicate: (q: Query) => q.queryKey[2] !== 'tracker'}
  qc.removeQueries({...docs, type: 'inactive'})
  void qc.resetQueries(docs)
}

export const useMe = () => {
  const api = useApi()
  // 回到分頁時重新問一次，換了身分才看得到。
  return useQuery({queryKey: ['me'], queryFn: ({signal}) => api.me(signal), staleTime: 0})
}

export const useBranding = () => {
  const api = useApi()
  return useQuery({queryKey: ['branding'], queryFn: ({signal}) => api.branding(signal).then(resolveBranding), staleTime: Infinity})
}

/** 線上的版本。讀不到就是 undefined，畫面不顯示，也不重試、不擋頁面。 */
export const useVersion = () => {
  const api = useApi()
  return useQuery({queryKey: ['version'], queryFn: ({signal}) => api.health(signal).then((h) => h.version), staleTime: Infinity, retry: false})
}

export const useSearch = (query: SearchQuery) => {
  const api = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: contentKey(subject, 'search', query), queryFn: ({signal}) => api.search(query, signal)})
}

/** 我連結的 Discord 帳號。每次進頁面都重問：從登入回來時一定要是最新的。 */
export const useDiscordLinks = () => {
  const api = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: contentKey(subject, 'discord-links'), queryFn: ({signal}) => api.links(signal), staleTime: 0})
}

/** 機器人給的票是哪個 Discord 帳號的。 */
export const useLinkTicket = (ticket: string) => {
  const api = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: contentKey(subject, 'discord-ticket', ticket), queryFn: ({signal}) => api.linkTicket(ticket, signal), staleTime: 0})
}

/** version 為 null 時開最新版。編號格式不對就不發請求。 */
export const usePage = (id: string, version: number | null, enabled = true) => {
  const api = useApi()
  const {subject} = useSession()
  return useQuery({
    queryKey: contentKey(subject, 'page', id, version),
    queryFn: ({signal}) => api.page(id, version, signal),
    enabled: enabled && isDocId(id),
  })
}

/** 一版簡報每一張的文字；和表格一樣，同一版不會變。 */
export const useDeck = (id: string, version: number, enabled: boolean) => {
  const api = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: contentKey(subject, 'slides', id, version), queryFn: ({signal}) => api.slides(id, version, signal), enabled, staleTime: Infinity})
}

/** 一版簡報的畫面（PDF）。 */
export const usePreview = (id: string, version: number, enabled: boolean) => {
  const api = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: contentKey(subject, 'preview', id, version), queryFn: ({signal}) => api.preview(id, version, signal), enabled, staleTime: Infinity})
}

/** 一版試算表的表格。同一版的內容不會變，看過就不必再問；看不看得到由 usePage 每次確認。 */
export const useSheets = (id: string, version: number, enabled: boolean) => {
  const api = useApi()
  const {subject} = useSession()
  return useQuery({queryKey: contentKey(subject, 'sheets', id, version), queryFn: ({signal}) => api.sheets(id, version, signal), enabled, staleTime: Infinity})
}
