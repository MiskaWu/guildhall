// Run from repository root with Node 24+. The Go version is declared once, in go.mod;
// every Go command here is pinned to exactly that toolchain (a host with a different
// Go downloads it), so a local run and CI use the same Go. Never allow a
// replay environment variable to silently narrow an acceptance run.
// Every tools/checks/*.mjs is run after the core checks, in file-name order;
// a check fails by exiting non-zero.
import {spawnSync} from 'node:child_process'
import {mkdirSync,writeFileSync,readdirSync,existsSync,readFileSync} from 'node:fs'
import {resolve,join} from 'node:path'
import assert from 'node:assert/strict'
const dir=resolve('.local/tmp')
mkdirSync(dir,{recursive:true})
const goMod=readFileSync('go.mod','utf8').match(/^go\s+(\d+\.\d+\.\d+)\s*$/m)
assert.ok(goMod,'go.mod must declare a full Go version (go X.Y.Z)')
const env={...process.env,TEMP:dir,TMP:dir,TMPDIR:dir,GUILDHALL_TRACE:'',GOTOOLCHAIN:'go'+goMod[1]}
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
const gofmt=join(execute('go',['env','GOROOT']).trim(),'bin','gofmt')
const dirty=execute(gofmt,['-l',...packages])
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
