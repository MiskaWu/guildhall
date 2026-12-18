import createClient from 'openapi-fetch'
import {call} from './client.ts'
import type {paths} from './schema.gen.ts'
import type {Api, CaptureInput, SearchParams} from './types.ts'

const enc = encodeURIComponent

export function captureForm(input: CaptureInput): FormData {
  const form = new FormData()
  form.set('file', input.file)
  form.set('group', input.group)
  form.set('source', input.source)
  form.set('sharedOn', input.sharedOn)
  for (const key of ['channel', 'sharedBy', 'url', 'doc', 'title', 'author'] as const) {
    const value = input[key]
    if (value) form.set(key, value)
  }
  return form
}

function nonEmpty(q: SearchParams): Partial<SearchParams> {
  return Object.fromEntries(Object.entries(q).filter(([, v]) => v !== '')) as Partial<SearchParams>
}

export function makeRealApi(fetchImpl?: typeof fetch): Api {
  const http = createClient<paths>({
    baseUrl: globalThis.location?.origin ?? 'http://localhost',
    ...(fetchImpl ? {fetch: fetchImpl} : {}),
  })
  return {
    me: (signal) => call(() => http.GET('/api/me', {signal})),
    branding: (signal) => call(() => http.GET('/api/branding', {signal})),
    search: (query, signal) => call(() => http.GET('/api/search', {params: {query: nonEmpty(query)}, signal})),
    page: (id, version, signal) =>
      call(() =>
        version === null
          ? http.GET('/api/docs/{id}', {params: {path: {id}}, signal})
          : http.GET('/api/docs/{id}/versions/{n}', {params: {path: {id, n: version}}, signal}),
      ),
    rawUrl: (id, n) => `/api/docs/${enc(id)}/versions/${n}/raw`,
    capture: (input, signal) =>
      call(() =>
        http.POST('/api/captures', {
          // 契約的欄位由 captureForm 組成 multipart；body 在這裡只是型別所需。
          body: {} as never,
          bodySerializer: () => captureForm(input),
          signal,
        }),
      ),
    setAccess: async (id, allowed, signal) => {
      await call(() => http.PUT('/api/docs/{id}/access', {params: {path: {id}}, body: {allowed}, signal}))
    },
  }
}

export const realApi: Api = makeRealApi()
