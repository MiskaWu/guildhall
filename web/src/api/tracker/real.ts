import createClient from 'openapi-fetch'
import {call as request} from '../client.ts'
import {dailyError, fileError, linkError, personError, removeFileError, tagError, trackerError} from './errors.ts'
import type {paths} from './schema.gen.ts'
import type {TrackerApi} from './types.ts'

export function makeRealTracker(fetchImpl?: typeof fetch): TrackerApi {
  const http = createClient<paths>({
    baseUrl: globalThis.location?.origin ?? 'http://localhost',
    ...(fetchImpl ? {fetch: fetchImpl} : {}),
  })
  const call = <T>(run: Parameters<typeof request<T>>[0]) => request(run, trackerError)
  const ticket = (id: number) => ({path: {id}})
  /** 有標註的，被拒絕時要說是標註的問題。 */
  const saying = (mentions: unknown[] | undefined) => (mentions?.length ? tagError : trackerError)
  return {
    me: (signal) => call(() => http.GET('/api/tracker/me', {signal})),
    flow: async (signal) => (await call(() => http.GET('/api/tracker/flow', {signal}))).kinds,
    people: async (signal) => (await call(() => http.GET('/api/tracker/people', {signal}))).people,
    setPerson: (body, signal) => request(() => http.PUT('/api/tracker/people', {body, signal}), personError),
    home: (signal) => call(() => http.GET('/api/tracker/home', {signal})),
    counts: (signal) => call(() => http.GET('/api/tracker/counts', {signal})),
    tickets: (query, after, signal) => call(() => http.GET('/api/tracker/tickets', {params: {query: {...query, ...(after ? {after} : {})}}, signal})),
    create: (body, signal) => call(() => http.POST('/api/tracker/tickets', {body, signal})),
    ticket: (id, signal) => call(() => http.GET('/api/tracker/tickets/{id}', {params: ticket(id), signal})),
    edit: (id, body, signal) => call(() => http.PATCH('/api/tracker/tickets/{id}', {params: ticket(id), body, signal})),
    act: (id, action, body, signal) => request(() => http.POST('/api/tracker/tickets/{id}/actions/{action}', {params: {path: {id, action}}, body, signal}), saying(body.mentions)),
    comment: (id, body, signal) => request(() => http.POST('/api/tracker/tickets/{id}/comments', {params: ticket(id), body, signal}), saying(body.mentions)),
    link: (id, other, signal) => request(() => http.PUT('/api/tracker/tickets/{id}/links/{other}', {params: {path: {id, other}}, signal}), linkError),
    unlink: (id, other, signal) => request(() => http.DELETE('/api/tracker/tickets/{id}/links/{other}', {params: {path: {id, other}}, signal}), linkError),
    addFile: (id, file, signal) =>
      request(
        () =>
          http.POST('/api/tracker/tickets/{id}/files', {
            params: ticket(id),
            // 型別上 file 是 string，所以 body 放檔名，bodySerializer 再換成實際檔案組 multipart。
            body: {file: file.name},
            bodySerializer: () => {
              const form = new FormData()
              form.set('file', file)
              return form
            },
            signal,
          }),
        fileError,
      ),
    removeFile: async (file, signal) => {
      await request(() => http.DELETE('/api/tracker/files/{file}', {params: {path: {file}}, signal}), removeFileError)
    },
    fileUrl: (file) => `/api/tracker/files/${encodeURIComponent(file)}/raw`,
    notices: (signal) => call(() => http.GET('/api/tracker/notices', {signal})),
    peopleOverview: (signal) => call(() => http.GET('/api/tracker/overview/people', {signal})),
    qualityOverview: (signal) => call(() => http.GET('/api/tracker/overview/quality', {signal})),
    readNotices: async (ids, signal) => {
      await call(() => http.POST('/api/tracker/notices/read', {body: ids, signal}))
    },
    readTicket: async (id, upTo, signal) => {
      await call(() => http.POST('/api/tracker/tickets/{id}/read', {params: ticket(id), body: {upTo}, signal}))
    },
    daily: (before, signal) => request(() => http.GET('/api/tracker/daily', {params: {query: before ? {before} : {}}, signal}), dailyError),
    saveDaily: (body, signal) => request(() => http.PUT('/api/tracker/daily', {body, signal}), dailyError),
    teamDaily: (day, signal) => request(() => http.GET('/api/tracker/daily/team', {params: {query: day ? {day} : {}}, signal}), dailyError),
  }
}
