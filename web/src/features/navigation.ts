/** 整頁導向（登入、登出）。獨立成一個函式，測試才換得掉。 */
export function navigateTo(url: string): void {
  window.location.assign(url)
}
