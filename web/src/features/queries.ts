import {QueryClient, useQuery} from '@tanstack/react-query'
import {api, ApiError} from '../api/index.ts'
import {resolveBranding} from '../core/branding.ts'
import {isDocId} from '../core/docId.ts'
import type {SearchQuery} from '../core/search.ts'

export function makeQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        // 請求本身有錯（4xx）重試也不會好；只對暫時性失敗重試一次。
        retry: (count, error) => !(error instanceof ApiError && error.status >= 400 && error.status < 500) && count < 1,
      },
    },
  })
}

export const useMe = () => useQuery({queryKey: ['me'], queryFn: ({signal}) => api.me(signal)})

export const useBranding = () =>
  useQuery({queryKey: ['branding'], queryFn: ({signal}) => api.branding(signal).then(resolveBranding), staleTime: Infinity})

export const useSearch = (query: SearchQuery) =>
  useQuery({queryKey: ['search', query], queryFn: ({signal}) => api.search(query, signal)})

/** version 為 null 時開最新版。編號格式不對就不發請求。 */
export const usePage = (id: string, version: number | null) =>
  useQuery({queryKey: ['page', id, version], queryFn: ({signal}) => api.page(id, version, signal), enabled: isDocId(id)})
