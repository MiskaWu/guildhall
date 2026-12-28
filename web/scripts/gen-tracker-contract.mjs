// 從 api/tracker.yaml 取出前端會用到的清單與長度上限，寫成 src/core/tracker/contract.gen.ts。
// 理由同 gen-contract.mjs：來源只有契約一份，前端不手抄。
// 用法：node scripts/gen-tracker-contract.mjs [輸出路徑]
import {mkdirSync, readFileSync, writeFileSync} from 'node:fs'
import {dirname, resolve} from 'node:path'
import {parse} from 'yaml'

const spec = parse(readFileSync(resolve(import.meta.dirname, '../../api/tracker.yaml'), 'utf8'))
const need = (v, what) => {
  if (v === undefined || v === null) throw new Error(`契約裡找不到 ${what}；請先確認 api/tracker.yaml 的寫法`)
  return v
}
const schemas = need(spec.components?.schemas, 'components.schemas')
const list = (name) => need(schemas[name]?.enum, `${name} 的 enum`)
const jsonBody = (path, method) => need(spec.paths?.[path]?.[method]?.requestBody?.content?.['application/json']?.schema?.properties, `${method} ${path} 的欄位`)
const max = (props, name) => need(props[name]?.maxLength, `${name} 的 maxLength`)

const fields = need(schemas.Fields?.properties, 'Fields 的欄位')
const upload = need(spec.paths?.['/api/tracker/tickets/{id}/files']?.post?.requestBody?.content?.['multipart/form-data']?.schema?.properties?.file, '附件的欄位')
const q = need(spec.paths?.['/api/tracker/tickets']?.get?.parameters, '清單參數').find((p) => p.name === 'q')

const daily = need(schemas.DailySave?.properties, 'DailySave 的欄位')

const out = {
  kinds: list('Kind'),
  categories: list('Category'),
  roles: list('Role'),
  ranks: list('Rank'),
  scopes: list('Scope'),
  sorts: list('Sort'),
  priorities: need(fields.priority?.enum, 'priority 的 enum').filter((v) => v !== ''),
  fields: list('Field'),
  // 只有自由填寫的欄位有上限；等級、優先順序、期限與人員是用選的。
  maxLength: Object.fromEntries(Object.entries(fields).filter(([name, f]) => f.maxLength && name !== 'assignee' && name !== 'reviewer').map(([name, f]) => [name, f.maxLength])),
  noteMax: max(jsonBody('/api/tracker/tickets/{id}/actions/{action}', 'post'), 'note'),
  commentMax: max(jsonBody('/api/tracker/tickets/{id}/comments', 'post'), 'text'),
  mentionsMax: need(schemas.Mentions?.maxItems, 'Mentions 的 maxItems'),
  linksMax: need(schemas.Ticket?.allOf?.[1]?.properties?.links?.maxItems, 'Ticket.links 的 maxItems'),
  displayNameMax: max(jsonBody('/api/tracker/people', 'put'), 'displayName'),
  queryMax: need(q?.schema?.maxLength, '清單參數 q 的 maxLength'),
  fileMaxBytes: need(upload['x-max-bytes'], '附件的 x-max-bytes'),
  fileTypes: need(schemas.File?.properties?.type?.enum, 'File.type 的 enum'),
  attendances: list('Attendance'),
  healths: list('Health'),
  dailyTextMax: max(daily, 'plan'),
  dailyTicketsMax: need(daily.tickets?.maxItems, 'DailySave.tickets 的 maxItems'),
}

const text = `// 由 scripts/gen-tracker-contract.mjs 從 api/tracker.yaml 產生，請勿手改（在 web 目錄執行 corepack pnpm run gen:api）。\nexport const trackerContract = ${JSON.stringify(out, null, 2)} as const\n`
const target = resolve(process.argv[2] ?? resolve(import.meta.dirname, '../src/core/tracker/contract.gen.ts'))
mkdirSync(dirname(target), {recursive: true})
writeFileSync(target, text)
