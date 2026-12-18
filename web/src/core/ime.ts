/** 組字中（中文輸入法選字）按 Enter 是確認候選字，不是送出。 */
export function shouldSubmitOnEnter(e: {key: string; isComposing: boolean; keyCode?: number}): boolean {
  if (e.key !== 'Enter') return false
  // 部分瀏覽器在組字結束的那次 keydown 已把 isComposing 設回 false，但 keyCode 仍是 229。
  return !e.isComposing && e.keyCode !== 229
}
