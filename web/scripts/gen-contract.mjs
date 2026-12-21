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
const fileMaxBytes = need(upload.file?.['x-max-bytes'], '收錄檔案的 x-max-bytes')
if (!Number.isSafeInteger(fileMaxBytes) || fileMaxBytes <= 0) throw new Error('收錄檔案的 x-max-bytes 必須是正整數')
const search = need(spec.paths?.['/api/search']?.get?.parameters, '搜尋參數').find((p) => p.name === 'q')

const out = {
  fileMaxBytes,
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

const text = `// 由 scripts/gen-contract.mjs 從 api/openapi.yaml 產生，請勿手改（在 web 目錄執行 corepack pnpm run gen:api）。\nexport const contract = ${JSON.stringify(out, null, 2)} as const\n`
const target = resolve(process.argv[2] ?? resolve(import.meta.dirname, '../src/core/contract.gen.ts'))
mkdirSync(dirname(target), {recursive: true})
writeFileSync(target, text)
