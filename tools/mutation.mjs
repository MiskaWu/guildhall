// Runs against a temporary overlay. No tracked file is changed.
// Every mutation plants one deliberate mistake in the rules (library.go) and
// must be caught by the model with a shortest trace that replays, while the
// real program passes the same trace.
import {mkdtempSync,readFileSync,writeFileSync,rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {resolve,join} from 'node:path'
import {spawnSync} from 'node:child_process'
import assert from 'node:assert/strict'
const source=resolve('internal/knowledge/library.go')
const original=readFileSync(source,'utf8')
const dir=mkdtempSync(join(tmpdir(),'guildhall-mutation-'))
const overlay=join(dir,'overlay.json')
const repl=join(dir,'library.go')
const run=(trace='',mutant=false)=>{
  const args=['test','-count=1','-run','^TestModel$']
  if(mutant)args.push('-overlay='+overlay)
  args.push('./internal/knowledge')
  const result=spawnSync('go',args,{encoding:'utf8',env:{...process.env,GUILDHALL_TRACE:trace}})
  if(result.error)throw result.error
  return {code:result.status,output:result.stdout+result.stderr}
}
const mutations=[
  ['ignore revocation on read and search',/if !d\.Allowed \{\s*return nil\s*\}\s*(?=var out \[\]Sharing)/,''],
  ['accept late captures',/d\.Epoch != c\.Epoch/,'false'],
  ['skip the group check',/v\.Admin \|\| slices\.Contains\(v\.Groups, s\.Group\)/,'true'],
  ['match the latest version instead of the pinned one',/pinned\(d, s\.Version\)/,'pinned(d, len(d.Versions))'],
  ['mark a re-grant as missing instead of restored',/d\.Restored = true/,'d.Missing = true'],
  ['start every snippet at the beginning',/skip = max\(0, utf8\.RuneCountInString\(lower\[:i\]\)-24\)/,'skip = 0'],
  ['call content the same when only the bytes match',/\s*\|\|\s*d\.Versions\[n-1\]\.Title != c\.Title\s*\|\|\s*d\.Versions\[n-1\]\.Author != c\.Author/,''],
  ['accept a missing report under a stale epoch',/d\.Epoch != c\.Epoch/,'d.Epoch != c.Epoch && c.Action != Missing'],
  ['skip the visibility check on upload',/if !sees\(\*d, v\) \{\s*return false, ErrNotFound\s*\}/,''],
  ['compare an upload with the latest of all versions',/base := latestFor\(\*d, v\)/,'base := len(d.Versions)'],
  ['keep the recorder the caller wrote',/s\.RecordedBy = c\.Recorder/,'if s.RecordedBy == (Recorder{}) {\n\t\ts.RecordedBy = c.Recorder\n\t}'],
  ['let anyone who sees a sharing say who shared it',/!v\.Admin && old\.RecordedBy\.Subject != v\.Subject/,'false'],
  ['take the corrected name as the recorder',/fixed\.SharedBy = name/,'fixed.SharedBy, fixed.RecordedBy.Name = name, name'],
  ['do not check the source of a source capture',/case Capture:\s*return cp\.validate\(\)/,'case Capture:\n\t\tcp.Sharing.Source = "other"\n\t\treturn cp.validate()'],
]
try {
  writeFileSync(overlay,JSON.stringify({Replace:{[source]:repl}}))
  for(const [name,pattern,replacement] of mutations){
    const mutant=original.replace(pattern,replacement)
    assert.ok(mutant!==original,'update mutation site for '+name)
    writeFileSync(repl,mutant)
    const bad=run('',true)
    const match=bad.output.match(/GUILDHALL_TRACE=([GRABCMLTSUN]+)(?: at |: )[^\n]+/)
    assert.ok(bad.code===1&&match,bad.output)
    const replay=run(match[1],true)
    assert.ok(replay.code===1&&replay.output.includes(match[0]),replay.output)
    const good=run(match[1])
    assert.equal(good.code,0,good.output)
    console.log(name,'=>',match[0],'=> clean replay passed')
    if(name==='accept late captures'){
      const afterRegrant=run('GARGL',true)
      assert.ok(afterRegrant.code===1&&afterRegrant.output.includes('at GARGL:'),afterRegrant.output)
      assert.equal(run('GARGL').code,0)
      console.log('stale write after re-grant => GUILDHALL_TRACE=GARGL => clean replay passed')
    }
  }
} finally {rmSync(dir,{recursive:true,force:true})}
