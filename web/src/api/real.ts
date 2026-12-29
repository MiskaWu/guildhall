import createClient from 'openapi-fetch'
import {call} from './client.ts'
import type {operations, paths} from './schema.gen.ts'
import {makeRealTracker} from './tracker/real.ts'
import type {Api, CaptureInput, SearchParams} from './types.ts'

const enc = encodeURIComponent

type CaptureMeta = Omit<CaptureInput, 'file'>

/** 契約是 multipart；空字串的選填欄位不送。 */
export function captureForm(meta: CaptureMeta, file: File): FormData {
  const form = new FormData()
  form.set('file', file)
  for (const [key, value] of Object.entries(meta)) if (value) form.set(key, String(value))
  return form
}

type SearchQueryParams = NonNullable<operations['search']['parameters']['query']>

/** 空字串的條件不送。 */
function nonEmpty(q: SearchParams): SearchQueryParams {
  const out: SearchQueryParams = {}
  if (q.q) out.q = q.q
  if (q.source) out.source = q.source
  if (q.channel) out.channel = q.channel
  if (q.sharedBy) out.sharedBy = q.sharedBy
  if (q.from) out.from = q.from
  if (q.to) out.to = q.to
  return out
}

export function makeRealApi(fetchImpl?: typeof fetch): Api {
  const http = createClient<paths>({
    baseUrl: globalThis.location?.origin ?? 'http://localhost',
    ...(fetchImpl ? {fetch: fetchImpl} : {}),
  })
  return {
    me: (signal) => call(() => http.GET('/api/me', {signal})),
    branding: (signal) => call(() => http.GET('/api/branding', {signal})),
    health: (signal) => call(() => http.GET('/healthz', {signal})),
    search: (query, signal) => call(() => http.GET('/api/search', {params: {query: nonEmpty(query)}, signal})),
    page: (id, version, signal) =>
      call(() =>
        version === null
          ? http.GET('/api/docs/{id}', {params: {path: {id}}, signal})
          : http.GET('/api/docs/{id}/versions/{n}', {params: {path: {id, n: version}}, signal}),
      ),
    sheets: (id, n, signal) => call(() => http.GET('/api/docs/{id}/versions/{n}/sheets', {params: {path: {id, n}}, signal})),
    slides: (id, n, signal) => call(() => http.GET('/api/docs/{id}/versions/{n}/slides', {params: {path: {id, n}}, signal})),
    preview: (id, n, signal) => call(() => http.GET('/api/docs/{id}/versions/{n}/slides/preview', {params: {path: {id, n}}, parseAs: 'arrayBuffer', signal})),
    rawUrl: (id, n) => `/api/docs/${enc(id)}/versions/${n}/raw`,
    pictureUrl: (id, n, i) => `/api/docs/${enc(id)}/versions/${n}/pictures/${i}`,
    capture: ({file, ...meta}, signal) =>
      call(() =>
        http.POST('/api/captures', {
          // 型別上 file 是 string，所以 body 放檔名，bodySerializer 再換成實際檔案組 multipart。
          body: {...meta, file: file.name},
          bodySerializer: () => captureForm(meta, file),
          signal,
        }),
      ),
    captureLink: (body, signal) => call(() => http.POST('/api/captures/link', {body, signal})),
    refetch: (id, body, signal) => call(() => http.POST('/api/docs/{id}/refetch', {params: {path: {id}}, body, signal})),
    setAccess: async (id, allowed, signal) => {
      await call(() => http.PUT('/api/docs/{id}/access', {params: {path: {id}}, body: {allowed}, signal}))
    },
    setSharedBy: async (id, sharing, sharedBy, signal) => {
      await call(() => http.PUT('/api/docs/{id}/sharings/{sharing}/shared-by', {params: {path: {id, sharing}}, body: {sharedBy}, signal}))
    },
    links: async (signal) => (await call(() => http.GET('/api/discord/links', {signal}))).links,
    linkTicket: (ticket, signal) => call(() => http.GET('/api/discord/ticket', {params: {query: {ticket}}, signal})),
    startLink: (ticket, signal) => call(() => http.POST('/api/discord/links', {body: {ticket}, signal})),
    unlink: async (signal) => {
      await call(() => http.DELETE('/api/discord/links', {signal}))
    },
    logout: async (signal) => {
      await call(() => http.POST('/auth/logout', {signal}))
    },
    tracker: makeRealTracker(fetchImpl),
  }
}

export const realApi: Api = makeRealApi()
