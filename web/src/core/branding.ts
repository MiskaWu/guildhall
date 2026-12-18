// 品牌由部署設定決定（/api/branding）。預設是中性外觀，不含任何組織的名稱或網址。
// 契約給名稱、標誌網址、顏色與首頁文字；沒設的欄位用中性預設。
export type RawBranding = {name?: string; logoUrl?: string | null; homeText?: string; colors?: Record<string, string>}

export type Branding = {
  name: string
  logoUrl?: string
  colors: Record<string, string>
  homeTitle: string
  homeText: string
}

export const defaultBranding: Branding = {
  name: '知識入口',
  colors: {},
  homeTitle: '找回當時分享的那一版',
  homeText: '用「誰分享、在哪裡、什麼時候」加關鍵字，找回文件分享當時的內容。',
}

const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i
const propName = /^[a-z][a-z0-9-]{0,31}$/

export function safeColor(c: string | undefined): string | undefined {
  return c && hex.test(c.trim()) ? c.trim() : undefined
}

/** 只放行站內路徑與 http(s)，擋掉 javascript: 之類的網址。 */
export function safeLogoUrl(u: string | null | undefined): string | undefined {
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

export function resolveBranding(raw: RawBranding | null | undefined): Branding {
  const colors: Record<string, string> = {}
  for (const [key, value] of Object.entries(raw?.colors ?? {})) {
    const color = safeColor(value)
    if (propName.test(key) && color) colors[key] = color
  }
  const out: Branding = {
    ...defaultBranding,
    name: raw?.name?.trim() || defaultBranding.name,
    homeText: raw?.homeText?.trim() || defaultBranding.homeText,
    colors,
  }
  const logo = safeLogoUrl(raw?.logoUrl)
  if (logo) out.logoUrl = logo
  return out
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

/** 契約的 colors 是不帶 -- 的 CSS 自訂屬性名稱；theme.css 的 --color-* 會讀 --primary、--accent。 */
export function brandingCssVars(b: Branding): Record<string, string> {
  const vars: Record<string, string> = {}
  for (const [key, value] of Object.entries(b.colors)) vars['--' + key] = value
  const primary = b.colors.primary
  if (primary) vars['--on-primary'] = contrastOn(primary)
  return vars
}
