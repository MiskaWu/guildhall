// Go 的版本只在 go.mod 宣告一次；其餘各處（驗收用的 Go、容器映像、CI、e2e 腳本、文件）都要照它走。
// 任何一處對不上就紅：本機、CI、映像各用各台裝的版本，曾讓只在新版 Go 才過的測試溜進 GitHub。
// 規則寫成純函式 problems()，先用一組正常輸入與一批反例自測（規則本身會咬人），再套到真正的檔案。
import {readFileSync,readdirSync,existsSync,statSync} from 'node:fs'
import {spawnSync} from 'node:child_process'
import {join,relative,resolve,dirname} from 'node:path'
import {fileURLToPath} from 'node:url'
import assert from 'node:assert/strict'

const root=resolve(dirname(fileURLToPath(import.meta.url)),'../..')
const self=relative(root,fileURLToPath(import.meta.url))

// inputs: {goMod, containerfile, workflow, env, goVersion, scripts:[{path,text}], docs:[{path,text}]}
export function problems(x){
  const out=[]
  const declared=[...x.goMod.matchAll(/^go\s+(\S+)\s*$/gm)].map(m=>m[1])
  if(declared.length!==1||!/^\d+\.\d+\.\d+$/.test(declared[0])){
    out.push(`go.mod 必須剛好有一行完整的 go X.Y.Z（目前：${declared.join(',')||'沒有'}）`)
    return out
  }
  const ver=declared[0]
  if(/^toolchain\s/m.test(x.goMod))out.push('go.mod 不能有 toolchain 行：版本只在 go 那一行宣告一次')

  // 容器映像：Go 的基底映像要是同一個版本、釘 digest；建置時不下載別版。
  const froms=[...x.containerfile.matchAll(/^FROM\s+(\S+)/gm)].map(m=>m[1]).filter(f=>/(^|\/)golang:/.test(f))
  if(froms.length===0)out.push('Containerfile 沒有 golang 基底映像')
  for(const f of froms){
    const m=f.match(/^docker\.io\/library\/golang:([^@\s]+)@sha256:[0-9a-f]{64}$/)
    if(!m){out.push(`Containerfile 的 golang 映像要寫完整名稱並釘 digest：${f}`);continue}
    if(!(m[1]===ver||m[1].startsWith(ver+'-')))out.push(`Containerfile 的 Go 是 ${m[1]}，go.mod 是 ${ver}`)
  }
  for(const m of x.containerfile.matchAll(/GOTOOLCHAIN=(\S+)/g))if(m[1]!=='local')out.push(`Containerfile 的 GOTOOLCHAIN 只能是 local，不是 ${m[1]}`)

  // CI：版本一律從 go.mod 讀。
  const setups=(x.workflow.match(/uses:\s*actions\/setup-go@/g)||[]).length
  const files=(x.workflow.match(/^\s*go-version-file:\s*go\.mod\s*$/gm)||[]).length
  if(setups===0)out.push('CI 沒有 setup-go')
  if(files!==setups)out.push(`CI 有 ${setups} 個 setup-go，但只有 ${files} 個用 go-version-file: go.mod`)
  if(/^\s*go-version\s*:/m.test(x.workflow))out.push('CI 不能另寫 go-version，要用 go-version-file: go.mod')
  if(/GOTOOLCHAIN/.test(x.workflow))out.push('CI 不要另設 GOTOOLCHAIN：驗收主程式會從 go.mod 設定')

  // 驗收主程式實際給 Go 的環境（這支檢查由它執行，環境是繼承來的）。
  if(x.env.GOTOOLCHAIN!==`go${ver}`)out.push(`驗收用的 GOTOOLCHAIN 是 ${x.env.GOTOOLCHAIN??'沒設'}，應為 go${ver}（請從 node tools/verify.mjs 執行）`)
  if(x.goVersion!==`go${ver}`)out.push(`驗收實際用的 Go 是 ${x.goVersion}，go.mod 是 go${ver}`)

  // 腳本：不寫死 local，也不寫死另一個版本（Containerfile 的 GOTOOLCHAIN=local 另有上面的規則）。
  for(const s of x.scripts){
    if(/GOTOOLCHAIN\W{1,6}local\b/.test(s.text))out.push(`${s.path} 把 GOTOOLCHAIN 設成 local：版本要照 go.mod`)
    for(const m of s.text.matchAll(/\bgo(1\.\d+(?:\.\d+)?)\b/g))if(m[1]!==ver)out.push(`${s.path} 寫死了 go${m[1]}，go.mod 是 go${ver}`)
  }
  // 文件：提到 Go 版本號的地方要等於 go.mod。
  for(const d of x.docs)for(const m of d.text.matchAll(/\bGo (\d+\.\d+(?:\.\d+)?)/g))if(m[1]!==ver)out.push(`${d.path} 寫「Go ${m[1]}」，go.mod 是 ${ver}`)
  return out
}

// ---- 先自測規則：正常輸入要沒事，每個反例都要被抓到 ----
const good={
  goMod:'module guildhall\n\ngo 1.26.5\n',
  containerfile:'FROM docker.io/library/node:24-bookworm-slim@sha256:'+'a'.repeat(64)+' AS web\nFROM docker.io/library/golang:1.26.5-bookworm@sha256:'+'b'.repeat(64)+' AS server\nENV CGO_ENABLED=0 GOTOOLCHAIN=local\n',
  workflow:'steps:\n  - uses: actions/setup-go@abc # v7\n    with:\n      go-version-file: go.mod\n      cache: false\n',
  env:{GOTOOLCHAIN:'go1.26.5'},
  goVersion:'go1.26.5',
  scripts:[{path:'tools/x.mjs',text:"const env={...process.env,GOTOOLCHAIN:'go'+v}"}],
  docs:[{path:'README.md',text:'需要 Go（版本只寫在 go.mod）'}],
}
assert.deepEqual(problems(good),[],'正常輸入不該有問題')
const bad={
  'go.mod 有 toolchain 行':{...good,goMod:good.goMod+'toolchain go1.27.0\n'},
  'go.mod 只寫兩段版本':{...good,goMod:'go 1.26\n'},
  'go.mod 沒有 go 行':{...good,goMod:'module guildhall\n'},
  'Containerfile 還是 1.25':{...good,containerfile:good.containerfile.replace('1.26.5-bookworm','1.25-bookworm')},
  'Containerfile 用浮動標籤':{...good,containerfile:good.containerfile.replace('1.26.5-bookworm','1.26-bookworm')},
  'Containerfile 沒釘 digest':{...good,containerfile:good.containerfile.replace(/(golang:1\.26\.5-bookworm)@sha256:b+/,'$1')},
  'Containerfile 沒有 golang':{...good,containerfile:'FROM docker.io/library/node:24@sha256:'+'a'.repeat(64)+'\n'},
  'Containerfile 的 GOTOOLCHAIN 不是 local':{...good,containerfile:good.containerfile.replace('GOTOOLCHAIN=local','GOTOOLCHAIN=auto')},
  'CI 另寫 go-version':{...good,workflow:good.workflow+'      go-version: "1.25"\n'},
  'CI 沒用 go-version-file':{...good,workflow:good.workflow.replace('go-version-file: go.mod','node-version: 24')},
  'CI 讀別的檔案':{...good,workflow:good.workflow.replace('go-version-file: go.mod','go-version-file: tools/go.mod')},
  'CI 沒有 setup-go':{...good,workflow:'steps:\n  - run: go test ./...\n'},
  'CI 另設 GOTOOLCHAIN':{...good,workflow:good.workflow+'    env:\n      GOTOOLCHAIN: local\n'},
  '驗收的 GOTOOLCHAIN 是 local':{...good,env:{GOTOOLCHAIN:'local'}},
  '驗收的 GOTOOLCHAIN 沒設':{...good,env:{}},
  '驗收的 GOTOOLCHAIN 是別版':{...good,env:{GOTOOLCHAIN:'go1.25.0'}},
  '實際跑的 Go 不是 go.mod 的版本':{...good,goVersion:'go1.26.4'},
  '腳本設成 local':{...good,scripts:[{path:'v.mjs',text:"GOTOOLCHAIN:'local'"}]},
  '腳本設成 local（等號寫法）':{...good,scripts:[{path:'v.sh',text:'export GOTOOLCHAIN=local'}]},
  '腳本寫死別版':{...good,scripts:[{path:'v.mjs',text:"env.GOTOOLCHAIN='go1.25.0'"}]},
  '文件寫舊版':{...good,docs:[{path:'README.md',text:'需要 Go 1.25 以上'}]},
  '文件寫兩段版本':{...good,docs:[{path:'README.md',text:'需要 Go 1.26'}]},
}
for(const [name,input] of Object.entries(bad))assert.ok(problems(input).length>0,`反例沒被抓到：${name}`)
// 文件寫對的版本號不該被誤判。
assert.deepEqual(problems({...good,docs:[{path:'README.md',text:'需要 Go 1.26.5'}]}),[])

// ---- 套到真正的檔案 ----
const read=p=>readFileSync(join(root,p),'utf8')
function walk(dir,keep){
  const out=[]
  for(const name of readdirSync(join(root,dir))){
    if(name==='node_modules'||name.startsWith('.'))continue
    const rel=join(dir,name),st=statSync(join(root,rel))
    if(st.isDirectory())out.push(...walk(rel,keep))
    else if(keep(rel))out.push(rel)
  }
  return out
}
const scriptPaths=[...walk('tools',p=>/\.(mjs|sh)$/.test(p)),...walk('web/e2e',p=>/\.(mjs|sh)$/.test(p)),...walk('deploy',p=>/\.(mjs|sh|yaml)$/.test(p))]
  .filter(p=>p!==self&&existsSync(join(root,p)))
const docPaths=['README.md',...walk('deploy',p=>p.endsWith('.md'))]
const goVer=spawnSync('go',['env','GOVERSION'],{cwd:root,encoding:'utf8'})
assert.equal(goVer.status,0,goVer.stderr)
const found=problems({
  goMod:read('go.mod'),
  containerfile:read('deploy/Containerfile'),
  workflow:read('.github/workflows/verify.yml'),
  env:process.env,
  goVersion:goVer.stdout.trim(),
  scripts:scriptPaths.map(p=>({path:p,text:read(p)})),
  docs:docPaths.map(p=>({path:p,text:read(p)})),
})
assert.deepEqual(found,[],'Go 版本沒有統一：\n'+found.join('\n'))
console.log(`goversion check ok（go.mod ${read('go.mod').match(/^go\s+(\S+)/m)[1]}；實際 ${goVer.stdout.trim()}；${Object.keys(bad).length} 個反例）`)
