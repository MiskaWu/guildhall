// 收錄表單的規則：欄位驗證與預設日期。頁面只負責呈現。
import {contract} from './contract.gen.ts'
import {stripChannelMark, type Source} from './sources.ts'
import {linksIn, maxLinks} from './links.ts'
import {safeHttpUrl} from './url.ts'

// 限制全部來自契約（contract.gen.ts 由 api/openapi.yaml 產生），不在這裡手抄。
export const maxFileBytes = contract.fileMaxBytes
const urlPattern = new RegExp(contract.capture.urlPattern)
/** 字元數（一個中文字、一個 emoji 都算一個），和後端以字元計長度的做法一致。 */
const chars = (s: string) => [...s].length

/** 誰、在哪、什麼時候分享的，給誰看：上傳檔案與貼連結共用。 */
export type SharingForm = {
  /** 群組的 id（畫面顯示名稱，送出的是 id）。 */
  group: string
  source: Source | ''
  channel: string
  sharedBy: string
  sharedOn: string
}

export type CaptureForm<F extends {size: number}> = SharingForm & {
  file: F | null
  /** 貼連結時的輸入框：一段文字，裡面有幾個連結就收幾個。 */
  links: string
  url: string
  title: string
  author: string
}

export type CaptureErrors = Partial<Record<keyof CaptureForm<{size: number}>, string>>

export function blankCapture<F extends {size: number}>(now: Date = new Date()): CaptureForm<F> {
  return {file: null, links: '', group: '', source: '', channel: '', sharedBy: '', sharedOn: localToday(now), url: '', title: '', author: ''}
}

/** 本機時區的今天（YYYY-MM-DD）。toISOString 是 UTC，台北早上八點前會落在前一天。 */
export function localToday(now: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

export type SharingRequest = {
  group: string
  source: Source
  sharedOn: string
  channel?: string
  sharedBy?: string
}

/** 送給伺服器的請求本文（檔案以外）。 */
export type CaptureRequest = SharingRequest & {
  url?: string
  title?: string
  author?: string
  doc?: string
}

export function sharingRequest(f: SharingForm): SharingRequest {
  const out: SharingRequest = {group: f.group.trim(), source: f.source as Source, sharedOn: f.sharedOn.trim()}
  const channel = stripChannelMark(f.channel)
  if (channel) out.channel = channel
  if (f.sharedBy.trim()) out.sharedBy = f.sharedBy.trim()
  return out
}

/**
 * 把表單整理成請求本文：所有文字欄去掉頭尾空白，頻道再去掉開頭的 #，空的欄位不送。
 * 驗證與送出都用這一份，「驗的」和「送的」不可能分岔（以前驗證用 trim 過的值、送出用原值，
 * 前後有空白的網址通過驗證卻被伺服器拒絕）。尚未選來源時 source 是空字串，驗證會擋下，不會送出。
 */
export function captureRequest(f: CaptureForm<unknown & {size: number}>, doc?: string): CaptureRequest {
  const t = (v: string) => v.trim()
  const out: CaptureRequest = sharingRequest(f)
  if (t(f.url)) out.url = t(f.url)
  if (t(f.title)) out.title = t(f.title)
  if (t(f.author)) out.author = t(f.author)
  if (doc) out.doc = doc
  return out
}

const tooLong = (value: string | undefined, max: number, name: string) => (value !== undefined && chars(value) > max ? `${name}最多 ${max} 字` : undefined)

/** 事後更正分享者時的檢查：上傳時可以留白（用自己的名字），更正時不行。 */
export function sharerError(name: string): string | null {
  const v = name.trim()
  return v ? (tooLong(v, contract.capture.sharedByMax, '分享者') ?? null) : '請填是誰分享的'
}

function validateSharing(f: SharingForm): CaptureErrors {
  const e: CaptureErrors = {}
  const req = sharingRequest(f)
  if (!req.group) e.group = '請選群組'
  if (!f.source) e.source = '請選來源'
  if (!/^\d{4}-\d{2}-\d{2}$/.test(req.sharedOn)) e.sharedOn = '請填分享日期'
  const c = tooLong(req.channel, contract.capture.channelMax, '頻道或資料夾')
  if (c) e.channel = c
  const w = tooLong(req.sharedBy, contract.capture.sharedByMax, '分享者')
  if (w) e.sharedBy = w
  return e
}

/** 貼連結時的檢查。連結收不收得了由伺服器一個一個回答。 */
export function validateLinks(f: CaptureForm<{size: number}>): CaptureErrors {
  const e = validateSharing(f)
  const n = linksIn(f.links).length
  if (n === 0) e.links = f.links.trim() ? '裡面沒有 http:// 或 https:// 開頭的連結' : '請貼上連結'
  else if (n > maxLinks) e.links = `一次最多 ${maxLinks} 個連結，現在有 ${n} 個`
  return e
}

export function validateCapture(f: CaptureForm<{size: number}>): CaptureErrors {
  const e = validateSharing(f)
  const req = captureRequest(f)
  if (!f.file) e.file = '請選一個檔案'
  else if (f.file.size === 0) e.file = '檔案是空的'
  else if (f.file.size > maxFileBytes) e.file = `檔案太大，上限 ${maxFileBytes / 1024 / 1024} MiB`
  if (req.url !== undefined) {
    if (!(urlPattern.test(req.url) && safeHttpUrl(req.url))) e.url = '原連結要以 http:// 或 https:// 開頭'
    else if (chars(req.url) > contract.capture.urlMax) e.url = `原連結最多 ${contract.capture.urlMax} 字`
  }
  const t = tooLong(req.title, contract.capture.titleMax, '標題')
  if (t) e.title = t
  const a = tooLong(req.author, contract.capture.authorMax, '文件作者')
  if (a) e.author = a
  return e
}

/** 有填過東西就算尚未送出（日期有預設值，不算）。 */
export function isCaptureDirty(f: CaptureForm<{size: number}>): boolean {
  return !!(f.file || f.links.trim() || f.group || f.source || f.channel.trim() || f.sharedBy.trim() || f.url.trim() || f.title.trim() || f.author.trim())
}
