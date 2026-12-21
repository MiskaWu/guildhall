// 映像的冒煙測試：把建好的映像、PostgreSQL 容器與 devidp（假登入服務）真的跑起來，驗：
//   一、/healthz 回的版本就是建置時帶進去的版本；網頁（/ 與它引用的資源）在映像裡；
//   二、以非 root 執行，容器的 HEALTHCHECK 能跑通（映像裡沒有 curl，由執行檔自己檢查）；
//   三、一次登入、上傳、搜尋、下載原檔走得通；
//   四、備份與還原演練，用的是部署用的腳本本身：deploy/backup.sh 匯出（失敗不留半份、記下匯出時的筆數與 sha256），
//       deploy/restore-drill.sh 還原到一次性的 PostgreSQL、用這個映像連上去，驗 /healthz 與「文件數、版本數和匯出時記下的一樣」
//       （備份檔被改一個位元組、或記錄的筆數不符，演練都要失敗）；再還原到另一個全新的資料庫：同一把金鑰，登入、文件、原檔都在；
//       金鑰換掉則所有人要重新登入、資料不受影響。
//   五、compose：用 deploy/compose.yaml 與 deploy/config.example.yaml（一個字都不改，密碼與金鑰全從金鑰檔來）起 Guildhall 與 PostgreSQL（podman compose），
//       驗兩個容器都 healthy、Guildhall 只綁 127.0.0.1、PostgreSQL 沒有對外的埠、資料在具名 volume、映像唯讀；
//       再對 compose 的資料庫容器跑一次備份腳本（備份目錄在另一個檔案系統時照常備份，在同一個時要拒絕）與還原演練。
//       沒有 podman compose 時明講跳過，不假裝通過。
// 它會建映像、起三個容器，要幾分鐘，所以不放進 node tools/verify.mjs；要的時候獨立執行：
//   node tools/image-smoke.mjs            建置（用目前的工作目錄，版本固定為 v0.0.0-smoke）並測試，結束時移除映像
//   node tools/image-smoke.mjs --keep     保留映像（除錯用）
// 需要 podman、Go、Node。所有容器用 --network host（rootless），埠隨機；容器自己起、自己收（Ctrl-C 也收）。
import {spawn,spawnSync} from 'node:child_process'
import {mkdtempSync,mkdirSync,writeFileSync,chmodSync,rmSync,readFileSync,readdirSync,statSync,existsSync} from 'node:fs'
import {createServer} from 'node:net'
import {tmpdir} from 'node:os'
import {join,resolve,dirname} from 'node:path'
import {randomBytes} from 'node:crypto'
import assert from 'node:assert/strict'
import {buildImage} from './image.mjs'
import {Session} from '../deploy/dev/login.mjs'

const VERSION='v0.0.0-smoke',IMAGE_NAME='guildhall-smoke',PG_IMAGE='docker.io/library/postgres:17.12@sha256:2c8b5bd9fc09bfde001dd6a6f7cd19294a20be098d555b64c945a1de8a233a49'
const keep=process.argv.includes('--keep')
const repo=resolve(import.meta.dirname,'..')
const work=mkdtempSync(join(resolve(process.env.TMPDIR||tmpdir()),'guildhall-smoke-'))
chmodSync(work,0o755) // 容器裡的非 root 使用者要讀得到掛進去的設定
const tag=`${process.pid}-${randomBytes(3).toString('hex')}`
const containers=[],procs=[],composeProjects=[]
const timings=[]
const t0=Date.now()
const sec=ms=>(ms/1000).toFixed(1)+'s'
const sleep=ms=>new Promise(r=>setTimeout(r,ms))
const podman=(args,opt={})=>spawnSync('podman',args,{encoding:'utf8',...opt})
const script=(name,args,opt={})=>spawnSync('bash',[join(repo,'deploy',name),...args],{encoding:'utf8',...opt})
const freePort=()=>new Promise((ok,fail)=>{const s=createServer();s.listen(0,'127.0.0.1',()=>{const p=s.address().port;s.close(()=>ok(p))});s.on('error',fail)})
async function step(name,fn){
  const t=Date.now()
  const out=await fn()
  timings.push([name,Date.now()-t])
  console.log(`  ${name}（${sec(Date.now()-t)}）`)
  return out
}
function cleanup(){
  for(const compose of composeProjects.splice(0))compose('down','-v','-t','0')
  for(const c of containers.splice(0))podman(['rm','-f','-t','0',c])
  for(const p of procs.splice(0))p.kill('SIGTERM')
  if(!keep)podman(['rmi','-f',`${IMAGE_NAME}:${VERSION}`])
  rmSync(work,{recursive:true,force:true})
}
for(const sig of ['SIGINT','SIGTERM','SIGHUP'])process.on(sig,()=>{cleanup();process.exit(1)})
process.on('exit',cleanup)

async function startPostgres(name){
  const port=await freePort(),password=randomBytes(12).toString('hex'),cname=`guildhall-smoke-${name}-${tag}`
  const r=podman(['run','-d','--rm','--name',cname,'--network','host','-e',`POSTGRES_PASSWORD=${password}`,'-e','POSTGRES_USER=postgres','-e','POSTGRES_DB=postgres','-e',`PGPORT=${port}`,'--tmpfs','/var/lib/postgresql/data',
    PG_IMAGE,'-c',`port=${port}`,'-c','listen_addresses=127.0.0.1','-c','fsync=off'])
  assert.equal(r.status,0,`podman run postgres 失敗：${r.stderr}`)
  containers.push(cname)
  const deadline=Date.now()+60_000
  while(podman(['exec',cname,'pg_isready','-h','127.0.0.1','-p',String(port),'-U','postgres','-q']).status!==0){
    assert.ok(Date.now()<deadline,'PostgreSQL 60 秒內沒有就緒');await sleep(200)
  }
  return {cname,port,password,url:`postgres://postgres:${password}@127.0.0.1:${port}/postgres?sslmode=disable`}
}

// 寫設定、起 Guildhall 容器。設定掛唯讀，金鑰走環境變數（和部署相同：映像與設定檔裡沒有金鑰）。
async function startApp(name,{db,issuer,sessionKey,clientSecret}){
  const port=await freePort(),dir=join(work,name);rmSync(dir,{recursive:true,force:true})
  mkdirSync(dir,{recursive:true});chmodSync(dir,0o755)
  writeFileSync(join(dir,'config.yaml'),`listen: 127.0.0.1:${port}
public_url: http://127.0.0.1:${port}
web_dir: /app/web
storage: postgres
database:
  url: ${db.url}
admin_groups: [dev-org/guildhall-admins]
groups:
  - {id: dev-org/everyone, name: 全體}
  - {id: dev-org/planning, name: 企劃組}
branding: {name: 冒煙測試}
auth:
  issuer: ${issuer}
  client_id: guildhall-dev-client
  client_secret_env: GUILDHALL_CLIENT_SECRET
  session_key_env: GUILDHALL_SESSION_KEY
  groups_claim: groups
`)
  chmodSync(join(dir,'config.yaml'),0o644)
  const cname=`guildhall-smoke-${name}-${tag}`
  const r=podman(['run','-d','--rm','--name',cname,'--network','host','-v',`${dir}:/etc/guildhall:ro`,
    '-e',`GUILDHALL_CLIENT_SECRET=${clientSecret}`,'-e',`GUILDHALL_SESSION_KEY=${sessionKey}`,`${IMAGE_NAME}:${VERSION}`])
  assert.equal(r.status,0,`podman run guildhall 失敗：${r.stderr}`)
  containers.push(cname)
  const base=`http://127.0.0.1:${port}`
  const deadline=Date.now()+60_000
  for(;;){
    try{if((await fetch(base+'/healthz')).ok)break}catch{}
    assert.ok(Date.now()<deadline,`Guildhall 60 秒內沒有起來：\n${podman(['logs',cname]).stderr}`);await sleep(200)
  }
  return {cname,base,port}
}
const stopApp=app=>{podman(['rm','-f','-t','5',app.cname]);containers.splice(containers.indexOf(app.cname),1)}

console.log(`映像冒煙測試（版本 ${VERSION}）`)
const idpPort=await freePort(),issuer=`http://127.0.0.1:${idpPort}`
const sessionKey=randomBytes(32).toString('base64'),clientSecret='dev-only-client-secret-not-a-real-secret'

const [db,]=await Promise.all([
  step('起 PostgreSQL 容器',()=>startPostgres('db')),
  step('編 devidp 並啟動',async()=>{
    const bin=join(work,'devidp')
    const b=spawnSync('go',['build','-o',bin,'./cmd/devidp'],{cwd:repo,encoding:'utf8'});assert.equal(b.status,0,b.stderr)
    const p=spawn(bin,['-listen',`127.0.0.1:${idpPort}`,'-issuer',issuer],{stdio:'ignore'});procs.push(p)
    for(let i=0;i<100;i++){try{if((await fetch(issuer+'/.well-known/openid-configuration')).ok)return}catch{await sleep(100)}}
    assert.fail('devidp 沒有起來')
  }),
])
await step('建置映像',()=>buildImage({context:repo,version:VERSION,name:IMAGE_NAME,quiet:true}))
const size=Number(podman(['image','inspect',`${IMAGE_NAME}:${VERSION}`,'--format','{{.Size}}']).stdout)
console.log(`  映像大小 ${(size/1e6).toFixed(1)} MB`)

const app=await step('起 Guildhall 容器',()=>startApp('app',{db,issuer,sessionKey,clientSecret}))

await step('一、版本與網頁',async()=>{
  const h=await (await fetch(app.base+'/healthz')).json()
  assert.deepEqual(h,{status:'ok',version:VERSION},'/healthz 的版本應等於建置時帶進去的版本')
  const home=await fetch(app.base+'/');assert.equal(home.status,200)
  const html=await home.text();assert.match(html,/<div id="root">/,'首頁應是前端的 index.html')
  const asset=html.match(/(?:src|href)="(\/assets\/[^"]+)"/)?.[1];assert.ok(asset,'首頁應引用 /assets/ 的資源')
  assert.equal((await fetch(app.base+asset)).status,200,`前端資源 ${asset} 應在映像裡`)
})

await step('二、非 root 與 HEALTHCHECK',async()=>{
  const user=podman(['inspect',app.cname,'--format','{{.Config.User}}']).stdout.trim()
  assert.match(user,/^[1-9]\d*(:\d+)?$/,`映像應指定非 root 的數字使用者，實際 ${JSON.stringify(user)}`)
  const top=podman(['top',app.cname,'user']).stdout.trim().split('\n').slice(1).map(s=>s.trim())
  assert.ok(top.length>0&&top.every(u=>u!=='root'&&u!=='0'),`容器內的行程不該是 root：${top}`)
  const hc=podman(['healthcheck','run',app.cname]);assert.equal(hc.status,0,`HEALTHCHECK 應通過：${hc.stdout}${hc.stderr}`)
  const cmd=podman(['inspect',app.cname,'--format','{{json .Config.Healthcheck.Test}}']).stdout
  assert.match(cmd,/-healthcheck/,'映像應定義 HEALTHCHECK')
  // 不健康時要失敗：把設定換成連不上的 listen 位址，同一個指令應以非 0 結束（避免檢查永遠綠）。
  const bad=podman(['exec',app.cname,'/app/guildhall-server','-healthcheck','-config','/nonexistent'])
  assert.notEqual(bad.status,0,'找不到設定時健康檢查應失敗')
})

const doc={}
await step('三、登入、上傳、搜尋、下載原檔',async()=>{
  const alice=new Session(app.base);await alice.login('alice')
  const me=await (await alice.fetch('/api/me')).json();assert.equal(me.name,'alice')
  const mark=`smoke${Date.now()}x${randomBytes(3).toString('hex')}`
  const text=`# 冒煙\n\n${mark} 的內容，含中文與 ☃。\n`
  const f=new FormData();f.append('file',new Blob([text]),`${mark}.md`);f.append('group','dev-org/planning');f.append('source','other');f.append('channel','冒煙');f.append('sharedOn',new Date().toISOString().slice(0,10))
  const up=await alice.fetch('/api/captures',{method:'POST',body:f}),upText=await up.text();assert.equal(up.status,201,upText)
  const {doc:id,version}=JSON.parse(upText)
  const found=await (await alice.fetch('/api/search?q='+encodeURIComponent(mark))).json()
  assert.equal(found.results.length,1);assert.equal(found.results[0].doc,id)
  const raw=await alice.fetch(`/api/docs/${id}/versions/${version}/raw`);assert.equal(raw.status,200)
  assert.equal(await raw.text(),text,'下載的原檔應與上傳的位元組相同')
  const bob=new Session(app.base);await bob.login('bob')
  assert.equal((await (await bob.fetch('/api/search?q='+encodeURIComponent(mark))).json()).results.length,0,'bob 不在企劃組，不該搜到')
  Object.assign(doc,{id,version,mark,text,cookies:alice.cookies})
})

await step('四、備份與還原演練（deploy/backup.sh、deploy/restore-drill.sh）',async()=>{
  const backupDir=join(work,'backup');mkdirSync(backupDir)
  const image=`${IMAGE_NAME}:${VERSION}`
  // 失敗不留半份：容器名稱不對，要非 0 結束、目錄裡什麼都沒有。
  const bad=script('backup.sh',['--dir',backupDir,'--container','guildhall-smoke-no-such','--allow-same-disk','--engine','podman'])
  assert.notEqual(bad.status,0,'容器不存在時備份要失敗');assert.deepEqual(readdirSync(backupDir),[],'失敗不能留下任何檔案')
  // 備份：資料庫容器用 --tmpfs 放資料，沒有 volume 路徑可比，所以明寫 --allow-same-disk（同一個檔案系統的檢查在 compose 那段跑）。
  const made=script('backup.sh',['--dir',backupDir,'--container',db.cname,'--allow-same-disk','--engine','podman'])
  assert.equal(made.status,0,made.stderr)
  const dumps=readdirSync(backupDir).filter(f=>f.endsWith('.dump'));assert.equal(dumps.length,1,'應有一份備份')
  const dumpFile=join(backupDir,dumps[0]),meta=JSON.parse(readFileSync(dumpFile+'.json','utf8'))
  assert.deepEqual([meta.counts.documents,meta.counts.versions,meta.counts.sharings],[1,1,1],'匯出時記下的筆數：一份文件、一個版本、一筆分享')
  assert.equal(meta.counts.raw_bytes,Buffer.byteLength(doc.text),'記下的原始檔位元組數就是上傳的那份')
  // 還原演練：還原到一次性的 PostgreSQL，用這個映像連上去，/healthz 與筆數都要對。
  const drill=script('restore-drill.sh',['--image',image,'--expect-version',VERSION,'--engine','podman',dumpFile])
  assert.equal(drill.status,0,drill.stdout+drill.stderr);assert.match(drill.stdout,/還原演練通過/)
  console.log('    '+drill.stdout.trim())
  // 演練要咬人：備份檔被改了一個位元組、或記錄的筆數不符，都要失敗。
  const tampered=Buffer.from(readFileSync(dumpFile));tampered[tampered.length>>1]^=0xff
  const badDump=join(backupDir,'tampered.dump');writeFileSync(badDump,tampered);writeFileSync(badDump+'.json',readFileSync(dumpFile+'.json'))
  const t=script('restore-drill.sh',['--image',image,'--engine','podman',badDump]);assert.notEqual(t.status,0);assert.match(t.stderr,/sha256/,'被改過的備份要在 sha256 就擋下')
  const wrong=JSON.parse(readFileSync(dumpFile+'.json','utf8'));wrong.counts.documents+=1
  const wrongDump=join(backupDir,'wrongcount.dump');writeFileSync(wrongDump,readFileSync(dumpFile));writeFileSync(wrongDump+'.json',JSON.stringify(wrong))
  const w=script('restore-drill.sh',['--image',image,'--engine','podman',wrongDump]);assert.notEqual(w.status,0);assert.match(w.stderr,/筆數/,'筆數對不上要失敗')
  assert.equal(podman(['ps','-a','--format','{{.Names}}']).stdout.split('\n').filter(n=>n.startsWith('guildhall-drill-')).length,0,'演練的一次性容器要全部收掉（含失敗時）')
  // 還原到另一個全新的資料庫，同一把金鑰：登入、文件、原檔都在；金鑰換掉則要重新登入、資料不受影響。
  const db2=await startPostgres('db2')
  const restore=spawnSync('podman',['exec','-i',db2.cname,'pg_restore','-U','postgres','-h','127.0.0.1','-p',String(db2.port),'-d','postgres','--no-owner','--exit-on-error'],{input:readFileSync(dumpFile)})
  assert.equal(restore.status,0,restore.stderr.toString())
  const app2=await startApp('app2',{db:db2,issuer,sessionKey,clientSecret})
  const same=new Session(app2.base);same.cookies=new Map(doc.cookies)
  assert.equal((await same.fetch('/api/me')).status,200,'同一把金鑰：還原後原本的登入仍有效（工作階段在資料庫裡）')
  const found=await (await same.fetch('/api/search?q='+encodeURIComponent(doc.mark))).json()
  assert.equal(found.results.length,1,'還原後文件還在、搜得到')
  const raw=await same.fetch(`/api/docs/${doc.id}/versions/${doc.version}/raw`)
  assert.equal(await raw.text(),doc.text,'原檔跟著備份回來（versions.raw 在同一份匯出裡）')
  stopApp(app2)
  const app3=await startApp('app3',{db:db2,issuer,sessionKey:randomBytes(32).toString('base64'),clientSecret})
  const old=new Session(app3.base);old.cookies=new Map(doc.cookies)
  assert.equal((await old.fetch('/api/me')).status,401,'金鑰換掉後舊的登入讀不回來，要重新登入')
  const fresh=new Session(app3.base);await fresh.login('alice')
  assert.equal((await (await fresh.fetch('/api/search?q='+encodeURIComponent(doc.mark))).json()).results.length,1,'金鑰換掉不影響資料')
  stopApp(app3)
})

await step('五、compose（deploy/compose.yaml）',async()=>{
  const probe=podman(['compose','version'])
  if(probe.status!==0){console.log('    跳過：沒有可用的 podman compose（需要 docker-compose 外掛或 podman-compose）');return}
  const image=`localhost/${IMAGE_NAME}:${VERSION}`,project=`guildhall-smoke-${tag}`
  const dir=join(work,'compose');mkdirSync(join(dir,'secrets'),{recursive:true,mode:0o700});chmodSync(dir,0o755)
  const dbPassword=randomBytes(12).toString('hex')+':p@ss/w?rd#%' // 含網址裡的特殊字元：Guildhall 把它組進連線網址時要正確跳脫，連不上資料庫就起不來
  // 金鑰檔：rootless 的做法——檔案 0444、放在只有部署者進得去的 0700 目錄（容器內的非 root 使用者是「其他人」，個別掛進去的檔案讀得到）。
  for(const [name,value] of [['db_password',dbPassword],['session_key',randomBytes(32).toString('base64')],['login_state_key',randomBytes(32).toString('base64')],['client_secret',randomBytes(18).toString('hex')]]){
    writeFileSync(join(dir,'secrets',name),value+'\n');chmodSync(join(dir,'secrets',name),0o444)
  }
  // 設定直接用部署範本，一個字都不改：它沒有任何秘密，密碼與金鑰全從上面的檔案來。
  const example=readFileSync(join(repo,'deploy/config.example.yaml'),'utf8');assert.doesNotMatch(example,/CHANGE-ME/)
  writeFileSync(join(dir,'config.yaml'),example);chmodSync(join(dir,'config.yaml'),0o644)
  const port=await freePort(),dbName=`${project}-db`,appName=`${project}-app`
  writeFileSync(join(dir,'env'),`GUILDHALL_IMAGE=${image}\nGUILDHALL_CONFIG=${join(dir,'config.yaml')}\nGUILDHALL_SECRETS_DIR=${join(dir,'secrets')}\nGUILDHALL_PORT=${port}\nGUILDHALL_CONTAINER=${appName}\nGUILDHALL_DB_CONTAINER=${dbName}\n`)
  const compose=(...args)=>podman(['compose','-p',project,'-f',join(repo,'deploy/compose.yaml'),'--env-file',join(dir,'env'),...args],{maxBuffer:64*1024*1024})
  composeProjects.push(compose)
  const up=compose('up','-d');assert.equal(up.status,0,`compose up 失敗：${up.stdout}${up.stderr}`)
  for(const name of [dbName,appName]){
    const deadline=Date.now()+120_000
    while(podman(['inspect',name,'--format','{{.State.Health.Status}}']).stdout.trim()!=='healthy'){
      assert.ok(Date.now()<deadline,`${name} 兩分鐘內沒有 healthy：\n${podman(['logs',name]).stderr}`);await sleep(500)
    }
  }
  const health=await (await fetch(`http://127.0.0.1:${port}/healthz`)).json();assert.deepEqual(health,{status:'ok',version:VERSION})
  // 網路面：Guildhall 只綁 127.0.0.1；PostgreSQL 沒有任何對外的埠。
  const appPorts=podman(['inspect',appName,'--format','{{json .NetworkSettings.Ports}}']).stdout
  assert.match(appPorts,new RegExp(`"HostIp":"127\\.0\\.0\\.1","HostPort":"${port}"`),`Guildhall 要綁 127.0.0.1：${appPorts}`)
  assert.doesNotMatch(appPorts,/"HostIp":"(0\.0\.0\.0|)"/,'Guildhall 不能綁所有網卡')
  const dbPorts=JSON.parse(podman(['inspect',dbName,'--format','{{json .NetworkSettings.Ports}}']).stdout)
  assert.ok(Object.values(dbPorts).every(v=>v===null||v.length===0),`PostgreSQL 不能有對外的埠：${JSON.stringify(dbPorts)}`)
  // 資料在具名 volume；映像唯讀；非 root。
  const mount=JSON.parse(podman(['inspect',dbName,'--format','{{json .Mounts}}']).stdout).find(m=>m.Destination==='/var/lib/postgresql/data')
  assert.ok(mount&&mount.Type==='volume'&&mount.Name===`${project}_guildhall-pgdata`,`資料要放具名 volume：${JSON.stringify(mount)}`)
  assert.equal(podman(['inspect',appName,'--format','{{.HostConfig.ReadonlyRootfs}}']).stdout.trim(),'true','Guildhall 的根檔案系統要唯讀')
  // 備份腳本對 compose 的資料庫容器：備份目錄在另一個檔案系統時照常備份，在同一個檔案系統時拒絕。
  const volDev=statSync(mount.Source).dev
  // 反例：在資料 volume 的旁邊建一個目錄，一定和資料在同一個檔案系統，備份要被拒絕、且什麼都不留。
  const sameDir=join(dirname(mount.Source),'guildhall-smoke-same-disk-'+tag);mkdirSync(sameDir)
  let refused=0
  try{
    assert.equal(statSync(sameDir).dev,volDev)
    const r=script('backup.sh',['--dir',sameDir,'--container',dbName,'--engine','podman'])
    assert.notEqual(r.status,0,'備份目錄和資料在同一個檔案系統：要拒絕');assert.match(r.stderr,/同一個檔案系統/);assert.deepEqual(readdirSync(sameDir),[],'拒絕時不能留下任何檔案');refused++
    // 明寫 --allow-same-disk 才放行。
    const ok=script('backup.sh',['--dir',sameDir,'--container',dbName,'--allow-same-disk','--engine','podman']);assert.equal(ok.status,0,ok.stderr)
  }finally{rmSync(sameDir,{recursive:true,force:true})}
  // 正例：另一個檔案系統（/dev/shm 是記憶體檔案系統，只用來驗檢查，不是真的備份位置）照常備份，並接著做還原演練。
  let backedUp=0
  if(existsSync('/dev/shm')){
    const shm=mkdtempSync('/dev/shm/guildhall-smoke-')
    try{
      assert.notEqual(statSync(shm).dev,volDev)
      const r=script('backup.sh',['--dir',shm,'--container',dbName,'--engine','podman']);assert.equal(r.status,0,r.stderr);backedUp++
      const dump=join(shm,readdirSync(shm).find(f=>f.endsWith('.dump')))
      const drill=script('restore-drill.sh',['--image',image,'--expect-version',VERSION,'--engine','podman',dump]);assert.equal(drill.status,0,drill.stdout+drill.stderr)
    }finally{rmSync(shm,{recursive:true,force:true})}
  }
  assert.equal(refused,1,'同一個檔案系統的反例沒有測到')
  console.log(`    同一個檔案系統檢查：照常備份 ${backedUp} 個目錄、拒絕 ${refused} 個目錄`)
  const down=compose('down','-v');assert.equal(down.status,0,down.stderr);composeProjects.pop()
})

const total=Date.now()-t0
console.log(`冒煙測試通過：${sec(total)}（${timings.map(([n,ms])=>`${n} ${sec(ms)}`).join('；')}）`)
// devidp 是背景子行程，不明寫結束的話 Node 會一直等它；exit 事件會負責收容器與子行程。
process.exit(0)
