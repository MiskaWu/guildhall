// 後端冒煙檢查：實際編出 cmd/server、用設定檔啟動，打幾支不需要外部服務的路由。
// 提供者故意指向連不上的位址：服務必須照常起來，只有登入回 502。
// 完整的「登入、上傳、看不到、撤下」故事需要登入，由 Go 測試（internal/server）與 deploy/dev/smoke.sh 跑；
// 這裡驗的是真的編出來的執行檔：版本、儲存選擇的啟動規則、種子資料、未登入時每條知識庫路由都被擋。
import {spawn,spawnSync} from 'node:child_process'
import {mkdtempSync,writeFileSync,mkdirSync,rmSync} from 'node:fs'
import {createServer} from 'node:net'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
import assert from 'node:assert/strict'

const work=mkdtempSync(join(resolve(process.env.TMPDIR||tmpdir()),'guildhall-server-check-'))
const children=new Set()
const freePort=()=>new Promise((ok,fail)=>{const s=createServer();s.listen(0,'127.0.0.1',()=>{const p=s.address().port;s.close(()=>ok(p))});s.on('error',fail)})
const go=(args)=>{const r=spawnSync('go',args,{encoding:'utf8'});assert.equal(r.status,0,r.stderr);return r}

// 寫一份設定並啟動；回傳 {base, child, stderr()}。extra 是要附加的頂層設定行。
async function start(bin,name,extra='',{expectUp=true}={}){
  const port=await freePort(),dead=await freePort()
  const web=join(work,'web');mkdirSync(web,{recursive:true})
  writeFileSync(join(web,'index.html'),'<!doctype html><title>spa</title>')
  const cfg=join(work,name+'.yaml')
  writeFileSync(cfg,`listen: 127.0.0.1:${port}
public_url: http://127.0.0.1:${port}
web_dir: ${JSON.stringify(web)}
branding: {name: 檢查用, colors: {accent: "#123456"}}
auth:
  issuer: http://127.0.0.1:${dead}
  client_id: check
  client_secret: check-only
${extra}`)
  const child=spawn(bin,['-config',cfg],{stdio:['ignore','ignore','pipe']})
  children.add(child)
  let stderr='';child.stderr.on('data',d=>stderr+=d)
  const exited=new Promise(r=>child.once('exit',(c,s)=>r(c??s)))
  const base=`http://127.0.0.1:${port}`
  if(!expectUp)return {child,exited,stderr:()=>stderr}
  let up=false
  for(let i=0;i<50&&!up;i++){
    try{up=(await fetch(base+'/healthz')).ok}catch{await new Promise(r=>setTimeout(r,100))}
  }
  assert.ok(up,'server 沒有起來\n'+stderr)
  return {base,child,exited,stderr:()=>stderr}
}
async function stop(s){
  s.child.kill('SIGTERM')
  const code=await s.exited
  children.delete(s.child)
  assert.equal(code,0,'收到 SIGTERM 應正常結束')
}

try{
  const bin=join(work,'server')
  go(['build','-ldflags','-X main.version=check-1.2.3','-o',bin,'./cmd/server'])

  // 一、記憶體儲存加 seed（開發用的合成資料）。
  const seed=resolve('deploy/dev/seed/events.json')
  const s=await start(bin,'seeded',`seed: ${JSON.stringify(seed)}\n`)
  const base=s.base
  const health=await (await fetch(base+'/healthz')).json()
  assert.deepEqual(health,{status:'ok',version:'check-1.2.3'},'版本應來自 ldflags')
  const branding=await (await fetch(base+'/api/branding')).json()
  assert.equal(branding.name,'檢查用');assert.equal(branding.colors.accent,'#123456');assert.equal(branding.logoUrl,null)
  const me=await fetch(base+'/api/me')
  assert.equal(me.status,401);assert.equal(me.headers.get('content-type'),'application/problem+json')
  assert.equal((await fetch(base+'/auth/logout',{method:'POST',headers:{Origin:'https://evil.example'}})).status,403)
  assert.equal((await fetch(base+'/auth/logout',{method:'POST',headers:{Origin:base}})).status,204)
  assert.equal((await fetch(base+'/api/anything/else')).status,401)
  assert.equal((await fetch(base+'/auth/login',{redirect:'manual'})).status,502,'提供者連不上時登入回 502')
  const spa=await fetch(base+'/some/client/route')
  assert.equal(spa.status,200);assert.match(await spa.text(),/<title>spa<\/title>/)
  assert.equal((await fetch(base+'/assets/missing.js')).status,404)

  // 未登入時，知識庫的每一條路由都是 401（改狀態的帶對的 Origin，確認擋的是登入而不是 Origin）。
  const form=new FormData();form.append('file',new Blob(['x']),'x.md')
  const guarded=[
    ['GET','/api/search?q=x'],['GET','/api/docs/seed-handbook'],['GET','/api/docs/seed-handbook/versions/1'],
    ['GET','/api/docs/seed-handbook/versions/1/raw'],
    ['PUT','/api/docs/seed-handbook/access',{headers:{'Content-Type':'application/json'},body:'{"allowed":false}'}],
    ['POST','/api/captures',{body:form}],
  ]
  for(const [method,path,init] of guarded){
    const r=await fetch(base+path,{method,redirect:'manual',...init,headers:{Origin:base,...(init?.headers||{})}})
    assert.equal(r.status,401,`${method} ${path} 未登入應為 401`)
    assert.equal(r.headers.get('content-type'),'application/problem+json')
    assert.ok(!(await r.text()).includes('seed'),`${method} ${path} 的 401 不該帶出文件資訊`)
  }
  assert.match(s.stderr(),/seed/i,'啟動紀錄應說明有套用 seed')
  await stop(s)

  // 二、database.url 與 seed 同時設定：拒絕啟動，錯誤要說清楚。
  const both=await start(bin,'both',`seed: ${JSON.stringify(seed)}\ndatabase: {url: "postgres://u@127.0.0.1:1/db"}\n`,{expectUp:false})
  const code=await both.exited
  children.delete(both.child)
  assert.notEqual(code,0,'兩者同時設定應拒絕啟動')
  assert.match(both.stderr(),/database\.url.*seed|seed.*database\.url/)

  // 三、沒有 ldflags 的建置：版本要來自建置資訊（commit），不能是籠統的 dev。
  if(spawnSync('git',['rev-parse','--git-dir'],{encoding:'utf8'}).status===0){
    const plain=join(work,'server-plain')
    go(['build','-o',plain,'./cmd/server'])
    const p=await start(plain,'plain')
    const v=(await (await fetch(p.base+'/healthz')).json()).version
    assert.match(v,/^(dev-[0-9a-f]{12}(-dirty)?|v[0-9].*)$/,`沒有 ldflags 時版本應來自 git：${v}`)
    await stop(p)
  }
  console.log('server smoke ok')
}finally{
  for(const c of children)c.kill('SIGKILL')
  rmSync(work,{recursive:true,force:true})
}
