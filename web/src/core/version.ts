/** 這次分享釘住的版本，之後有沒有新版？ */
export function hasNewerVersion(pinned: number, latest: number): boolean {
  return pinned < latest
}

/** 搜尋結果裡每次分享的一句話：分享的是第幾版，之後還有幾版。 */
export function shareVersionLine(pinned: number, latest: number): string {
  return hasNewerVersion(pinned, latest) ? `這次分享的是第 ${pinned} 版，之後還有 ${latest - pinned} 版` : `這次分享的是第 ${pinned} 版，目前最新`
}
