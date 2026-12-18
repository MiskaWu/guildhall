// 「來源失效」與「已恢復待確認」是兩個獨立旗標，可以同時成立，畫面分開呈現；兩個都沒有就只有「收錄副本」。
export type Status = {missing: boolean; restored: boolean; checked: string | null}
export type StatusKind = 'ok' | 'missing' | 'restored'
export type StatusNote = {kind: StatusKind; label: string; detail: string}

const notes: Record<StatusKind, Omit<StatusNote, 'kind'>> = {
  // 系統不會去檢查原連結還開不開得了，所以「正常」只表示沒有人回報過問題；標籤與說明只講系統確實知道的事：這是收錄時的副本。
  ok: {label: '收錄副本', detail: '這是收錄時留下的副本，原處之後若改動，這裡不會跟著變。'},
  missing: {label: '來源失效', detail: '原連結已經打不開。下面是收錄時留下的副本，內容和分享當時相同。'},
  restored: {label: '已恢復待確認', detail: '這份文件曾被撤下，最近恢復開放。管理者重新確認前，內容先當參考。'},
}

/** 每個成立的旗標一條說明；兩個旗標都沒有時只有「正常」。 */
export function statusNotes(s: Pick<Status, 'missing' | 'restored'>): StatusNote[] {
  const kinds: StatusKind[] = []
  if (s.missing) kinds.push('missing')
  if (s.restored) kinds.push('restored')
  if (!kinds.length) kinds.push('ok')
  return kinds.map((kind) => ({kind, ...notes[kind]}))
}
