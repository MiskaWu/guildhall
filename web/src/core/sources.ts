// 來源清單暫時寫死；等後端契約有來源列表再改成由 API 提供。
export const sources = [
  {id: 'discord', label: 'Discord'},
  {id: 'nas', label: 'NAS'},
  {id: 'drive', label: '雲端硬碟'},
] as const

export function sourceLabel(id: string): string {
  return sources.find((s) => s.id === id)?.label ?? id
}
