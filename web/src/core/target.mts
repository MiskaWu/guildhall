
type Anchor =
  | { kind: 'page', page: number }
  | { kind: 'cell', sheetId: string, cell: string }

export type DocumentTarget =
  | { documentId: string, versionId?: never, anchor?: never }
  | { documentId: string, versionId: string, anchor?: Anchor }

export function documentLink(target: DocumentTarget): string {
  const { documentId, versionId, anchor } = target
  if (documentId === '.' || documentId === '..') throw new Error('文件 ID 不得是相對路徑')
  if (!documentId.trim() || (versionId !== undefined && !versionId.trim())) {
    throw new Error('缺少文件或版本 ID')
  }
  if (anchor && !versionId) throw new Error('定位時需要固定版本')
  const query = new URLSearchParams()
  if (versionId) query.set('v', versionId)
  if (anchor?.kind === 'page') {
    if (!Number.isSafeInteger(anchor.page) || anchor.page < 1) {
      throw new Error('頁碼必須是正整數')
    }
    query.set('page', String(anchor.page))
  } else if (anchor?.kind === 'cell') {
    if (!anchor.sheetId.trim() || !/^[A-Z]+[1-9][0-9]*$/i.test(anchor.cell)) {
      throw new Error('請指定工作表與單一 A1 儲存格')
    }
    query.set('sheet', anchor.sheetId)
    query.set('cell', anchor.cell.toUpperCase())
  }
  const params = query.toString()
  return '/docs/' + encodeURIComponent(documentId) + (params ? '?' + params : '')
}
