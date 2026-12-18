// 收錄表單的規則：欄位驗證與預設日期。頁面只負責呈現。
import type {Source} from './sources.ts'
import {safeHttpUrl} from './url.ts'

export const maxFileBytes = 8 * 1024 * 1024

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
  else if (f.file.size > maxFileBytes) e.file = '檔案太大，上限 8 MiB'
  if (!f.group) e.group = '請選群組'
  if (!f.source) e.source = '請選來源'
  if (!/^\d{4}-\d{2}-\d{2}$/.test(f.sharedOn)) e.sharedOn = '請填分享日期'
  if (f.url && !safeHttpUrl(f.url)) e.url = '原連結要以 http:// 或 https:// 開頭'
  return e
}

/** 有填過東西就算尚未送出（日期有預設值，不算）。 */
export function isCaptureDirty(f: CaptureForm<{size: number}>): boolean {
  return !!(f.file || f.group || f.source || f.channel.trim() || f.sharedBy.trim() || f.url.trim() || f.title.trim() || f.author.trim())
}
