// 「來源失效」與「已恢復待確認」是兩個獨立旗標，可以同時成立，畫面分開呈現。
export type Status = {missing: boolean; restored: boolean; checked: string | null}
export type StatusNote = {kind: 'missing' | 'restored'; label: string; detail: string}

export function statusNotes(s: Pick<Status, 'missing' | 'restored'>): StatusNote[] {
  const notes: StatusNote[] = []
  if (s.missing) notes.push({kind: 'missing', label: '來源已失效', detail: '原文件在來源端找不到了，這裡留著最後一份副本。'})
  if (s.restored) notes.push({kind: 'restored', label: '授權已恢復，待重新確認', detail: '這份文件被撤下過，保留的歷史還沒有重新確認。'})
  return notes
}
