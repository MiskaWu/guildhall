// 品牌由部署設定決定（/api/branding）。預設是中性外觀，不含任何組織的名稱或網址。
export type Branding = {
  name: string
  logoUrl?: string
  primaryColor?: string
  accentColor?: string
  homeTitle?: string
  homeText?: string
}

export const defaultBranding: Branding = {
  name: '知識入口',
  homeTitle: '找回當時分享的那一版',
  homeText: '用「誰分享、在哪裡、什麼時候」加關鍵字，找回文件分享當時的內容。',
}

const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i

export function safeColor(c: string | undefined): string | undefined {
  return c && hex.test(c.trim()) ? c.trim() : undefined
}

/** 只放行站內路徑與 http(s)，擋掉 javascript: 之類的網址。 */
export function safeLogoUrl(u: string | undefined): string | undefined {
  if (!u) return undefined
  const s = u.trim()
  if (s.startsWith('/') && !s.startsWith('//')) return s
  try {
    const url = new URL(s)
    return url.protocol === 'https:' || url.protocol === 'http:' ? s : undefined
  } catch {
    return undefined
  }
}

export function resolveBranding(raw: Partial<Branding> | null | undefined): Branding {
  const name = raw?.name?.trim()
  return {
    name: name || defaultBranding.name,
    logoUrl: safeLogoUrl(raw?.logoUrl),
    primaryColor: safeColor(raw?.primaryColor),
    accentColor: safeColor(raw?.accentColor),
    homeTitle: raw?.homeTitle?.trim() || defaultBranding.homeTitle,
    homeText: raw?.homeText?.trim() || defaultBranding.homeText,
  }
}

function luminance(color: string): number {
  let h = color.slice(1)
  if (h.length === 3) h = [...h].map((c) => c + c).join('')
  const [r, g, b] = [0, 2, 4].map((i) => {
    const c = parseInt(h.slice(i, i + 2), 16) / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  }) as [number, number, number]
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

/** 主色上的文字用黑或白，看哪個對比高。 */
export function contrastOn(color: string): string {
  return luminance(color) > 0.179 ? '#111827' : '#ffffff'
}

export function brandingCssVars(b: Branding): Record<string, string> {
  const vars: Record<string, string> = {}
  if (b.primaryColor) {
    vars['--color-primary'] = b.primaryColor
    vars['--color-on-primary'] = contrastOn(b.primaryColor)
  }
  if (b.accentColor) vars['--color-accent'] = b.accentColor
  return vars
}
