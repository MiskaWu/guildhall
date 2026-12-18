// Runs against a temporary overlay. No tracked file is changed.
import {mkdtempSync,readFileSync,writeFileSync,rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {resolve,join} from 'node:path'
import {spawnSync} from 'node:child_process'
import assert from 'node:assert/strict'
const source=resolve('internal/knowledge/catalog.go')
const original=readFileSync(source,'utf8')
const dir=mkdtempSync(join(tmpdir(),'guildhall-mutation-'))
const overlay=join(dir,'overlay.json')
const repl=join(dir,'catalog.go')
const run=(trace='',mutant=false)=>{
  const args=['test','-count=1','-run','^TestModel$']
  if(mutant)args.push('-overlay='+overlay)
  args.push('./internal/knowledge')
  const result=spawnSync('go',args,{encoding:'utf8',env:{...process.env,GUILDHALL_TRACE:trace}})
  if(result.error)throw result.error
  return {code:result.status,output:result.stdout+result.stderr}
}
try {
  writeFileSync(overlay,JSON.stringify({Replace:{[source]:repl}}))
  for(const [name,pattern] of [
    ['ignore revocation on read',/!r\.Allowed\s*\|\|\s*(?=version\s*<)/],
    ['accept late captures',/\s*\|\|\s*r\.Epoch\s*!=\s*e\.Epoch/]
  ]){
    const mutant=original.replace(pattern,'')
    assert.ok(mutant!==original,'update mutation site for '+name)
    writeFileSync(repl,mutant)
    const bad=run('',true)
    const match=bad.output.match(/GUILDHALL_TRACE=([GRABML]+) at [^\n]+/)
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
