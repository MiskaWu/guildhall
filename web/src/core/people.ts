/** 頭像圈裡放的字：名字的第一個字（用字元切，不會把中文字或表情符號切成一半）。 */
export function initialOf(name: string): string {
  return Array.from(name.trim())[0] ?? '?'
}

/** 能不能更正這筆分享是誰分享的：收錄的人和管理者。只決定要不要顯示按鈕，擋不擋由伺服器決定。 */
export function canCorrectSharer(me: {subject: string; admin: boolean}, s: {recordedBy: {subject: string}}): boolean {
  return me.admin || s.recordedBy.subject === me.subject
}

/** 收錄者和原分享者不同時，回傳收錄者的名字（畫面加「某某 收錄」）；相同或沒有就是 null。 */
export function otherRecorder(s: {sharedBy: string; recordedBy: {name: string}}): string | null {
  const rec = s.recordedBy.name.trim()
  return rec && rec !== s.sharedBy.trim() ? rec : null
}
