// 連結 Discord 帳號那一頁的網址參數與說明文字。結果有哪幾種由契約決定（LinkResult），少寫一種會編譯不過。
import type {components} from '../api/schema.gen.ts'
import {asText} from './search.ts'

export type LinkResult = components['schemas']['LinkResult']

export const linkResults: Record<LinkResult, {ok: boolean; text: string}> = {
  linked: {ok: true, text: '連好了。回到 Discord，對剛才那則訊息再按一次收錄。'},
  'other-person': {ok: false, text: '沒有連結：剛才登入的帳號和按確認的人不是同一個。請用同一個帳號再做一次。'},
  taken: {ok: false, text: '沒有連結：這個 Discord 帳號已經連到另一個人。如果那個 Discord 帳號是你的，請那個人先取消連結，或找管理者處理。'},
  failed: {ok: false, text: '沒有連成。請回 Discord 再按一次收錄，拿新的連結重做。'},
}

const ticketMax = 1000 // 契約 startDiscordLink 的 maxLength

/** ?ticket=<機器人給的票> 是要連結哪個 Discord 帳號；?result=<結果> 是登入後帶回來的。 */
export function parseConnectQuery(raw: Record<string, unknown>): {ticket?: string; result?: LinkResult} {
  const ticket = asText(raw.ticket)
  const result = asText(raw.result)
  return {
    ...(ticket && ticket.length <= ticketMax ? {ticket} : {}),
    ...(Object.hasOwn(linkResults, result) ? {result: result as LinkResult} : {}),
  }
}
