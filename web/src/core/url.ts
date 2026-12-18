// 外部網址的唯一白名單：畫面上出現的連結只能是 http(s)；標誌可以另外用站內路徑。
export function safeHttpUrl(u: string | null | undefined): string | undefined {
  if (!u) return undefined
  const s = u.trim()
  try {
    const url = new URL(s)
    return url.protocol === 'https:' || url.protocol === 'http:' ? s : undefined
  } catch {
    return undefined
  }
}

/** 站內路徑：一個斜線開頭，不能是 //host。 */
export function safeSitePath(u: string | null | undefined): string | undefined {
  if (!u) return undefined
  const s = u.trim()
  return s.startsWith('/') && !s.startsWith('//') && !s.includes('\\') ? s : undefined
}

/**
 * 標誌只能是本站路徑（契約：pattern ^/[^/\\]，頁面的 CSP 也只允許本站圖片）。
 * 外部網址、協定相對網址（//host）與反斜線一律不收；不收就不顯示標誌，不會退而顯示外部圖片。
 */
export function safeLogoUrl(u: string | null | undefined): string | undefined {
  return safeSitePath(u)
}
