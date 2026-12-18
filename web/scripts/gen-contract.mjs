// 從 api/openapi.yaml 取出前端會用到的「限制與格式」，寫成 src/core/contract.gen.ts。
// 型別由 openapi-typescript 產生，但它不帶 maxLength、pattern 這些限制；前端以前是手抄一份子集，
// 抄漏了就是「前端放行、後端 422」。現在來源只有契約一份，CI 比對產出與進版控的檔案是否一致。
// 用法：node scripts/gen-contract.mjs [輸出路徑]
import {mkdirSync, readFileSync, writeFileSync} from 'node:fs'
import {dirname, resolve} from 'node:path'
import {parse} from 'yaml'

const spec = parse(readFileSync(resolve(import.meta.dirname, '../../api/openapi.yaml'), 'utf8'))
const need = (v, what) => {
  if (v === undefined || v === null) throw new Error(`契約裡找不到 ${what}；前端的限制要從契約產生，請先確認 api/openapi.yaml 的寫法`)
  return v
}

const upload = need(spec.paths?.['/api/captures']?.post?.requestBody?.content?.['multipart/form-data']?.schema?.properties, '收錄請求的欄位')
const maxLength = (name) => need(upload[name]?.maxLength, `收錄欄位 ${name} 的 maxLength`)
// 檔案大小上限目前只寫在 description（"At most 8 MiB"），沒有機器可讀的欄位；抓不到就讓產生失敗，不默默用舊值。
const fileMatch = /At most (\d+) MiB/.exec(need(upload.file?.description, '收錄檔案的 description'))
if (!fileMatch) throw new Error('收錄檔案的 description 不再是 "At most N MiB"，請更新 scripts/gen-contract.mjs')
const search = need(spec.paths?.['/api/search']?.get?.parameters, '搜尋參數').find((p) => p.name === 'q')

const out = {
  fileMaxBytes: Number(fileMatch[1]) * 1024 * 1024,
  capture: {
    titleMax: maxLength('title'),
    authorMax: maxLength('author'),
    channelMax: maxLength('channel'),
    sharedByMax: maxLength('sharedBy'),
    urlMax: maxLength('url'),
    urlPattern: need(upload.url?.pattern, '收錄欄位 url 的 pattern'),
  },
  searchQueryMax: need(search?.schema?.maxLength, '搜尋參數 q 的 maxLength'),
}

const text = `// 由 scripts/gen-contract.mjs 從 api/openapi.yaml 產生，請勿手改（corepack pnpm --dir web run gen:api）。\nexport const contract = ${JSON.stringify(out, null, 2)} as const\n`
const target = resolve(process.argv[2] ?? resolve(import.meta.dirname, '../src/core/contract.gen.ts'))
mkdirSync(dirname(target), {recursive: true})
writeFileSync(target, text)
