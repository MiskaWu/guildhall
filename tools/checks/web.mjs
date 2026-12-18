// 前端檢查：安裝（鎖定版本）、型別與契約一致、lint、型別檢查、單元與流程測試、build、真瀏覽器 e2e（假資料）、真伺服器 e2e。
// 從專案根目錄執行；任何一步失敗就以非 0 結束。
import {spawnSync} from 'node:child_process'
import assert from 'node:assert/strict'
import {mkdirSync, readdirSync, readFileSync, statSync, writeFileSync} from 'node:fs'
import {resolve} from 'node:path'

const win = process.platform === 'win32'
const generated = resolve('.local/tmp/schema.gen.ts')
mkdirSync(resolve('.local/tmp'), {recursive: true})
const steps = [
  ['install', ['--dir', 'web', 'install', '--frozen-lockfile']],
  // 從 api/openapi.yaml 重新產生型別，必須和進版控的 web/src/api/schema.gen.ts 逐位元組相同。
  ['contract', ['--dir', 'web', 'exec', 'openapi-typescript', '../api/openapi.yaml', '-o', generated]],
  ['lint', ['--dir', 'web', 'run', 'lint']],
  ['typecheck', ['--dir', 'web', 'run', 'typecheck']],
  ['test', ['--dir', 'web', 'run', 'test']],
  ['build', ['--dir', 'web', 'run', 'build']],
  // 真瀏覽器（Chromium）的檢查，瀏覽器放在 .local/browsers；已下載過就不會再抓。
  ['e2e-install', ['--dir', 'web', 'run', 'e2e:install']],
  // 假資料模式：啟動 Vite，只跑 web/e2e/fake/。
  ['e2e', ['--dir', 'web', 'run', 'e2e']],
]
const env = {...process.env, PLAYWRIGHT_BROWSERS_PATH: resolve('.local/browsers')}
for (const [name, args] of steps) {
  const start = Date.now()
  const result = spawnSync('corepack', ['pnpm', ...args], {stdio: 'inherit', shell: win, env})
  if (result.error) throw result.error
  assert.equal(result.status, 0, 'web ' + name + ' failed')
  if (name === 'contract') {
    const same = readFileSync(generated, 'utf8') === readFileSync('web/src/api/schema.gen.ts', 'utf8')
    assert.ok(same, 'web/src/api/schema.gen.ts 和 api/openapi.yaml 不一致；請執行 corepack pnpm --dir web run gen:api')
    // 契約裡的限制與格式（長度上限、網址格式、檔案大小）也從同一份契約產生，前端不手抄。
    const limits = resolve('.local/tmp/contract.gen.ts')
    const gen = spawnSync(process.execPath, ['web/scripts/gen-contract.mjs', limits], {stdio: 'inherit'})
    assert.equal(gen.status, 0, 'web 契約限制產生失敗')
    assert.ok(readFileSync(limits, 'utf8') === readFileSync('web/src/core/contract.gen.ts', 'utf8'), 'web/src/core/contract.gen.ts 和 api/openapi.yaml 不一致；請執行 corepack pnpm --dir web run gen:api')
  }
  console.log(`web ${name}: ok (${((Date.now() - start) / 1000).toFixed(1)}s)`)
}

// 反向檢查一：假資料模式的 build 必須被拒絕，而且是被「我們寫的那個理由」拒絕。
// 只檢查結束碼會把任何別的失敗（例如打錯字、少裝套件）也當成「有拒絕」。
const fake = spawnSync('corepack', ['pnpm', '--dir', 'web', 'exec', 'vite', 'build', '--outDir', resolve('.local/tmp/fake-build')], {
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
const fakeMarkers = ['example.invalid', 'HERO_07', '缺號示範', '企劃甲', '升星規格 v1']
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
