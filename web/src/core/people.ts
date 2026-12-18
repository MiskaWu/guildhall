/** 頭像圈裡放的字：名字的第一個字（用字元切，不會把中文字或表情符號切成一半）。 */
export function initialOf(name: string): string {
  return Array.from(name.trim())[0] ?? '?'
}
