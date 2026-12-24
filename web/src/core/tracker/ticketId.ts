/** 網址上的工單編號；不是正整數就是 null（頁面當成找不到，不發請求）。 */
export function parseTicketId(raw: string): number | null {
  const id = /^[1-9]\d*$/.test(raw) ? Number(raw) : NaN
  return Number.isSafeInteger(id) ? id : null
}
