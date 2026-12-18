// 版本號不是連續整數：觀看者能開的版本可以有空號（中間版本分享給了別的群組）。
// 這裡的函式只用 API 給的「可開版本清單」計算，頁面不要自己 +1、−1 或相減。

/** 這次分享釘住的版本，之後有沒有新版？ */
export function hasNewerVersion(pinned: number, latest: number): boolean {
  return pinned < latest
}

/** 清單裡排在 n 之前、最靠近 n 的可開版本；沒有就是 null。 */
export function previousOpenable(openable: readonly number[], n: number): number | null {
  let best: number | null = null
  for (const v of openable) if (v < n && (best === null || v > best)) best = v
  return best
}

/** n 之後還有幾個可開的版本（看不到的版本不算）。 */
export function newerOpenableCount(openable: readonly number[], n: number): number {
  return openable.filter((v) => v > n).length
}

/** 兩版並排要看哪兩版：目前這一版與最新版；目前就是最新版時，換成它之前最近的可開版本。只有一版可開就不能並排。 */
export function comparePair(openable: readonly number[], current: number): [earlier: number, latest: number] | null {
  if (!openable.length) return null
  const latest = Math.max(...openable)
  const earlier = current < latest ? current : previousOpenable(openable, current)
  return earlier === null ? null : [earlier, latest]
}

/**
 * 搜尋結果裡每次分享的一句話。搜尋只給「最新可開的版本」，沒有可開版本清單，
 * 所以只能說「之後有新版」，不能說還有幾版（中間可能有看不到的）。
 */
export function shareVersionLine(pinned: number, latest: number): string {
  return hasNewerVersion(pinned, latest) ? `這次分享的是第 ${pinned} 版，之後有新版（最新是第 ${latest} 版）` : `這次分享的是第 ${pinned} 版，目前最新`
}
