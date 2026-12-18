// 哪些頁面有還沒送出的內容。登入失效時，有未送出內容就先提示，不直接把人帶走。
const dirty = new Set<string>()

export function setUnsaved(key: string, value: boolean): void {
  if (value) dirty.add(key)
  else dirty.delete(key)
}

export function hasUnsaved(): boolean {
  return dirty.size > 0
}
