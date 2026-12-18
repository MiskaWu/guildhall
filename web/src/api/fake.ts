import {defaultBranding} from '../core/branding.ts'
import {dateRangeError} from '../core/search.ts'
import {ApiError} from './client.ts'
import type {Api, CaptureInput, DocDetail, DocVersion, SearchHit, ShareRecord, VersionInfo} from './types.ts'

// 假資料：testdata/ 的情境。小明 2026-11-18 在 Discord #玩法設計分享第 1 版（8 枚），
// 小芳 2026-12-02 在 NAS 放第 2 版（12 枚）。收錄時間故意和分享日期不同天。
type StoredVersion = VersionInfo & {text?: string; rawUrl: string}
type StoredDoc = {id: string; title: string; author: string; versions: StoredVersion[]; shares: ShareRecord[]}

const dataUrl = (text: string) => 'data:text/markdown;charset=utf-8,' + encodeURIComponent(text)
const V1 = '# 升星規格 v1\n\nHERO_07 從二星升到三星需要 8 枚碎片。\n'
const V2 = '# 升星規格 v2\n\nHERO_07 從二星升到三星需要 12 枚碎片，改為在營地確認。\n'

function seed(): StoredDoc[] {
  return [
    {
      id: 'hero',
      title: '角色升星設計',
      author: '企劃甲',
      versions: [
        {n: 1, capturedAt: '2026-11-19T02:10:00Z', contentType: 'text/markdown', fileName: 'hero.md', text: V1, rawUrl: dataUrl(V1)},
        {n: 2, capturedAt: '2026-12-03T01:20:00Z', contentType: 'text/markdown', fileName: 'hero.md', text: V2, rawUrl: dataUrl(V2)},
      ],
      shares: [
        {id: 's1', sharedBy: '小明', source: 'discord', channel: '玩法設計', sharedAt: '2026-11-18', capturedAt: '2026-11-19T02:10:00Z', version: 1, originalUrl: 'https://example.invalid/discord/messages/1', groupId: 'g-design'},
        {id: 's2', sharedBy: '小芳', source: 'nas', channel: '企劃目錄', sharedAt: '2026-12-02', capturedAt: '2026-12-03T01:20:00Z', version: 2, originalUrl: 'https://example.invalid/nas/planning/hero.md', groupId: 'g-design'},
      ],
    },
    {
      id: 'balance',
      title: '平衡數值表',
      author: '企劃乙',
      versions: [
        {n: 1, capturedAt: '2026-12-06T03:00:00Z', contentType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', fileName: 'balance.xlsx', rawUrl: 'data:application/octet-stream;base64,'},
      ],
      shares: [
        {id: 's3', sharedBy: '小芳', source: 'nas', channel: '企劃目錄', sharedAt: '2026-12-05', capturedAt: '2026-12-06T03:00:00Z', version: 1, groupId: 'g-design'},
      ],
    },
  ]
}

function wait(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) return reject(new DOMException('aborted', 'AbortError'))
    const t = setTimeout(resolve, ms)
    signal?.addEventListener('abort', () => {
      clearTimeout(t)
      reject(new DOMException('aborted', 'AbortError'))
    })
  })
}

function snippetOf(text: string | undefined, q: string): string {
  if (!text) return ''
  const flat = text.replace(/^#+\s*/gm, '').replace(/\s+/g, ' ').trim()
  const word = q.split(/\s+/).find((w) => w && flat.toLowerCase().includes(w.toLowerCase()))
  if (!word) return flat.slice(0, 80)
  const at = flat.toLowerCase().indexOf(word.toLowerCase())
  return flat.slice(Math.max(0, at - 20), at + 60)
}

export function createFakeApi(delayMs = 120): Api {
  const docs = seed()
  let seq = 100
  const find = (id: string) => {
    const doc = docs.find((d) => d.id === id)
    if (!doc) throw new ApiError(404, 'not_found', '找不到這份文件')
    return doc
  }

  return {
    async me(signal) {
      await wait(delayMs, signal)
      return {id: 'u-demo', name: '示範使用者', groups: [{id: 'g-design', name: '企劃組'}, {id: 'g-art', name: '美術組'}]}
    },
    async branding(signal) {
      await wait(delayMs, signal)
      return {...defaultBranding}
    },
    async search(query, signal) {
      await wait(delayMs, signal)
      if (dateRangeError(query)) throw new ApiError(400, 'bad_range', '日期區間不合法')
      const words = query.q.toLowerCase().split(/\s+/).filter(Boolean)
      const items: SearchHit[] = []
      for (const doc of docs) {
        for (const share of doc.shares) {
          // 關鍵字比對的是「這次分享的那一版」，不是最新版。
          const v = doc.versions.find((x) => x.n === share.version)
          const haystack = (doc.title + ' ' + (v?.text ?? '')).toLowerCase()
          if (!words.every((w) => haystack.includes(w))) continue
          if (query.sharedBy && !share.sharedBy.includes(query.sharedBy)) continue
          if (query.source && share.source !== query.source) continue
          if (query.channel && !share.channel.includes(query.channel)) continue
          if (query.from && share.sharedAt < query.from) continue
          if (query.to && share.sharedAt > query.to) continue
          items.push({docId: doc.id, title: doc.title, author: doc.author, share, latestVersion: Math.max(...doc.versions.map((x) => x.n)), snippet: snippetOf(v?.text, query.q)})
        }
      }
      items.sort((a, b) => b.share.sharedAt.localeCompare(a.share.sharedAt))
      return {items}
    },
    async doc(id, signal) {
      await wait(delayMs, signal)
      const d = find(id)
      const detail: DocDetail = {
        id: d.id,
        title: d.title,
        author: d.author,
        latestVersion: Math.max(...d.versions.map((v) => v.n)),
        versions: d.versions.map(({n, capturedAt, contentType, fileName}) => ({n, capturedAt, contentType, fileName})),
        shares: d.shares,
      }
      return detail
    },
    async version(id, n, signal) {
      await wait(delayMs, signal)
      const v = find(id).versions.find((x) => x.n === n)
      if (!v) throw new ApiError(404, 'not_found', '找不到這個版本')
      const out: DocVersion = {n: v.n, capturedAt: v.capturedAt, contentType: v.contentType, fileName: v.fileName}
      if (v.text !== undefined) out.text = v.text
      return out
    },
    rawUrl(id, n) {
      return docs.find((d) => d.id === id)?.versions.find((v) => v.n === n)?.rawUrl ?? ''
    },
    async capture(input: CaptureInput, signal) {
      await wait(delayMs, signal)
      const isText = input.file.type.startsWith('text/') || /\.(md|txt)$/i.test(input.file.name)
      const text = isText ? await input.file.text() : undefined
      const rawUrl = typeof URL.createObjectURL === 'function' ? URL.createObjectURL(input.file) : ''
      const capturedAt = new Date().toISOString()
      const doc =
        input.target.kind === 'version'
          ? find(input.target.docId)
          : (docs[docs.push({id: 'doc-' + ++seq, title: input.file.name.replace(/\.[^.]+$/, ''), author: input.sharedBy, versions: [], shares: []}) - 1] as StoredDoc)
      const n = doc.versions.length + 1
      const version: StoredVersion = {n, capturedAt, contentType: input.file.type || 'application/octet-stream', fileName: input.file.name, rawUrl}
      if (text !== undefined) version.text = text
      doc.versions.push(version)
      const share: ShareRecord = {id: 's-' + ++seq, sharedBy: input.sharedBy, source: input.source, channel: input.channel, sharedAt: input.sharedAt, capturedAt, version: n, groupId: input.groupId}
      if (input.originalUrl) share.originalUrl = input.originalUrl
      doc.shares.push(share)
      return {docId: doc.id, version: n}
    },
  }
}
