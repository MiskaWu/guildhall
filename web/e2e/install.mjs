// 只安裝 Chromium，放在專案的 .local/browsers（不進版控、不污染家目錄）。
// CI（GitHub Actions 會設 CI=true）照 Playwright 官方建議加 --with-deps，一併裝系統函式庫；本機不加，不會叫 sudo。
import {spawnSync} from 'node:child_process'
import {resolve} from 'node:path'

const browsers = process.env.PLAYWRIGHT_BROWSERS_PATH ?? resolve(import.meta.dirname, '../../.local/browsers')
const result = spawnSync('corepack', ['pnpm', 'exec', 'playwright', 'install', ...(process.env.CI === 'true' ? ['--with-deps'] : []), 'chromium'], {
  cwd: resolve(import.meta.dirname, '..'),
  stdio: 'inherit',
  shell: process.platform === 'win32',
  env: {...process.env, PLAYWRIGHT_BROWSERS_PATH: browsers},
})
process.exit(result.status ?? 1)
