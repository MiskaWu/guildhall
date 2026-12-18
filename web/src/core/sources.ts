// 來源是契約的固定列舉（Source）；顯示文字由前端決定。
// 對照表寫成 Record<Source, string>：契約多一個來源而這裡沒補，編譯就過不了。
import type {components} from '../api/schema.gen.ts'

export type Source = components['schemas']['Source']

export const sourceLabels: Record<Source, string> = {
  discord: 'Discord',
  nas: 'NAS',
  drive: '雲端硬碟',
  other: '其他',
}

export const sourceList = Object.keys(sourceLabels) as Source[]

export function isSource(value: unknown): value is Source {
  return typeof value === 'string' && Object.hasOwn(sourceLabels, value)
}

export function sourceLabel(source: Source): string {
  return sourceLabels[source]
}

/** 「Discord #玩法設計」：來源名稱加頻道或資料夾；沒有頻道就只有來源名稱。 */
export function placeLabel(source: Source, channel: string): string {
  return channel ? `${sourceLabels[source]} #${channel}` : sourceLabels[source]
}
