// 前端檢查：安裝（鎖定版本）、lint、型別、單元與流程測試、build。
// 從專案根目錄執行；任何一步失敗就以非 0 結束。
import {spawnSync} from 'node:child_process'
import assert from 'node:assert/strict'

const win = process.platform === 'win32'
const steps = [
  ['install', ['--dir', 'web', 'install', '--frozen-lockfile']],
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
  console.log(`web ${name}: ok (${((Date.now() - start) / 1000).toFixed(1)}s)`)
}
