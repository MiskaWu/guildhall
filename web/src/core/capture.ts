// 收錄表單的規則：欄位驗證與預設日期。頁面只負責呈現。
import {contract} from './contract.gen.ts'
import type {Source} from './sources.ts'
import {safeHttpUrl} from './url.ts'

// 限制全部來自契約（contract.gen.ts 由 api/openapi.yaml 產生），不在這裡手抄。
export const maxFileBytes = contract.fileMaxBytes
const urlPattern = new RegExp(contract.capture.urlPattern)
/** 字元數（一個中文字、一個 emoji 都算一個），和後端以字元計長度的做法一致。 */
const chars = (s: string) => [...s].length

export type CaptureForm<F extends {size: number}> = {
  file: F | null
  /** 群組的 id（畫面顯示名稱，送出的是 id）。 */
  group: string
  source: Source | ''
  channel: string
  sharedBy: string
  sharedOn: string
  url: string
  title: string
  author: string
}

export type CaptureErrors = Partial<Record<keyof CaptureForm<{size: number}>, string>>

export function blankCapture<F extends {size: number}>(now: Date = new Date()): CaptureForm<F> {
  return {file: null, group: '', source: '', channel: '', sharedBy: '', sharedOn: localToday(now), url: '', title: '', author: ''}
}

/** 本機時區的今天（YYYY-MM-DD）。toISOString 是 UTC，台北早上八點前會落在前一天。 */
export function localToday(now: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

export function validateCapture(f: CaptureForm<{size: number}>): CaptureErrors {
  const e: CaptureErrors = {}
  if (!f.file) e.file = '請選一個檔案'
  else if (f.file.size === 0) e.file = '檔案是空的'
  else if (f.file.size > maxFileBytes) e.file = `檔案太大，上限 ${maxFileBytes / 1024 / 1024} MiB`
  if (!f.group) e.group = '請選群組'
  if (!f.source) e.source = '請選來源'
  if (!/^\d{4}-\d{2}-\d{2}$/.test(f.sharedOn)) e.sharedOn = '請填分享日期'
  const url = f.url.trim()
  if (url && !(urlPattern.test(url) && safeHttpUrl(url))) e.url = '原連結要以 http:// 或 https:// 開頭'
  else if (chars(url) > contract.capture.urlMax) e.url = `原連結最多 ${contract.capture.urlMax} 字`
  const tooLong = (value: string, max: number, name: string) => (chars(value.trim()) > max ? `${name}最多 ${max} 字` : undefined)
  const t = tooLong(f.title, contract.capture.titleMax, '標題')
  if (t) e.title = t
  const a = tooLong(f.author, contract.capture.authorMax, '文件作者')
  if (a) e.author = a
  const c = tooLong(f.channel, contract.capture.channelMax, '頻道或資料夾')
  if (c) e.channel = c
  const w = tooLong(f.sharedBy, contract.capture.sharedByMax, '分享者')
  if (w) e.sharedBy = w
  return e
}

/** 有填過東西就算尚未送出（日期有預設值，不算）。 */
export function isCaptureDirty(f: CaptureForm<{size: number}>): boolean {
  return !!(f.file || f.group || f.source || f.channel.trim() || f.sharedBy.trim() || f.url.trim() || f.title.trim() || f.author.trim())
}
