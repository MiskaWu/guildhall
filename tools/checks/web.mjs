// 前端檢查：安裝（鎖定版本）、型別與契約一致、lint、型別檢查、單元與流程測試、build、真瀏覽器 e2e（假資料）、真伺服器 e2e。
// 從專案根目錄執行；任何一步失敗就以非 0 結束。
// pnpm 一律在 web 目錄裡經 corepack 呼叫：corepack 只讀「目前目錄」往上找到的 package.json 的 packageManager，
// 從根目錄呼叫時它看不到 web/package.json 的版本，會改用自己的預設（新機器上是最新版），pnpm 再因版本不符拒絕執行；
// 本機若曾在 web 裡跑過，corepack 的快取會記住那一版而剛好對上，所以只有乾淨的機器（CI）才會紅。
import {spawnSync} from 'node:child_process'
import assert from 'node:assert/strict'
import {mkdirSync, readdirSync, readFileSync, statSync, writeFileSync} from 'node:fs'
import {resolve} from 'node:path'

const win = process.platform === 'win32'
const generated = resolve('.local/tmp/schema.gen.ts')
const generatedTracker = resolve('.local/tmp/tracker-schema.gen.ts')
mkdirSync(resolve('.local/tmp'), {recursive: true})
const webDir = resolve('web')

// 先確認 corepack 在 web 裡給的就是 packageManager 宣告的那一版。
{
  const declared = JSON.parse(readFileSync(resolve(webDir, 'package.json'), 'utf8')).packageManager.match(/^pnpm@([^+]+)/)?.[1]
  assert.ok(declared, 'web/package.json 的 packageManager 要寫成 pnpm@<版本>+<雜湊>')
  const v = spawnSync('corepack', ['pnpm', '--version'], {cwd: webDir, shell: win, encoding: 'utf8'})
  assert.equal(v.status, 0, 'corepack pnpm --version 失敗：' + v.stderr)
  assert.equal(v.stdout.trim(), declared, 'corepack 給的 pnpm 不是 web/package.json 宣告的版本')
  console.log('web pnpm ' + declared + ': ok')
}

// 再確認 repo 裡沒有任何地方從別的目錄指定 web 去跑 pnpm（程式與文件都算）：那種寫法只在有快取的機器上會過。
{
  const flag = '--' + 'dir'
  const bad = new RegExp('pnpm[\'"]?,?\\s*[\'"]?' + flag + '\\b')
  const probe = ['corepack pnpm ' + flag + ' web install', "spawn('corepack', ['pnpm', '" + flag + "', 'web'])"]
  for (const p of probe) assert.match(p, bad, '掃描規則抓不到它該抓的寫法：' + p)
  assert.doesNotMatch('corepack pnpm install', bad, '掃描規則把正確的寫法也當成錯的')
  const files = spawnSync('git', ['ls-files'], {encoding: 'utf8'}).stdout.trim().split('\n').filter((f) => f !== 'web/pnpm-lock.yaml')
  const hits = []
  for (const f of files) {
    let text
    try { text = readFileSync(f, 'utf8') } catch { continue }
    text.split('\n').forEach((line, i) => { if (bad.test(line)) hits.push(f + ':' + (i + 1)) })
  }
  assert.deepEqual(hits, [], '這些地方從別的目錄指定 web 去跑 pnpm，改成在 web 目錄裡跑')
  console.log('web pnpm called only from web/: ok（' + files.length + ' 個檔案）')
}
const steps = [
  ['install', ['install', '--frozen-lockfile']],
  // 從 api/openapi.yaml 重新產生型別，必須和進版控的 web/src/api/schema.gen.ts 逐位元組相同。
  ['contract', ['exec', 'openapi-typescript', '../api/openapi.yaml', '-o', generated]],
  ['tracker-contract', ['exec', 'openapi-typescript', '../api/tracker.yaml', '-o', generatedTracker]],
  ['lint', ['run', 'lint']],
  ['typecheck', ['run', 'typecheck']],
  ['test', ['run', 'test']],
  ['build', ['run', 'build']],
  // 真瀏覽器（Chromium）的檢查，瀏覽器放在 .local/browsers；已下載過就不會再抓。
  ['e2e-install', ['run', 'e2e:install']],
  // 假資料模式：啟動 Vite，只跑 web/e2e/fake/。
  ['e2e', ['run', 'e2e']],
]
// 進版控的型別要和契約重新產生的逐位元組相同；清單與限制（長度上限、網址格式、檔案大小）也從同一份契約產生，前端不手抄。
function sameAsContract(contract, freshTypes, types, script, limits) {
  const again = '；請在 web 目錄執行 corepack pnpm run gen:api'
  assert.ok(readFileSync(freshTypes, 'utf8') === readFileSync(types, 'utf8'), types + ' 和 ' + contract + ' 不一致' + again)
  const freshLimits = resolve('.local/tmp/limits.gen.ts')
  const gen = spawnSync(process.execPath, ['web/scripts/' + script, freshLimits], {stdio: 'inherit'})
  assert.equal(gen.status, 0, script + ' 產生失敗')
  assert.ok(readFileSync(freshLimits, 'utf8') === readFileSync(limits, 'utf8'), limits + ' 和 ' + contract + ' 不一致' + again)
}
const env = {...process.env, PLAYWRIGHT_BROWSERS_PATH: resolve('.local/browsers')}
for (const [name, args] of steps) {
  const start = Date.now()
  const result = spawnSync('corepack', ['pnpm', ...args], {cwd: webDir, stdio: 'inherit', shell: win, env})
  if (result.error) throw result.error
  assert.equal(result.status, 0, 'web ' + name + ' failed')
  if (name === 'contract') sameAsContract('api/openapi.yaml', generated, 'web/src/api/schema.gen.ts', 'gen-contract.mjs', 'web/src/core/contract.gen.ts')
  if (name === 'tracker-contract') sameAsContract('api/tracker.yaml', generatedTracker, 'web/src/api/tracker/schema.gen.ts', 'gen-tracker-contract.mjs', 'web/src/core/tracker/contract.gen.ts')
  console.log(`web ${name}: ok (${((Date.now() - start) / 1000).toFixed(1)}s)`)
}

// 反向檢查一：假資料模式的 build 必須被拒絕，而且是被「我們寫的那個理由」拒絕。
// 只檢查結束碼會把任何別的失敗（例如打錯字、少裝套件）也當成「有拒絕」。
const fake = spawnSync('corepack', ['pnpm', 'exec', 'vite', 'build', '--outDir', resolve('.local/tmp/fake-build')], {
  cwd: webDir,
  stdio: 'pipe',
  shell: win,
  env: {...process.env, VITE_API_MODE: 'fake'},
  encoding: 'utf8',
})
assert.notEqual(fake.status, 0, 'VITE_API_MODE=fake 的 build 應該失敗')
assert.match(`${fake.stderr}${fake.stdout}`, /正式 build 不能用 VITE_API_MODE=fake/, 'fake 的 build 是因為別的原因失敗的，不是被拒絕')
console.log('web fake-build refused: ok')

// 反向檢查二：正式 build 的成品裡不能有假資料（它帶著管理者身分）。
// 掃成品裡的假資料字串；掃描器本身也要驗：丟一份含這些字串的檔案給它，它必須抓得到。
const fakeMarkers = ['example.invalid', 'HERO_07', '缺號示範', '企劃甲', '升星規格 v1', '春季改版排程', '示範工單']
function scanFor(dir) {
  const hits = []
  const walk = (d) => {
    for (const name of readdirSync(d)) {
      const p = resolve(d, name)
      if (statSync(p).isDirectory()) walk(p)
      else {
        const text = readFileSync(p, 'utf8')
        for (const m of fakeMarkers) if (text.includes(m)) hits.push(`${p}: ${m}`)
      }
    }
  }
  walk(dir)
  return hits
}
{
  const probe = resolve('.local/tmp/scan-probe')
  mkdirSync(probe, {recursive: true})
  writeFileSync(resolve(probe, 'x.js'), `const a = "${fakeMarkers.join(' ')}"`)
  assert.equal(scanFor(probe).length, fakeMarkers.length, '假資料掃描器抓不到它該抓的字串')
  const leaked = scanFor(resolve('web/dist'))
  assert.deepEqual(leaked, [], '正式 build 的成品裡有假資料')
  console.log('web dist has no fake data: ok')
}

// 真伺服器：編出並啟動 cmd/devidp 與 cmd/server（記憶體儲存加種子資料，伺服器提供 web/dist），
// 用 deploy/dev/login.mjs 真的登入 alice、bob 等，再跑 web/e2e/real/。行程在 run.mjs 裡一定會關掉，失敗也一樣。
{
  const start = Date.now()
  const real = spawnSync(process.execPath, ['web/e2e/real/run.mjs'], {stdio: 'inherit', env})
  if (real.error) throw real.error
  assert.equal(real.status, 0, 'web real-server e2e failed')
  console.log(`web real-server e2e: ok (${((Date.now() - start) / 1000).toFixed(1)}s)`)
}
