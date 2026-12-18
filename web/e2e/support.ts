import type {CDPSession, Page} from '@playwright/test'

/**
 * 用 Chromium 的 CDP 模擬輸入法組字（Input.imeSetComposition）：
 * 會真的觸發 compositionstart/update，之後的按鍵 isComposing 為 true。
 */
export class Ime {
  private constructor(private readonly cdp: CDPSession) {}

  static async attach(page: Page): Promise<Ime> {
    return new Ime(await page.context().newCDPSession(page))
  }

  /** 組字中：欄位裡出現未確認的候選文字。 */
  async compose(text: string): Promise<void> {
    await this.cdp.send('Input.imeSetComposition', {text, selectionStart: text.length, selectionEnd: text.length})
  }

  /** 確認候選字（等於在輸入法裡按 Enter 選字）。 */
  async commit(text: string): Promise<void> {
    await this.cdp.send('Input.insertText', {text})
  }

  /** 輸入法吃掉的按鍵：key 為 Process、keyCode 229（Safari 的組字結束那一次就是這樣）。 */
  async processKey(): Promise<void> {
    await this.cdp.send('Input.dispatchKeyEvent', {type: 'rawKeyDown', key: 'Process', code: 'Enter', windowsVirtualKeyCode: 229})
    await this.cdp.send('Input.dispatchKeyEvent', {type: 'keyUp', key: 'Process', code: 'Enter', windowsVirtualKeyCode: 229})
  }
}

/**
 * 用 CDP 做「真的」檔案拖放（Input.dispatchDragEvent，帶磁碟上的檔案路徑）。
 * 合成的 DataTransfer 沒有檔案項目（webkitGetAsEntry 回 null），Ark 的檔案區會收不到。
 */
export async function dropFileOnto(page: Page, selector: string, filePath: string): Promise<void> {
  const box = await page.locator(selector).boundingBox()
  if (!box) throw new Error(`找不到拖放目標：${selector}`)
  const x = box.x + box.width / 2
  const y = box.y + box.height / 2
  const cdp = await page.context().newCDPSession(page)
  const data = {items: [], files: [filePath], dragOperationsMask: 1}
  for (const type of ['dragEnter', 'dragOver', 'drop'] as const) await cdp.send('Input.dispatchDragEvent', {type, x, y, data})
}

/** 頁首的帳號選單（群組、換帳號、登出都在裡面）要先點開。 */
export async function openAccountMenu(page: Page) {
  await page.getByLabel(/^帳號選單/).click()
}
