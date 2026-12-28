// Counterexamples for the team overview (port.go rules 50 to 54). Each
// mutation plants one deliberate mistake, in the rules, the in-memory sums or
// the SQL, and the model in trackertest has to say what differs: a mistake
// that only breaks the build or the query does not count as caught.
// Runs against temporary overlays. No tracked file is changed.
import {mkdtempSync, readFileSync, writeFileSync, rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {resolve, join} from 'node:path'
import {spawn} from 'node:child_process'
import assert from 'node:assert/strict'
import {postgres} from '../postgres.mjs'

const dir = mkdtempSync(join(tmpdir(), 'guildhall-overview-'))
const files = {
  rules: 'internal/tracker/overview.go',
  memory: 'internal/tracker/overview_memory.go',
  sql: 'internal/store/tracker_overview.go',
}
const sources = Object.fromEntries(Object.entries(files).map(([k, f]) => [k, readFileSync(resolve(f), 'utf8')]))
const dsn = postgres()

const run = (database, overlay) => new Promise((done, fail) => {
  const args = ['test', '-count=1', '-vet=off', '-run', database ? '^TestTrackerOverview$' : '^TestOverview$']
  if (overlay) args.push('-overlay=' + overlay)
  const child = spawn('go', [...args, database ? './internal/store' : './internal/tracker'], {env: {...process.env, GUILDHALL_PG_DSN: database ? dsn : ''}})
  let output = ''
  child.stdout.on('data', (d) => (output += d))
  child.stderr.on('data', (d) => (output += d))
  child.on('error', fail)
  child.on('close', (code) => done({code, output}))
})

const mutations = [
  // [what goes wrong, file, original, mistake]
  ['days are counted in hours, not dates', 'rules', 'int(Date(to).Sub(Date(from)) / (24 * time.Hour))', 'int(to.Sub(from) / (24 * time.Hour))'],
  ['dates are those of UTC', 'rules', 'y, m, d := t.In(taipei).Date()', 'y, m, d := t.UTC().Date()'],
  ['weeks begin on Sunday', 'rules', '+6)%7', '+7)%7'],
  ['due soon lasts a day longer', 'rules', 'SoonDays    = 3', 'SoonDays    = 4'],
  ['deactivated people can look', 'rules', 'if !me.Person.Active {', 'if me.Person.Subject == "" {'],
  ['deactivated people lose their row', 'rules', 'if h, ok := bySubject[p.Subject]; ok {', 'if h, ok := bySubject[p.Subject]; ok && p.Active {'],
  ['tickets nobody holds are left out', 'rules', 'if h, ok := bySubject[""]; ok {', 'if h, ok := bySubject[""]; ok && false {'],
  ['deactivated people with nothing are named', 'rules', '} else if p.Active {', '} else {'],
  ['comments and edits make a state younger', 'memory', '(e.Kind == Created || e.Kind == Moved)', 'e.Kind != ""'],
  ['a ticket under review is held by the assignee', 'memory', 'holder = t.Reviewer', 'holder = t.Assignee'],
  ['due today is overdue', 'memory', 't.Due < today.Format', 't.Due <= today.Format'],
  ['of equals the higher number is shown', 'memory', 'days > h.Longest.Days', 'days >= h.Longest.Days'],
  ['the upper median', 'memory', 'list[(len(list)-1)/2]', 'list[len(list)/2]'],
  ['the first moment of a week is left out', 'memory', '!t.Created.Before(from)', 't.Created.After(from)'],
  ['the list of those sent back has no end', 'memory', 'min(len(out.SentBack), MaxSentBack)', 'len(out.SentBack)'],
  ['SQL: dates are not those of Taipei', 'sql', '(e.at AT TIME ZONE $5)::date', "(e.at AT TIME ZONE $5 - interval '8 hours')::date"],
  ['SQL: comments and edits make a state younger', 'sql', "e.kind IN ('created', 'moved')", "e.kind <> ''"],
  ['SQL: a ticket under review is held by the assignee', 'sql', "WHEN s.category = 'review' THEN t.reviewer", "WHEN s.category = '' THEN t.reviewer"],
  ['SQL: due today is overdue', 'sql', 'WHERE due < $4::date)', 'WHERE due <= $4::date)'],
  ['SQL: of equals the higher number is shown', 'sql', '(array_agg(id ORDER BY days DESC, id))[1]', '(array_agg(id ORDER BY days DESC, id DESC))[1]'],
  ['SQL: not the median', 'sql', 'percentile_disc(0.5)', 'percentile_disc(0.75)'],
  ['SQL: a midnight belongs to two weeks', 'sql', 'created < w.until)', 'created <= w.until)'],
  ['SQL: the least often sent back come first', 'sql', 'ORDER BY count(*) DESC, t.id', 'ORDER BY count(*), t.id'],
]

async function check([name, file, original, mistake], i) {
  assert.equal(sources[file].split(original).length, 2, 'update mutation site for: ' + name)
  const copy = join(dir, i + '.go'), overlay = join(dir, i + '.json')
  writeFileSync(copy, sources[file].replace(original, () => mistake))
  writeFileSync(overlay, JSON.stringify({Replace: {[resolve(files[file])]: copy}}))
  const {code, output} = await run(file === 'sql', overlay)
  assert.notEqual(code, 0, `not caught: ${name}`)
  // The model names what differs; anything else failed for another reason.
  assert.match(output, /want |progress for |quality for /, `${name}: failed without a difference from the model:\n${output.slice(-4000)}`)
}

try {
  for (const database of [false, true]) {
    const {code, output} = await run(database)
    assert.equal(code, 0, `the real program fails:\n${output}`)
  }
  let next = 0
  await Promise.all(Array.from({length: 4}, async () => {
    while (next < mutations.length) {
      const i = next++
      await check(mutations[i], i)
    }
  }))
  console.log(`overview: ${mutations.length} mistakes, every one caught by the model`)
} finally {
  rmSync(dir, {recursive: true, force: true})
}
