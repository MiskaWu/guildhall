/** 這次分享釘住的版本，之後有沒有新版？ */
export function hasNewerVersion(pinned: number, latest: number): boolean {
  return pinned < latest
}
