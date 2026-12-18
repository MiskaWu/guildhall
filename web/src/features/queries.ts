import {MutationCache, QueryCache, QueryClient, useQuery} from '@tanstack/react-query'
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
