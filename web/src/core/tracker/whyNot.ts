// 工單上每一種「現在不能做」的情況，各配一句：為什麼，那要怎麼做。
//
// 畫面上該有按鈕、欄位或選項卻沒有的地方，都從這裡拿話，不各自寫。能不能做一律看伺服器給的
// （actions、editable、createFields、sender），這裡只負責說明，不重算規則。
import type {components} from '../../api/tracker/schema.gen.ts'
import {trackerContract} from './contract.gen.ts'
import {roleLabels} from './labels.ts'

type S = components['schemas']
type Ticket = S['Ticket']

const managers = 'PM、製作人或管理者'

// ---- 工單內頁：我現在能做什麼、不能做什麼 ----

/** 這張單上我不能做的事。能按、能改的不用說，所以常常是空的。me 是我的 subject。 */
export function whyNot(t: Ticket, me: string): string[] {
  const again = t.actions[0]
  if (t.state.category === 'closed') return [`已經結束的單不能再改，只能回覆。${again ? `要繼續處理，請按「${again.name}」。` : `要重開的話，請找 ${managers}。`}`]
  const out: string[] = []
  if (!again) out.push(t.state.category === 'review' ? reviewIsNotMine(t, me) : stepIsNotMine(t))
  if (!t.editable.length) out.push(`你不是這張單的回報者或負責人，所以不能改內容，只能回覆。要改的話，請找他們，或 ${managers}。`)
  return out
}

function reviewIsNotMine(t: Ticket, me: string): string {
  const canReplace = t.editable.includes('reviewer')
  const vacant = t.turn?.seat === 'manager' // 驗收人空著或已停用（規則 20）
  const why =
    t.assignee?.subject === me
      ? '你是負責人，不能驗收自己的單。'
      : t.sender?.subject === me
        ? '這次由你送驗，所以要由別人驗收。'
        : t.sender
          ? `這次由${t.sender.name}送驗，只有驗收人能決定通過或退回。`
          : '只有驗收人能決定通過或退回。'
  if (vacant) return why + (canReplace ? '驗收人空著或已停用，請按「編輯」選一位。' : `驗收人空著或已停用，請找 ${managers}安排。`)
  return why + (canReplace ? '驗收人不在的話，可以按「編輯」換一位。' : `驗收人不在的話，請找 ${managers}換一位。`)
}

function stepIsNotMine(t: Ticket): string {
  switch (t.turn?.seat) {
    case 'reporter':
      return `這一步要等回報者。回報者不在的話，請找 ${managers}代為處理。`
    case 'qa':
      return `這一步要由 QA 處理。QA 不在的話，請找 ${managers}。`
    case 'assignee':
      return `這一步要由負責人處理。負責人不在的話，請找 ${managers}換人。`
    default:
      return `這一步要由 ${managers}處理。`
  }
}

/** 編輯時，哪些欄位沒有列出來、為什麼。 */
export function lockedInEdit(t: Ticket): string[] {
  const can = (f: S['Field']) => t.editable.includes(f)
  const out: string[] = []
  if (t.state.category === 'review') {
    out.push(`驗收期間不能改負責人和${t.kind === 'bug' ? '修正版本' : '完成條件'}。要改的話，先請驗收人退回。`)
    if (!can('reviewer')) out.push(`驗收期間只有 ${managers}能換驗收人。`)
  } else if (!can('assignee')) {
    // 改得了等級的是 QA 與管理職，管理職一定也改得了人，所以這裡剩 QA。
    out.push(can('rank') ? `負責人和驗收人由回報者、負責人、${managers}來選。` : `這個 Bug 確認有效之前，負責人和驗收人由 QA、${managers}來選。`)
  }
  if (t.kind === 'bug' && !can('rank')) out.push(`等級由 QA、${managers}決定。`)
  return out
}

/** 開單時，哪些欄位沒有列出來、哪些為什麼必填。 */
export function createNote(k: Pick<S['FlowKind'], 'kind' | 'createFields' | 'createNeeds'>): string | null {
  if (k.kind !== 'bug') return null
  if (!k.createFields.includes('assignee')) return '不用填等級、負責人和驗收人：開單後 QA 會先確認，確認時才決定。'
  if (k.createNeeds.includes('assignee')) return 'QA 開的 Bug 就算確認過了，會直接交給負責人，所以要先選好負責人和等級。'
  return null
}

// ---- 選驗收人 ----

/** 選驗收人時要避開誰。sender 是送這次驗收的人，不在驗收中就是空的。 */
export type ReviewCase = {me: string; assignee: string; sender: string; roles: readonly S['Role'][]}

/** 為什麼不能選這個人，接在選單裡他的名字後面；可以選就是 null。 */
export function barredReviewer(subject: string, c: ReviewCase): string | null {
  if (!subject) return null
  if (subject === c.assignee) return '負責人，不能驗收自己的單'
  if (subject === c.sender) return subject === c.me ? '這次由你送驗，要由別人驗收' : '這次的送驗人，不能自己驗收'
  return null
}

/** 選單下面的一句話：誰能驗收；沒有人能選的時候，怎麼辦。 */
export function reviewerHint(c: ReviewCase, choices: {others: number; meListed: boolean}): string | null {
  const limited = c.roles.length < trackerContract.roles.length
  const who = c.roles.map((r) => roleLabels[r]).join('、')
  if (!choices.others) return `現在沒有別人能驗收。${limited ? `能驗收的角色是 ${who}，` : ''}請管理者到「人員」頁${limited ? '設定一位' : '啟用一位'}。`
  const out = limited ? [`能驗收的角色是 ${who}。`] : []
  if (choices.meListed && c.sender === c.me && c.assignee !== c.me) out.push('這次由你送驗，驗收人要選別人。想自己驗收的話，請讓負責人自己按送驗。')
  return out.join('') || null
}

/** 選好的兩個人互相衝突：說明接在哪一欄、寫什麼。reviewerShown 是表單上有沒有驗收人這一欄。 */
export function seatClash(picked: {assignee: string; reviewer: string}, reviewerShown: boolean): {field: 'assignee' | 'reviewer'; why: string} | null {
  if (!picked.reviewer || picked.reviewer !== picked.assignee) return null
  return reviewerShown
    ? {field: 'reviewer', why: '負責人和驗收人不能是同一個人，請換掉其中一位。'}
    : {field: 'assignee', why: '這個人是這張單的驗收人，不能同時負責。請換一位，或先按「編輯」換掉驗收人。'}
}

// ---- 附件 ----

const limit = `${trackerContract.fileMaxBytes / 1024 / 1024} MiB`

export const fileRules = `收圖片（PNG、JPEG、GIF、WebP）和影片（MP4、WebM），單檔 ${limit} 以內。`

export const fileWhy = {
  tooLarge: `檔案太大（上限 ${limit}）。大的影片請放在別處，貼上連結。`,
  type: '只收圖片（PNG、JPEG、GIF、WebP）和影片（MP4、WebM）。',
  mov: '這是 iPhone 或 Mac 的 MOV 影片，瀏覽器不一定播得出來，所以不收。請先轉成 MP4，或放在別處、貼上連結。',
  heic: '這是 iPhone 的 HEIC 照片，瀏覽器不一定看得到，所以不收。請改存成 JPEG，或直接貼上截圖。',
  full: '這張單的附件已經到上限，請先移除用不到的。',
  closedAdd: '這張單剛剛結束了，不能再加附件。要加的話，先重開這張單。',
  refusedRemove: `這張單可能剛剛結束了，或這個附件不是你加的。只有加的人和 ${managers}能移除，而且要在單子結束之前。`,
  closed: '單子已經結束，附件留作紀錄，不能再加或移除。',
  notYours: `別人加的附件，只有加的人和 ${managers}能移除。`,
} as const

/** 選檔當下就看得出來的問題；類型認不出來的交給伺服器看內容判斷。 */
export function fileProblem(file: {name: string; size: number; type: string}): string | null {
  if (file.type === 'video/quicktime' || /\.mov$/i.test(file.name)) return fileWhy.mov
  if (/^image\/hei[cf]/.test(file.type) || /\.hei[cf]$/i.test(file.name)) return fileWhy.heic
  if (file.type && !(trackerContract.fileTypes as readonly string[]).includes(file.type)) return fileWhy.type
  if (file.size > trackerContract.fileMaxBytes) return fileWhy.tooLarge
  return null
}

// ---- 標註 ----

export const tagWhy = {
  full: `一則最多標註 ${trackerContract.mentionsMax} 次，這裡已經滿了。`,
  refused: '標註的人可能剛被停用了。請拿掉那個標註，或換一位，再送一次。',
} as const

// ---- 關聯工單 ----

export const linkWhy = {
  closed: '單子已經結束，關聯留作紀錄，不能再加或移除。',
  notYours: `能改這張單的人才能加或移除關聯：請找回報者、負責人，或 ${managers}。`,
  full: `一張單最多關聯 ${trackerContract.linksMax} 張，這張已經滿了，請先移除用不到的。`,
  otherFull: `對方那張單已經關聯了 ${trackerContract.linksMax} 張，要先到那張單移除用不到的。`,
  forbidden: '這張單可能剛剛結束了，或你已經不能改它，所以不能動關聯。',
  gone: '找不到要關聯的那張單，請再找一次。',
  notFound: '找不到。已經結束的單要用編號找，用標題找不到。',
} as const

// ---- 開單沒有收到回應 ----

export const createUnsure = '沒有收到結果，不確定有沒有建立成功。內容不要改，再按一次剛才的按鈕就好：如果剛才其實建立好了，會接回那一張，不會多開。'

// ---- 日報 ----

export const dailyWhy = {
  draft: '草稿只有你看得到，別人只會看到你還沒交。',
  /** 提交後就沒有「儲存草稿」了。 */
  noWayBack: '已經提交的日報不能收回成草稿。要改的話，改好再按「更新日報」。',
  notToday: '已經過了台北時間的午夜，前一天的日報不能再存。你打的字還在這裡。',
  past: '過去的日報只能看，不能改。',
  conflict: '這份日報剛在別的分頁或裝置存過，所以這次沒有存。',
  missing: '還有必填的內容沒寫。',
  invalid: '有內容不合規定，請檢查標出來的地方。',
  unsure: '沒有收到結果，不確定有沒有存好。你打的字還在，再按一次剛才的按鈕就好。',
  nobodyToAsk: '現在沒有別人在用 Team Tracker，所以沒有人能選。同事登入過一次，就會出現在這裡。',
  helper: '提交後會通知這位同事。',
  notifiedOnce: '改了內容再送，不會重複通知同一個人。',
  future: '還沒到的日子沒有日報，請選今天或更早的日期。',
} as const

// ---- 人員 ----

export const peopleWhy = {
  intro: '登入過的人才會出現在這裡。停用的人不能再用 Team Tracker，也不能被指派。',
  leaving: '有人離開團隊時，要在這裡停用：系統不會自動停用，沒停用的話，輪到他的單會一直等他，不會轉給別人。',
  self: '不能停用自己，才不會變成沒有人能管人員。需要的話，請另一位管理者來停用你。',
  forbidden: '只有管理者能設定人員，你的角色可能剛被改過。',
} as const

/** 不是管理者的人打開人員頁：說明，並指出可以找誰。 */
export function peopleNotMine(people: readonly S['Person'][]): string {
  const admins = people.filter((p) => p.active && p.role === 'admin').map((p) => p.name)
  return `只有管理者能設定人員。要改角色、名稱，或停用離開的人，請找${admins.length ? `：${admins.join('、')}` : '網站的管理者'}。`
}
