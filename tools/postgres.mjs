// 檢查用的 PostgreSQL：設了 GUILDHALL_PG_DSN 就用它（CI 的服務容器），否則用 podman 起一次性的
//（隨機本機埠，資料在記憶體，結束時移除，Ctrl-C 也收）。tools/checks/ 的 store、server 與 web/e2e/real/run.mjs 共用。
import {spawnSync} from 'node:child_process'
import {randomBytes} from 'node:crypto'
import {resolve} from 'node:path'
import assert from 'node:assert/strict'

const IMAGE = 'docker.io/library/postgres:17.12'
const root = resolve(import.meta.dirname, '..')
const undo = []
function cleanup() {
  for (const f of undo.splice(0).toReversed()) f()
}
for (const sig of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.on(sig, () => process.exit(1))
process.on('exit', cleanup)

function run(cmd, args, options = {}) {
  const r = spawnSync(cmd, args, {cwd: root, encoding: 'utf8', maxBuffer: 256 * 1024 * 1024, ...options})
  if (r.error) throw new Error(`${cmd}：${r.error.message}`)
  return r
}

let server
/** 資料庫伺服器的連線字串；同一個行程裡只起一次。 */
export function postgres() {
  return (server ??= process.env.GUILDHALL_PG_DSN || startContainer())
}

function startContainer() {
  const password = randomBytes(12).toString('hex')
  const name = `guildhall-check-${process.pid}-${randomBytes(3).toString('hex')}`
  const r = run('podman', [
    'run', '-d', '--rm', '--name', name,
    '-e', `POSTGRES_PASSWORD=${password}`,
    '-p', '127.0.0.1::5432',
    '--tmpfs', '/var/lib/postgresql/data',
    IMAGE, '-c', 'fsync=off', '-c', 'synchronous_commit=off', '-c', 'full_page_writes=off',
  ])
  assert.equal(r.status, 0, `podman run 失敗：\n${r.stderr}`)
  undo.push(() => run('podman', ['rm', '-f', '-t', '0', name]))
  const deadline = Date.now() + 40_000
  // -h 127.0.0.1：初始化階段的暫時伺服器只聽 unix socket，這樣問到的才是真正的伺服器。
  while (run('podman', ['exec', name, 'pg_isready', '-h', '127.0.0.1', '-U', 'postgres', '-q']).status !== 0) {
    assert.ok(Date.now() < deadline, 'PostgreSQL 40 秒內沒有就緒')
    run('sleep', ['0.2'])
  }
  const port = run('podman', ['port', name, '5432/tcp']).stdout.trim().split('\n')[0].split(':').pop()
  assert.match(port, /^\d+$/, '讀不到對外的埠')
  return `postgres://postgres:${password}@127.0.0.1:${port}/postgres?sslmode=disable`
}

/** 在那台伺服器上建一個空的資料庫，回傳它的連線字串；結束時刪掉，不和別的檢查共用。 */
export function freshDatabase(name) {
  const env = {...process.env, SERVERDB_DSN: postgres()}
  const serverdb = (action) => run('go', ['run', './tools/checks/serverdb', action, name], {env})
  const r = serverdb('create')
  assert.equal(r.status, 0, `建立資料庫 ${name} 失敗：${r.stderr}`)
  if (process.env.GUILDHALL_PG_DSN) undo.push(() => serverdb('drop')) // 一次性的容器整個移除，不必刪
  return r.stdout.trim()
}

/** 對那個資料庫跑 PostgreSQL 自己的工具（psql、pg_dump）。用映像裡的，版本一定和伺服器相同；主機不必裝。 */
export function pgTool(dsn, args, input = '') {
  const u = new URL(dsn)
  const vars = {PGHOST: u.hostname, PGPORT: u.port || '5432', PGUSER: decodeURIComponent(u.username), PGPASSWORD: decodeURIComponent(u.password), PGDATABASE: u.pathname.slice(1)}
  const r = run('podman', ['run', '--rm', '-i', '--network', 'host', ...Object.keys(vars).flatMap((v) => ['-e', v]), IMAGE, ...args], {env: {...process.env, ...vars}, input})
  assert.equal(r.status, 0, `${args[0]} 失敗：\n${r.stderr}`)
  return r.stdout
}
