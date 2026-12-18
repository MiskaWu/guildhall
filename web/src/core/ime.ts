type KeyLike = {key: string; isComposing: boolean; keyCode?: number}

/**
 * 這個按鍵是不是輸入法在用。組字中 isComposing 為 true；部分瀏覽器（Safari）在組字結束
 * 那一次 keydown 已把 isComposing 設回 false，但 keyCode 仍是 229。
 */
export function isImeKey(e: KeyLike): boolean {
  return e.isComposing || e.keyCode === 229
}

/** 組字中按 Enter 是確認候選字，不是送出。 */
export function shouldSubmitOnEnter(e: KeyLike): boolean {
  return e.key === 'Enter' && !isImeKey(e)
}

/**
 * 組字中按 Escape 是取消組字，不能讓瀏覽器順便清空整個欄位
 * （Chromium 的 type=search 欄位按 Escape 會清空）。
 */
export function shouldBlockEscape(e: KeyLike): boolean {
  return e.key === 'Escape' && isImeKey(e)
}
