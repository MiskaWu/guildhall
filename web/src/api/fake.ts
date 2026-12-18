import {resolveBranding} from '../core/branding.ts'
import {dateRangeError} from '../core/search.ts'
import {isDocId} from '../core/docId.ts'
import {ApiError, problemError} from './client.ts'
import type {Api, Page, Result, SearchResult, Sharing, Version} from './types.ts'

// 假資料：testdata/ 的情境。小明 2026-11-18 在 Discord #玩法設計分享第 1 版（8 枚），
// 小芳 2026-12-02 在 NAS 放第 2 版（12 枚）。收錄時間故意和分享日期不同天。
type StoredVersion = Version & {rawUrl: string}
type StoredDoc = {
  id: string
  versions: StoredVersion[]
  sharings: Sharing[]
  missing: boolean
  restored: boolean
  revoked: boolean
  checked: string | null
}

const dataUrl = (text: string) => 'data:text/markdown;charset=utf-8,' + encodeURIComponent(text)
const V1 = '# 升星規格 v1\n\nHERO_07 從二星升到三星需要 8 枚碎片。\n'
const V2 = '# 升星規格 v2\n\nHERO_07 從二星升到三星需要 12 枚碎片，改為在營地確認。\n'
const digestOf = (s: string) => {
  let h = 0x811c9dc5
  for (const ch of s) h = Math.imul(h ^ ch.codePointAt(0)!, 0x01000193) >>> 0
  return h.toString(16).padStart(8, '0').repeat(8)
}
const version = (n: number, title: string, author: string, name: string, text: string, captured: string, rawUrl: string): StoredVersion => ({
  n, digest: digestOf(name + text + n), title, author, name, text, captured, rawUrl,
})

function seed(): StoredDoc[] {
  return [
    {
      id: 'hero',
      versions: [
        version(1, '角色升星設計', '企劃甲', 'hero.md', V1, '2026-11-19T02:10:00Z', dataUrl(V1)),
        version(2, '角色升星設計', '企劃甲', 'hero.md', V2, '2026-12-03T01:20:00Z', dataUrl(V2)),
      ],
      sharings: [
        {group: '企劃組', source: 'discord', channel: '玩法設計', sharedBy: '小明', sharedOn: '2026-11-18', url: 'https://example.invalid/discord/messages/1', version: 1, recorded: '2026-11-19T02:10:00Z'},
        {group: '企劃組', source: 'nas', channel: '企劃目錄', sharedBy: '小芳', sharedOn: '2026-12-02', url: 'https://example.invalid/nas/planning/hero.md', version: 2, recorded: '2026-12-03T01:20:00Z'},
      ],
      missing: false, restored: false, revoked: false, checked: '2026-12-03T01:20:00Z',
    },
    {
      // 來源已失效，但最後一份副本還能讀。
      id: 'balance',
      versions: [version(1, '平衡數值表', '企劃乙', 'balance.xlsx', '等級 碎片 1 12', '2026-12-06T03:00:00Z', 'data:application/octet-stream;base64,')],
      sharings: [{group: '企劃組', source: 'nas', channel: '企劃目錄', sharedBy: '小芳', sharedOn: '2026-12-05', url: '', version: 1, recorded: '2026-12-06T03:00:00Z'}],
      missing: true, restored: false, revoked: false, checked: '2026-12-08T00:00:00Z',
    },
    {
      // 被撤下後又恢復授權，歷史待重新確認。
      id: 'legacy',
      versions: [version(1, '舊任務表', '企劃丙', 'quests.md', '# 舊任務表\n\n已停用的任務清單。\n', '2026-11-26T05:00:00Z', dataUrl('# 舊任務表\n'))],
      sharings: [{group: '企劃組', source: 'discord', channel: '玩法設計', sharedBy: '小芳', sharedOn: '2026-11-25', url: '', version: 1, recorded: '2026-11-26T05:00:00Z'}],
      missing: false, restored: true, revoked: false, checked: null,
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

function snippetOf(text: string, q: string): string {
  const flat = text.replace(/^#+\s*/gm, '').replace(/\s+/g, ' ').trim()
  const lower = flat.toLowerCase()
  const word = q.split(/\s+/).find((w) => w && lower.includes(w.toLowerCase()))
  const at = word ? lower.indexOf(word.toLowerCase()) : 0
  return flat.slice(Math.max(0, at - 20), Math.max(0, at - 20) + 96)
}

const latestOf = (d: StoredDoc) => Math.max(...d.versions.map((v) => v.n))
const status = (d: StoredDoc) => ({missing: d.missing, restored: d.restored, checked: d.checked})

export function createFakeApi(delayMs = 120): Api {
  const docs = seed()
  const me = {subject: 'demo', name: '示範使用者', groups: ['企劃組', '美術組'], admin: true}
  let seq = 100
  const find = (id: string) => {
    const doc = docs.find((d) => d.id === id && !d.revoked)
    if (!doc) throw problemError(404)
    return doc
  }

  return {
    async me(signal) {
      await wait(delayMs, signal)
      return me
    },
    async branding(signal) {
      await wait(delayMs, signal)
      return {name: resolveBranding(null).name, homeText: ''}
    },
    async search(query, signal) {
      await wait(delayMs, signal)
      if (dateRangeError(query)) throw problemError(400, {detail: '起始日不能晚於結束日'})
      const words = query.q.toLowerCase().split(/\s+/).filter(Boolean)
      const results: Result[] = []
      for (const doc of [...docs].sort((a, b) => a.id.localeCompare(b.id))) {
        if (doc.revoked) continue
        const matches: Result['matches'] = []
        for (const sharing of doc.sharings) {
          // 條件與關鍵字比對的是「這次分享釘住的那一版」，不是最新版。
          const v = doc.versions.find((x) => x.n === sharing.version)!
          const hay = [v.title, v.author, v.text, sharing.sharedBy, sharing.channel, sharing.source].join(' ').toLowerCase()
          if (!words.every((w) => hay.includes(w))) continue
          if (query.sharedBy && sharing.sharedBy !== query.sharedBy) continue
          if (query.source && sharing.source !== query.source) continue
          if (query.channel && sharing.channel !== query.channel) continue
          if (query.from && sharing.sharedOn < query.from) continue
          if (query.to && sharing.sharedOn > query.to) continue
          matches.push({sharing, title: v.title, author: v.author, snippet: snippetOf(v.text, query.q)})
        }
        matches.sort((a, b) => b.sharing.sharedOn.localeCompare(a.sharing.sharedOn) || b.sharing.version - a.sharing.version)
        if (matches.length) results.push({doc: doc.id, latest: latestOf(doc), ...status(doc), matches})
      }
      const out: SearchResult = {results, truncated: false}
      return out
    },
    async page(id, n, signal) {
      await wait(delayMs, signal)
      if (!isDocId(id)) throw problemError(404)
      const doc = find(id)
      const v = doc.versions.find((x) => x.n === (n ?? latestOf(doc)))
      if (!v) throw problemError(404)
      const {rawUrl: _rawUrl, ...version} = v
      void _rawUrl
      const page: Page = {doc: doc.id, version, versions: doc.versions.map((x) => x.n), sharings: doc.sharings, ...status(doc)}
      return page
    },
    rawUrl(id, n) {
      return docs.find((d) => d.id === id)?.versions.find((v) => v.n === n)?.rawUrl ?? ''
    },
    async capture(input, signal) {
      await wait(delayMs, signal)
      if (!me.groups.includes(input.group)) throw problemError(403, {detail: '你不在這個群組'})
      if (input.doc && !isDocId(input.doc)) throw problemError(422, {detail: '文件編號格式不對'})
      const text = /\.(md|txt)$/i.test(input.file.name) || input.file.type.startsWith('text/') ? await input.file.text() : ''
      const existing = input.doc ? docs.find((d) => d.id === input.doc) : undefined
      if (existing?.revoked) throw problemError(409)
      const doc: StoredDoc = existing ?? {id: input.doc ?? 'doc-' + ++seq, versions: [], sharings: [], missing: false, restored: false, revoked: false, checked: null}
      if (!existing) docs.push(doc)
      const last = doc.versions[doc.versions.length - 1]
      const digest = digestOf(input.file.name + text + input.file.size)
      const same = last !== undefined && last.digest === digest
      const now = new Date().toISOString()
      let pinned = last
      if (!pinned || !same) {
        const rawUrl = typeof URL.createObjectURL === 'function' ? URL.createObjectURL(input.file) : ''
        pinned = {n: doc.versions.length + 1, digest, title: input.title || input.file.name, author: input.author ?? '', name: input.file.name, text, captured: now, rawUrl}
        doc.versions.push(pinned)
      }
      doc.checked = now
      doc.sharings.push({group: input.group, source: input.source, channel: input.channel ?? '', sharedBy: input.sharedBy || me.name, sharedOn: input.sharedOn, url: input.url ?? '', version: pinned.n, recorded: now})
      return {doc: doc.id, version: pinned.n, created: !same}
    },
    async setAccess(id, allowed, signal) {
      await wait(delayMs, signal)
      if (!me.admin) throw new ApiError(403, 'http_403', '沒有權限做這件事')
      const doc = docs.find((d) => d.id === id)
      if (!doc) throw problemError(404)
      if (!allowed) doc.revoked = true
      else if (doc.revoked) {
        doc.revoked = false
        doc.restored = true
      }
    },
  }
}
