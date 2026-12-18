// 任何一個請求回 401 都會走到這裡；導向登入或提示由 Layout 決定，api 層不管。
type Listener = () => void
const listeners = new Set<Listener>()

export function onUnauthenticated(fn: Listener): () => void {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}

export function notifyUnauthenticated(): void {
  for (const fn of [...listeners]) fn()
}
