// 真伺服器模式：編出 cmd/devidp（假登入服務）與 cmd/server，起真的行程（前端用 web/dist 的建置結果），
// 用 deploy/dev/login.mjs 真的登入並存下登入狀態，再跑 e2e/real/ 的測試。伺服器有兩台：
// 知識庫的測試用記憶體儲存加種子資料；工單的測試用空的 PostgreSQL（怎麼來的看 tools/postgres.mjs）。
// 結束時（含失敗、被中斷）一定關掉所有行程。從專案根目錄或任何位置執行都可以：
//   node web/e2e/real/run.mjs [playwright 的參數…]
// 前置：web/dist 已建置（tools/checks/web.mjs 的 build 步驟）。
import {spawn, spawnSync} from 'node:child_process'
import {existsSync, mkdirSync, readFileSync, rmSync, writeFileSync} from 'node:fs'
import {createServer as createHttp} from 'node:http'
import {createServer} from 'node:net'
import {join, resolve} from 'node:path'
import {randomBytes} from 'node:crypto'
import {Session} from '../../../deploy/dev/login.mjs'
import {freshDatabase} from '../../../tools/postgres.mjs'
import {colorPdf} from '../../src/api/fakeSlides.ts' // Node 24 直接讀得懂型別

const root = resolve(import.meta.dirname, '../../..')
const work = join(root, '.local/tmp/real-e2e')
const states = join(root, '.local/e2e/states')
const world = JSON.parse(readFileSync(join(import.meta.dirname, 'world.json'), 'utf8'))
const children = new Set()
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const freePort = () =>
  new Promise((ok, fail) => {
    const s = createServer()
    s.listen(0, '127.0.0.1', () => {
      const p = s.address().port
      s.close(() => ok(p))
    })
    s.on('error', fail)
  })

function launch(name, bin, args, env = process.env) {
  const child = spawn(bin, args, {stdio: ['ignore', 'ignore', 'pipe'], cwd: root, env})
  let stderr = ''
  child.stderr.on('data', (d) => (stderr += d))
  const proc = {name, child, stderr: () => stderr, exited: new Promise((r) => child.once('exit', (c, s) => r(c ?? s)))}
  children.add(proc)
  return proc
}

async function waitUp(url, proc) {
  for (let i = 0; i < 150; i++) {
    if (proc.child.exitCode !== null) break
    try {
      if ((await fetch(url)).ok) return
    } catch {
      await sleep(100)
    }
  }
  throw new Error(`${proc.name} 沒有起來\n${proc.stderr()}`)
}

async function stopAll() {
  const all = [...children]
  children.clear()
  for (const p of all) if (p.child.exitCode === null) p.child.kill('SIGTERM')
  await Promise.all(
    all.map(async (p) => {
      const timeout = sleep(5000).then(() => 'timeout')
      if ((await Promise.race([p.exited, timeout])) === 'timeout') p.child.kill('SIGKILL')
    }),
  )
}

for (const sig of ['SIGINT', 'SIGTERM', 'SIGHUP']) {
  process.on(sig, () => {
    for (const p of children) p.child.kill('SIGKILL')
    process.exit(1)
  })
}
process.on('exit', () => {
  for (const p of children) if (p.child.exitCode === null) p.child.kill('SIGKILL')
})

let code = 1
try {
  if (!existsSync(join(root, 'web/dist/index.html'))) throw new Error('web/dist 還沒建置；先在 web 目錄跑 corepack pnpm build')
  rmSync(work, {recursive: true, force: true})
  rmSync(states, {recursive: true, force: true})
  mkdirSync(work, {recursive: true})
  mkdirSync(states, {recursive: true})

  // Go 的版本只在 go.mod 宣告一次：從 verify.mjs 來時已經設好；單獨跑時也照 go.mod，不看主機裝的是哪一版。
  const goMod = readFileSync(join(root, 'go.mod'), 'utf8').match(/^go\s+(\d+\.\d+\.\d+)\s*$/m)
  if (!goMod) throw new Error('go.mod 沒有寫完整的 Go 版本（go X.Y.Z）')
  const env = {...process.env, GOTOOLCHAIN: process.env.GOTOOLCHAIN ?? `go${goMod[1]}`}
  for (const [bin, pkg] of [['devidp', './cmd/devidp'], ['server', './cmd/server']]) {
    const r = spawnSync('go', ['build', '-o', join(work, bin), pkg], {cwd: root, encoding: 'utf8', env})
    if (r.status !== 0) throw new Error(`go build ${pkg} 失敗\n${r.stderr}`)
  }

  const idpPort = await freePort()
  const idpUrl = `http://127.0.0.1:${idpPort}`
  const idp = launch('devidp', join(work, 'devidp'), ['-listen', `127.0.0.1:${idpPort}`, '-issuer', idpUrl])
  await waitUp(idpUrl + '/.well-known/openid-configuration', idp)

  const startServer = async (name, storage, authExtra = '', env = process.env) => {
    const port = await freePort()
    const base = `http://127.0.0.1:${port}`
    const config = join(work, `${name}.yaml`)
    writeFileSync(
      config,
      `listen: 127.0.0.1:${port}
public_url: ${base}
web_dir: ${JSON.stringify(join(root, 'web/dist'))}
admin_groups: [dev-org/guildhall-admins]
${storage}
tracker: { groups: [dev-org/everyone] }
groups:
  - { id: dev-org/everyone, name: 全體 }
  - { id: dev-org/planning, name: 企劃組 }
  - { id: dev-org/art, name: 美術組 }
  - { id: dev-org/guildhall-admins, name: 管理者 }
branding:
  name: ${JSON.stringify(world.brandName)}
  colors: {accent: "#3b5bdb"}
  home_text: ${JSON.stringify(world.homeText)}
auth:
  issuer: ${idpUrl}
  client_id: guildhall-dev-client
  client_secret: dev-only-client-secret-not-a-real-secret
  groups_claim: groups
  cookie_secure: false
${authExtra}`,
    )
    await waitUp(base + '/healthz', launch(name, join(work, 'server'), ['-config', config], env))
    return base
  }
  // 假的轉檔服務：不真的轉，三張投影片就回三頁不同底色的 PDF。真的轉檔要一個 1 GB 的容器，不放進每次的驗收。
  const converterPort = await freePort()
  const converter = createHttp((req, res) => {
    req.resume().on('end', () => res.writeHead(200, {'content-type': 'application/pdf'}).end(Buffer.from(colorPdf(world.slideColors))))
  })
  await new Promise((ok) => converter.listen(converterPort, '127.0.0.1', ok))
  const database = freshDatabase('guildhall_browser_check')
  const [base, trackerBase] = await Promise.all([
    startServer('server', `storage: memory\nseed: ${JSON.stringify(join(root, 'deploy/dev/seed/events.json'))}\nslides: {converter_url: "http://127.0.0.1:${converterPort}"}`),
    startServer('tracker', `storage: postgres\ndatabase: {url: ${JSON.stringify(database)}}`, '  session_key_env: GUILDHALL_SESSION_KEY\n', {
      ...process.env,
      GUILDHALL_SESSION_KEY: randomBytes(32).toString('base64'),
    }),
  ])

  // 真的登入。alice-logout 是另一個工作階段，專門給登出的測試用，登出不會影響別人。
  const tracker = ['alice', 'bob', 'carol', 'dave'].map((user) => [trackerBase, `tracker-${user}`, user])
  for (const [site, file, user] of [[base, 'alice', 'alice'], [base, 'bob', 'bob'], [base, 'dave', 'dave'], [base, 'alice-logout', 'alice'], ...tracker]) {
    const s = new Session(site)
    await s.login(user)
    writeFileSync(join(states, file + '.json'), JSON.stringify(s.storageState()), {mode: 0o600})
  }

  const pw = spawn('corepack', ['pnpm', 'exec', 'playwright', 'test', ...process.argv.slice(2)], {
    cwd: join(root, 'web'), // pnpm 要在 web 裡呼叫，corepack 才讀得到 packageManager 的版本
    stdio: 'inherit',
    shell: process.platform === 'win32',
    env: {
      ...process.env,
      PLAYWRIGHT_BROWSERS_PATH: process.env.PLAYWRIGHT_BROWSERS_PATH ?? join(root, '.local/browsers'),
      E2E_BASE_URL: base,
      E2E_TRACKER_URL: trackerBase,
      E2E_STATE_DIR: states,
      E2E_IDP_URL: idpUrl,
    },
  })
  code = await new Promise((r) => pw.once('exit', (c) => r(c ?? 1)))
} catch (e) {
  console.error(String(e?.stack ?? e))
  for (const p of children) if (p.stderr().trim()) console.error(`--- ${p.name} stderr ---\n${p.stderr()}`)
} finally {
  await stopAll()
}
process.exit(code)
