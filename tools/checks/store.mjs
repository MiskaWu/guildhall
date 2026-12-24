// Runs the PostgreSQL tests of internal/store and proves they ran.
//
// Without GUILDHALL_PG_DSN it starts a throwaway PostgreSQL with podman
// (random loopback port, removed on exit); CI passes the DSN of its service
// container instead. The Go tests skip when no DSN is set, so a plain
// `go test ./...` stays green on a machine without a database; this check is
// what makes a skip a failure: every Test* function of the package must be
// reported as passed, none as skipped.
import {spawnSync} from 'node:child_process'
import {readdirSync,readFileSync,mkdirSync,writeFileSync} from 'node:fs'
import {randomBytes} from 'node:crypto'
import assert from 'node:assert/strict'

const IMAGE = 'docker.io/library/postgres:17.12'
const PKG = './internal/store/'
const started = Date.now()
const seconds = () => ((Date.now() - started) / 1000).toFixed(1) + 's'

function run(cmd, args, options = {}) {
  const r = spawnSync(cmd, args, {encoding: 'utf8', maxBuffer: 64 * 1024 * 1024, ...options})
  if (r.error) throw new Error(`${cmd}: ${r.error.message}`)
  return r
}

let container = ''
function cleanup() {
  if (!container) return
  const name = container
  container = ''
  run('podman', ['rm', '-f', '-t', '0', name])
}
for (const sig of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.on(sig, () => { cleanup(); process.exit(1) })
process.on('exit', cleanup)

function startDatabase() {
  const password = randomBytes(12).toString('hex')
  const name = `guildhall-store-check-${process.pid}-${randomBytes(3).toString('hex')}`
  const r = run('podman', [
    'run', '-d', '--rm', '--name', name,
    '-e', `POSTGRES_PASSWORD=${password}`,
    '-p', '127.0.0.1::5432',
    '--tmpfs', '/var/lib/postgresql/data',
    IMAGE, '-c', 'fsync=off', '-c', 'synchronous_commit=off', '-c', 'full_page_writes=off',
  ])
  assert.equal(r.status, 0, `podman run failed:\n${r.stderr}`)
  container = name
  const deadline = Date.now() + 40_000
  for (;;) {
    // -h 127.0.0.1: the init-time server only listens on a unix socket, so this
    // answers only once the real server is up.
    if (run('podman', ['exec', name, 'pg_isready', '-h', '127.0.0.1', '-U', 'postgres', '-q']).status === 0) break
    assert.ok(Date.now() < deadline, 'PostgreSQL did not become ready in 40s')
    run('sleep', ['0.2'])
  }
  const port = run('podman', ['port', name, '5432/tcp']).stdout.trim().split('\n')[0].split(':').pop()
  assert.match(port, /^\d+$/, 'cannot read the published port')
  return `postgres://postgres:${password}@127.0.0.1:${port}/postgres?sslmode=disable`
}

const given = process.env.GUILDHALL_PG_DSN
const dsn = given || startDatabase()
console.log(given ? 'store: using GUILDHALL_PG_DSN' : `store: throwaway PostgreSQL ready at ${seconds()}`)

const r = run('go', ['test', '-count=1', '-json', PKG], {env: {...process.env, GUILDHALL_PG_DSN: dsn}})
mkdirSync('.local', {recursive: true})
writeFileSync('.local/store.jsonl', r.stdout)
const events = []
for (const line of r.stdout.split('\n')) {
  try { events.push(JSON.parse(line)) } catch { /* build output, shown below on failure */ }
}
const top = (action) => events.filter(e => e.Action === action && e.Test && !e.Test.includes('/')).map(e => e.Test)
const passed = top('pass')
const failed = top('fail')
const skipped = top('skip')
if (r.status !== 0 || failed.length) {
  process.stdout.write(events.filter(e => e.Action === 'output').map(e => e.Output).join('') || r.stdout)
  process.stderr.write(r.stderr)
}
assert.equal(r.status, 0, `go test ${PKG} exited ${r.status}`)
assert.deepEqual(failed, [], 'failed tests')
assert.deepEqual(skipped, [], 'tests were skipped: the database was not used')

const declared = readdirSync('internal/store').filter(f => f.endsWith('_test.go'))
  .flatMap(f => [...readFileSync(`internal/store/${f}`, 'utf8').matchAll(/^func (Test\w+)\(/gm)].map(m => m[1]))
assert.ok(declared.length >= 10, `only ${declared.length} tests declared in internal/store`)
// Tests that must exist by name: removing one must not go unnoticed.
for (const name of ['TestLibraryMatchesModel', 'TestTextPostgreSQLRejectsIsInvalid', 'TestOnlyOneConcurrentWriterWins', 'TestCandidatesNeverMissAMatch',
  'TestCandidatesPagingSurvivesFalsePositives', 'TestCandidatesLoadOnlyTheVersionsTheViewerSees', 'TestSlowStatementsAreCutOff',
  'TestCallerCancellationIsNotATimeout', 'TestOlderBuildOnANewerDatabase', 'TestMigrationWithoutATransaction', 'TestUpgradeKeepsExistingRows',
  'TestCandidatesTermsAreLiteral', 'TestSearchTextIsNormalizedWhateverTheLocale',
  'TestSaveTimeoutGrowsWithTheText', 'TestSessionStoreConformance', 'TestSessionsAtRest', 'TestSessionsNeedTheKeyTheyWereWrittenWith',
  'TestSessionKeyMustBeLongEnough', 'TestExpiredSessionsAreDeleted', 'TestCreateNeverReplacesAnotherSession', 'TestSessionQueriesClassifyTimeouts',
  'TestClaimIsHeldUntilItsTimeUpdateOrDelete', 'TestClaimGoesToExactlyOneOfManyServers',
  'TestSearchNeverReadsWhatTheViewerCannotSee', 'TestSearchTextAndSignatureMatchTheDatabase', 'TestSearchNeverMissesAPieceOfTheText',
  'TestTrackerRepositoryConformance', 'TestTrackerWritesAreWholeOrNotAtAll', 'TestTrackerTextPostgreSQLRejectsIsInvalid',
  'TestTrackerTimeoutsAndCancellation', 'TestTrackerListsUseIndexes']) {
  assert.ok(declared.includes(name), `${name} is no longer declared`)
}
// The model must really have enumerated every history of the configured
// length, not returned early: sum of A^k for k = 1..L, with A the alphabet size
// of knowledgetest and L the modelLength constant of the test.
const alphabet = readFileSync('internal/knowledge/knowledgetest/model.go', 'utf8').match(/^const Alphabet = "(\w+)"/m)?.[1]
const length = Number(readFileSync('internal/store/library_test.go', 'utf8').match(/^const modelLength = (\d+)/m)?.[1])
assert.ok(alphabet && length >= 1, 'cannot read the model alphabet or modelLength')
let histories = 0
for (let k = 1, n = 1; k <= length; k++) { n *= alphabet.length; histories += n }
const model = events.find(e => e.Test === 'TestLibraryMatchesModel' && /verified \d+ nonempty histories/.test(e.Output ?? ''))
assert.ok(model, 'TestLibraryMatchesModel did not enumerate histories')
assert.ok(model.Output.includes(`verified ${histories} nonempty histories through length ${length}`),
  `expected ${histories} histories through length ${length}, got: ${model.Output.trim()}`)
console.log('store:', model.Output.trim())
const missing = declared.filter(t => !passed.includes(t))
assert.deepEqual(missing, [], 'tests that did not report a pass')
console.log(`store: ${passed.length} PostgreSQL tests passed, 0 skipped, in ${seconds()}`)
