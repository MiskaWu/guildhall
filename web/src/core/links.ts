// 貼連結收錄：從貼上的文字找出連結，和收不了時要說的話。
// 哪些連結收得了只由伺服器判斷（internal/gdocs），這裡不另外寫一份規則。
import type {components} from '../api/schema.gen.ts'

export type LinkReason = components['schemas']['LinkReason']

/** 一次最多送幾個：一個一個抓，太多會等很久。 */
export const maxLinks = 30

/** 文字裡的連結，照出現的順序，同一個只留一次。連結後面緊接的中文與標點不算在內。 */
export function linksIn(text: string): string[] {
  const found = text.match(/https?:\/\/[\x21-\x7e]+/gi) ?? []
  return [...new Set(found.map((u) => u.replace(/[)\]>"'.,;:!]+$/, '')))]
}

/** 契約多一種原因而這裡沒補，編譯就過不了。 */
export const linkReasons: Record<LinkReason, string> = {
  unsupported_link: '這種連結還不收。收的是 Google 文件、試算表、簡報，和雲端硬碟裡的單一檔案；資料夾不行。',
  not_public: '不登入打不開：可能沒有開放給知道連結的人、關閉了下載，或已經刪除。可以自己下載後改用上傳檔案。',
  too_large: '檔案太大，收不了。',
  unsupported_format: '雲端硬碟裡這個檔案的格式還不收。收的是 Markdown、純文字、CSV、PPTX、XLSX。',
  unreadable: '打得開，但裡面沒有讀得出來的文字。',
  source_unavailable: 'Google 暫時沒有回應，等一下再送一次。',
}

export function isLinkReason(code: unknown): code is LinkReason {
  return typeof code === 'string' && Object.hasOwn(linkReasons, code)
}
