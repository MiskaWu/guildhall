// Run from repository root with Go 1.25+ and Node 24+. Never allow a
// replay environment variable to silently narrow an acceptance run.
// Every tools/checks/*.mjs is run after the core checks, in file-name order;
// a check fails by exiting non-zero.
import {spawnSync} from 'node:child_process'
import {mkdirSync,writeFileSync,readdirSync,existsSync} from 'node:fs'
import {resolve,join} from 'node:path'
import assert from 'node:assert/strict'
const dir=resolve('.local/tmp')
mkdirSync(dir,{recursive:true})
const env={...process.env,TEMP:dir,TMP:dir,TMPDIR:dir,GUILDHALL_TRACE:'',GOTOOLCHAIN:'local'}
function execute(cmd,args,log){
  const result=spawnSync(cmd,args,{env,encoding:'utf8',maxBuffer:16*1024*1024})
  if(result.error)throw result.error
  if(log)writeFileSync(log,result.stdout)
  if(!log||result.status!==0)process.stdout.write(result.stdout)
  process.stderr.write(result.stderr)
  assert.equal(result.status,0,cmd+' '+args.join(' '))
  return result.stdout
}
const packages=execute('go',['list','-f','{{.Dir}}','./...'],'.local/go-packages.txt').trim().split('\n')
const dirty=execute('gofmt',['-l',...packages])
assert.equal(dirty.trim(),'','run gofmt')
execute('go',['vet','./...'])
const lines=execute('go',['test','-count=1','-json','./...'],'.local/acceptance.jsonl').trim().split('\n').map(s=>JSON.parse(s))
const passed=lines.filter(r=>r.Action==='pass'&&r.Test).map(r=>r.Test)
for(const name of ['TestModel','TestOfficeParts','TestWorkflow','TestRemovedSourceAndFailedImport'])assert.ok(passed.includes(name),name)
const model=lines.find(r=>r.Test==='TestModel'&&/verified \d+ nonempty histories/.test(r.Output??''))
assert.ok(model,'TestModel must enumerate histories')
console.log('Go passed:',passed.length,'tests ·',model.Output.trim())
execute(process.execPath,['--test','web/src/core/target.test.mts'])
execute(process.execPath,['tools/mutation.mjs'])
const checks=existsSync('tools/checks')?readdirSync('tools/checks').filter(f=>f.endsWith('.mjs')).sort():[]
for(const check of checks){
  console.log('check:',check)
  execute(process.execPath,[join('tools/checks',check)])
}
console.log('Verification passed')
