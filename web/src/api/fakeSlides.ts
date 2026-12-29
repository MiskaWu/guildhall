import type {Deck} from '../core/slides.ts'

// 示範簡報（合成資料）與它的畫面。

const said: [text: string, hidden?: boolean][] = [
  ['春季改版企劃\n企劃甲'],
  ['升星規則\nHERO_07 從二星升到三星需要 12 枚碎片\n改為在營地確認，不再直接扣除'],
  ['流程\n進入營地\n選角色\n確認升星'],
  [''],
  ['掉落表\n關卡\n平日\n活動\n1-1\n2%\n4%'],
  ['備用：舊版掉落表', true],
  ['里程碑\n3/2 內部試玩\n3/16 送審'],
  ['謝謝'],
]

export const plannedDeck: Deck = {preview: true, slides: said.map(([text, hidden = false]) => ({text, hidden}))}
/** 第一版轉不出畫面，只有文字。 */
export const plannedV1Deck: Deck = {preview: true, slides: plannedDeck.slides.slice(0, 2)}

export const deckText = (deck: Deck): string => deck.slides.map((s, i) => `[第 ${i + 1} 張]\n${s.text ? s.text + '\n' : ''}`).join('')

/** 每一頁的底色，測試用它認得畫出來的是第幾頁。 */
export const pageColors = ['#16263c', '#2450c8', '#0b7663', '#c42840', '#b36b00', '#6b7280', '#6d28d9', '#0f766e'] as const

/** 一份只有色塊的 PDF（16:9），一種顏色一頁，中間一塊白的。 */
export function colorPdf(colors: readonly string[] = pageColors): ArrayBuffer {
  const rgb = (hex: string) => [1, 3, 5].map((i) => (parseInt(hex.slice(i, i + 2), 16) / 255).toFixed(4)).join(' ')
  const objects = [
    '<</Type/Catalog/Pages 2 0 R>>',
    `<</Type/Pages/Count ${colors.length}/MediaBox[0 0 960 540]/Kids[${colors.map((_, i) => `${3 + i * 2} 0 R`).join(' ')}]>>`,
    ...colors.flatMap((color, i) => {
      const draw = `${rgb(color)} rg 0 0 960 540 re f 1 1 1 rg 320 220 320 100 re f`
      return [`<</Type/Page/Parent 2 0 R/Resources<<>>/Contents ${4 + i * 2} 0 R>>`, `<</Length ${draw.length}>>stream\n${draw}\nendstream`]
    }),
  ]
  let file = '%PDF-1.4\n'
  const at = objects.map((o, i) => {
    const start = file.length
    file += `${i + 1} 0 obj\n${o}\nendobj\n`
    return start
  })
  const table = file.length
  file += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${at.map((n) => `${String(n).padStart(10, '0')} 00000 n \n`).join('')}`
  file += `trailer<</Size ${objects.length + 1}/Root 1 0 R>>\nstartxref\n${table}\n%%EOF\n`
  return new TextEncoder().encode(file).buffer
}
