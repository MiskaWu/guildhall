// 分享日期是日曆日（YYYY-MM-DD），收錄時間是時間點（ISO）；兩者分開格式化，不互相轉換。
export function formatShareDate(date: string): string {
  return date
}

export function formatCapturedAt(iso: string, timeZone?: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const parts = new Intl.DateTimeFormat('sv-SE', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(d)
  return parts
}
