import {searchToParams} from '../core/search.ts'
import {request} from './client.ts'
import type {Api, CaptureInput} from './types.ts'

const enc = encodeURIComponent

export const realApi: Api = {
  me: (signal) => request('/api/me', {signal}),
  branding: (signal) => request('/api/branding', {signal}),
  search: (query, signal) => request('/api/search', {query: searchToParams(query), signal}),
  doc: (id, signal) => request(`/api/docs/${enc(id)}`, {signal}),
  version: (id, n, signal) => request(`/api/docs/${enc(id)}/versions/${n}`, {signal}),
  rawUrl: (id, n) => `/api/docs/${enc(id)}/versions/${n}/raw`,
  capture: (input, signal) => request('/api/captures', {method: 'POST', body: captureForm(input), signal}),
}

export function captureForm(input: CaptureInput): FormData {
  const form = new FormData()
  form.set('file', input.file)
  form.set('source', input.source)
  form.set('channel', input.channel)
  form.set('sharedBy', input.sharedBy)
  form.set('sharedAt', input.sharedAt)
  form.set('groupId', input.groupId)
  if (input.originalUrl) form.set('originalUrl', input.originalUrl)
  if (input.target.kind === 'version') form.set('docId', input.target.docId)
  return form
}
