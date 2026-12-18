// 前端檢查：安裝（鎖定版本）、型別與契約一致、lint、型別檢查、單元與流程測試、build、真瀏覽器 e2e（假資料）、真伺服器 e2e。
// 從專案根目錄執行；任何一步失敗就以非 0 結束。
import {spawnSync} from 'node:child_process'
import assert from 'node:assert/strict'
import {mkdirSync, readFileSync} from 'node:fs'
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
  }
  console.log(`web ${name}: ok (${((Date.now() - start) / 1000).toFixed(1)}s)`)
}

// 反向檢查：build 必須拒絕假資料模式，否則會打包出帶管理者身分的假網站。
const fake = spawnSync('corepack', ['pnpm', '--dir', 'web', 'exec', 'vite', 'build', '--outDir', resolve('.local/tmp/fake-build')], {
  stdio: 'pipe',
  shell: win,
  env: {...process.env, VITE_API_MODE: 'fake'},
})
assert.notEqual(fake.status, 0, 'VITE_API_MODE=fake 的 build 應該失敗')
console.log('web fake-build refused: ok')

// 真伺服器：編出並啟動 cmd/devidp 與 cmd/server（記憶體儲存加種子資料，伺服器提供 web/dist），
// 用 deploy/dev/login.mjs 真的登入 alice、bob 等，再跑 web/e2e/real/。行程在 run.mjs 裡一定會關掉，失敗也一樣。
{
  const start = Date.now()
  const real = spawnSync(process.execPath, ['web/e2e/real/run.mjs'], {stdio: 'inherit', env})
  if (real.error) throw real.error
  assert.equal(real.status, 0, 'web real-server e2e failed')
  console.log(`web real-server e2e: ok (${((Date.now() - start) / 1000).toFixed(1)}s)`)
}
