// 後端冒煙檢查：實際編出 cmd/server、用設定檔啟動，打幾支不需要外部服務的路由。
// 提供者故意指向連不上的位址：服務必須照常起來，只有登入回 502。
import {spawn,spawnSync} from 'node:child_process'
import {mkdtempSync,writeFileSync,mkdirSync,rmSync} from 'node:fs'
import {createServer} from 'node:net'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
import assert from 'node:assert/strict'

const work=mkdtempSync(join(resolve(process.env.TMPDIR||tmpdir()),'guildhall-server-check-'))
let child
try{
  const bin=join(work,'server')
  const build=spawnSync('go',['build','-ldflags','-X main.version=check-1.2.3','-o',bin,'./cmd/server'],{encoding:'utf8'})
  assert.equal(build.status,0,build.stderr)

  const port=await new Promise((ok,fail)=>{const s=createServer();s.listen(0,'127.0.0.1',()=>{const p=s.address().port;s.close(()=>ok(p))});s.on('error',fail)})
  const dead=await new Promise((ok,fail)=>{const s=createServer();s.listen(0,'127.0.0.1',()=>{const p=s.address().port;s.close(()=>ok(p))});s.on('error',fail)})
  const web=join(work,'web');mkdirSync(web)
  writeFileSync(join(web,'index.html'),'<!doctype html><title>spa</title>')
  writeFileSync(join(work,'config.yaml'),`listen: 127.0.0.1:${port}
public_url: http://127.0.0.1:${port}
web_dir: ${JSON.stringify(web)}
branding: {name: 檢查用, colors: {accent: "#123456"}}
auth:
  issuer: http://127.0.0.1:${dead}
  client_id: check
  client_secret: check-only
`)
  child=spawn(bin,['-config',join(work,'config.yaml')],{stdio:['ignore','ignore','pipe']})
  let stderr='';child.stderr.on('data',d=>stderr+=d)
  const base=`http://127.0.0.1:${port}`
  let up=false
  for(let i=0;i<50&&!up;i++){
    try{up=(await fetch(base+'/healthz')).ok}catch{await new Promise(r=>setTimeout(r,100))}
  }
  assert.ok(up,'server 沒有起來\n'+stderr)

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

  child.kill('SIGTERM')
  const code=await new Promise(r=>child.once('exit',(c,s)=>r(c??s)))
  assert.equal(code,0,'收到 SIGTERM 應正常結束')
  child=undefined
  console.log('server smoke ok')
}finally{
  if(child)child.kill('SIGKILL')
  rmSync(work,{recursive:true,force:true})
}
