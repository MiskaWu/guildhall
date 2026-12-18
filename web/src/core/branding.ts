import type {components} from '../api/schema.gen.ts'
import {safeLogoUrl} from './url.ts'

// 品牌由部署設定決定（/api/branding）。預設是中性外觀，不含任何組織的名稱或網址。
// 契約給名稱、標誌網址、顏色與首頁文字；沒設的欄位用中性預設。
// 顏色只接受 primary 與 accent，其他名稱一律忽略：部署設定不能藉由 colors 覆蓋畫面上任何別的 CSS 變數（含深色模式的底色）。
// 白名單的鍵來自契約產生的型別：契約多一個顏色，這裡編譯就會要求處理；少一個，這裡也會報錯。
type ContractColors = NonNullable<components['schemas']['Branding']['colors']>
export type ColorKey = keyof ContractColors
export type RawBranding = {name?: string; logoUrl?: string | null; homeText?: string; colors?: Record<string, string>}

export type Branding = {
  name: string
  logoUrl?: string
  colors: Partial<Record<ColorKey, string>>
  homeTitle: string
  homeText: string
}

export const defaultBranding: Branding = {
  name: '知識入口',
  colors: {},
  homeTitle: '找回當時分享的那一版',
  homeText: '用「誰分享、在哪裡、什麼時候」加關鍵字，找回文件分享當時的內容。',
}

// 契約的格式是 #RRGGBB（pattern ^#[0-9a-fA-F]{6}$）。
const hex = /^#[0-9a-f]{6}$/i
const allowedColors: readonly ColorKey[] = ['primary', 'accent']

export function safeColor(c: string | undefined): string | undefined {
  return c && hex.test(c.trim()) ? c.trim() : undefined
}

export function resolveBranding(raw: RawBranding | null | undefined): Branding {
  const colors: Partial<Record<ColorKey, string>> = {}
  for (const key of allowedColors) {
    const color = safeColor(raw?.colors?.[key])
    if (color) colors[key] = color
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

function rgb(color: string): [number, number, number] {
  const h = color.slice(1)
  return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)) as [number, number, number]
}

function luminance(color: string): number {
  const [r, g, b] = rgb(color).map((v) => {
    const c = v / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  }) as [number, number, number]
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

/** WCAG 對比值（1 到 21）。 */
export function contrastRatio(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number]
  return (hi + 0.05) / (lo + 0.05)
}

/** 主色上的文字用黑或白，看哪個對比高。 */
export function contrastOn(color: string): string {
  return luminance(color) > 0.179 ? '#111827' : '#ffffff'
}

const hex2 = (n: number) => Math.round(n).toString(16).padStart(2, '0')

/** 把 color 往白（深色底）或黑（淺色底）一步步推，直到在 background 上的對比達到 min（文字的 AA 是 4.5）。 */
export function readableOn(color: string, background: string, min = 4.5): string {
  if (contrastRatio(color, background) >= min) return color
  const target = luminance(background) < 0.5 ? [255, 255, 255] : [0, 0, 0]
  const from = rgb(color)
  for (let t = 0.05; t <= 1.0001; t += 0.05) {
    const mixed = '#' + from.map((v, i) => hex2(v + (target[i]! - v) * t)).join('')
    if (contrastRatio(mixed, background) >= min) return mixed
  }
  return '#' + target.map(hex2).join('')
}

// 主色拿來當「字」（連結、標示）時要和底色有足夠對比；拿來當按鈕底色時照原樣。底色取各自模式裡最亮／最暗的那一層。
const lightWorstBackground = '#eff0f2'
const darkWorstBackground = '#25272c'

/**
 * 契約的 colors（只有 primary、accent）換成 CSS 變數。
 * 主色另外算兩個「當文字用」的版本，深淺色模式各一個，theme.css 依模式挑。
 */
export function brandingCssVars(b: Branding): Record<string, string> {
  const vars: Record<string, string> = {}
  const primary = b.colors.primary
  if (primary) {
    vars['--primary'] = primary
    vars['--on-primary'] = contrastOn(primary)
    vars['--primary-text-light'] = readableOn(primary, lightWorstBackground)
    vars['--primary-text-dark'] = readableOn(primary, darkWorstBackground)
  }
  if (b.colors.accent) vars['--accent'] = b.colors.accent
  return vars
}
