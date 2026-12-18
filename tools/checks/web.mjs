// 前端檢查：安裝（鎖定版本）、型別與契約一致、lint、型別檢查、單元與流程測試、build。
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
]
for (const [name, args] of steps) {
  const start = Date.now()
  const result = spawnSync('corepack', ['pnpm', ...args], {stdio: 'inherit', shell: win})
  if (result.error) throw result.error
  assert.equal(result.status, 0, 'web ' + name + ' failed')
  if (name === 'contract') {
    const same = readFileSync(generated, 'utf8') === readFileSync('web/src/api/schema.gen.ts', 'utf8')
    assert.ok(same, 'web/src/api/schema.gen.ts 和 api/openapi.yaml 不一致；請執行 corepack pnpm --dir web run gen:api')
  }
  console.log(`web ${name}: ok (${((Date.now() - start) / 1000).toFixed(1)}s)`)
}
