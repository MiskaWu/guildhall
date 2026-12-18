// 只安裝 Chromium，放在專案的 .local/browsers（不進版控、不污染家目錄）。
import {spawnSync} from 'node:child_process'
import {resolve} from 'node:path'

const browsers = process.env.PLAYWRIGHT_BROWSERS_PATH ?? resolve(import.meta.dirname, '../../.local/browsers')
const result = spawnSync('corepack', ['pnpm', 'exec', 'playwright', 'install', 'chromium'], {
  cwd: resolve(import.meta.dirname, '..'),
  stdio: 'inherit',
  shell: process.platform === 'win32',
  env: {...process.env, PLAYWRIGHT_BROWSERS_PATH: browsers},
})
process.exit(result.status ?? 1)
