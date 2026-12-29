// 後端檢查：實際編出 cmd/server 與 cmd/devidp（假登入服務），用設定檔啟動真的行程，從 Node 用 HTTP 打。
//   一、提供者連不上時：服務照常起來，只有登入回 502；版本、品牌、未登入的 401、前端路由。
//   二、記憶體儲存加種子資料：走完整的故事（見 story）。
//   三、PostgreSQL：同一個故事，再重啟伺服器確認資料還在；工作階段也在資料庫裡：重啟後同一個 cookie 仍是登入狀態，
//       兩個行程共用同一個資料庫與金鑰時，在甲登入、乙認得，在乙登出、甲跟著失效；金鑰換掉就讀不回來。
//       資料庫在伺服器上自己建一個，不和儲存層的測試共用。
//       再用一個可以停權人、讓 refresh 失敗的假登入服務驗身分重新確認（claims_max_age 2 秒）：兩台同時到期不登出、提供者失敗一次回 503
//       而不登出、明確撤銷或帳號被刪除回 401；強制登出的命令列入口讓兩台都立刻 401。
//   四、啟動規則：database.url 與 seed 同時設定拒絕啟動；工作階段金鑰的各種錯誤；沒有 ldflags 的建置，版本來自 git。
//       Team Tracker 工單（見 trackerStory）：群組外的人與沒開功能時都和不存在的接口一樣 404；關掉再開、重啟之後，單、附件、角色都在；
//       只倒出 tracker_ 開頭的資料表，還原到空的資料庫，每一列都相同。
// PostgreSQL 怎麼來的看 tools/postgres.mjs。
import {spawn,spawnSync} from 'node:child_process'
import {mkdtempSync,writeFileSync,mkdirSync,rmSync} from 'node:fs'
import {createServer} from 'node:net'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
import {randomBytes} from 'node:crypto'
import assert from 'node:assert/strict'
import {Session} from '../../deploy/dev/login.mjs'
import {freshDatabase,pgTool} from '../postgres.mjs'

const started=Date.now()
const since=(t=started)=>((Date.now()-t)/1000).toFixed(1)+'s'
const work=mkdtempSync(join(resolve(process.env.TMPDIR||tmpdir()),'guildhall-server-check-'))
const children=new Set()
const freePort=()=>new Promise((ok,fail)=>{const s=createServer();s.listen(0,'127.0.0.1',()=>{const p=s.address().port;s.close(()=>ok(p))});s.on('error',fail)})
const go=(args)=>{const r=spawnSync('go',args,{encoding:'utf8'});assert.equal(r.status,0,r.stderr);return r}
const sleep=ms=>new Promise(r=>setTimeout(r,ms))
const today=new Date().toISOString().slice(0,10)

// ---- 啟動與關閉 ----

function launch(bin,args,env=process.env){
  const child=spawn(bin,args,{stdio:['ignore','ignore','pipe'],env})
  children.add(child)
  let stderr='';child.stderr.on('data',d=>stderr+=d)
  const exited=new Promise(r=>child.once('exit',(c,s)=>r(c??s)))
  return {child,exited,stderr:()=>stderr}
}
async function waitUp(url,proc,what){
  for(let i=0;i<100;i++){
    try{if((await fetch(url)).ok)return}catch{await sleep(100)}
  }
  assert.fail(`${what} 沒有起來\n${proc.stderr()}`)
}
async function stop(p){
  p.child.kill('SIGTERM')
  const code=await p.exited
  children.delete(p.child)
  assert.equal(code,0,'收到 SIGTERM 應正常結束\n'+p.stderr())
}

// 寫一份設定並啟動 cmd/server。issuer 不給就指向連不上的位址。
// 標誌：一張最小的 PNG（8 位元組簽章加幾個零），內容只要簽章對得上，伺服器就收。
const logoBytes=Buffer.concat([Buffer.from([0x89,0x50,0x4e,0x47,0x0d,0x0a,0x1a,0x0a]),Buffer.alloc(24)])
const logoFile=join(work,'logo.png')
writeFileSync(logoFile,logoBytes)

// 工作階段金鑰：storage 是 postgres 就一定要有，由環境變數 GUILDHALL_SESSION_KEY 交給行程（和正式部署一樣不寫進設定檔）；
// key 給字串就用它，給 null 就不設。memory 預設不設。authExtra 是補在 auth 區塊的行（要縮排兩格）。
const sessionKey=randomBytes(32).toString('base64')
async function startServer(bin,name,{extra='',authExtra='',issuer,storage='memory',key=storage==='postgres'?sessionKey:null,colors='{primary: "#0a1b2c", accent: "#123456"}',branding,listen=true,expectUp=true}={}){
  const port=await freePort()
  const web=join(work,'web');mkdirSync(web,{recursive:true})
  writeFileSync(join(web,'index.html'),'<!doctype html><title>spa</title>')
  const cfg=join(work,name+'.yaml')
  writeFileSync(cfg,`${listen?`listen: 127.0.0.1:${port}\n`:''}public_url: http://127.0.0.1:${port}
web_dir: ${JSON.stringify(web)}
admin_groups: [dev-org/guildhall-admins]
${storage?`storage: ${storage}\n`:''}groups:
  - {id: dev-org/everyone, name: 全體}
  - {id: dev-org/planning, name: 企劃組}
  - {id: dev-org/art, name: 美術組}
branding: ${branding??`{name: 檢查用, logo_file: ${JSON.stringify(logoFile)}, colors: ${colors}}`}
auth:
  issuer: ${issuer??`http://127.0.0.1:${await freePort()}`}
  client_id: guildhall-dev-client
  client_secret: dev-only-client-secret-not-a-real-secret
  groups_claim: groups
${key===null?'':'  session_key_env: GUILDHALL_SESSION_KEY\n'}${authExtra}${extra}`)
  const p=launch(bin,['-config',cfg],key===null?process.env:{...process.env,GUILDHALL_SESSION_KEY:key})
  const base=`http://127.0.0.1:${port}`
  if(!expectUp)return {...p,base,cfg}
  await waitUp(base+'/healthz',p,'server')
  return {...p,base,cfg}
}

// ---- 完整的故事 ----
// 寫成一條會咬人的劇本：每一步都檢查狀態碼，也檢查「看不到」與「不存在」的回應一模一樣。
// 與 deploy/dev/smoke.sh 的故事相同，另外驗了「開啟舊版本得到分享當時的那一版」。

async function story(base,label,{seeded}){
  const t0=Date.now()
  const alice=new Session(base),bob=new Session(base),dave=new Session(base)
  for(const [s,u] of [[alice,'alice'],[bob,'bob'],[dave,'dave']])await s.login(u)
  const json=async r=>JSON.parse(await r.text())
  const ok=(r,status,what)=>{assert.equal(r.status,status,`${label}：${what} 應為 ${status}，實際 ${r.status}`);return r}

  const me=await json(ok(await alice.fetch('/api/me'),200,'alice /api/me'))
  // 群組帶顯示名稱，名稱由設定決定；設定沒命名的群組，名稱就是 ID（管理群組在這份設定裡故意不命名）。
  assert.deepEqual(me.groups.toSorted((a,b)=>a.id<b.id?-1:1),[{id:'dev-org/everyone',name:'全體'},{id:'dev-org/planning',name:'企劃組'}])
  assert.equal(me.admin,false)
  assert.equal(me.name,'alice','名稱是帳號（name），不是使用者自己改得了的顯示名稱')
  const daveMe=await json(await dave.fetch('/api/me'))
  assert.equal(daveMe.admin,true,'dave 是管理者')
  assert.ok(daveMe.groups.some(g=>g.id==='dev-org/guildhall-admins'&&g.name==='dev-org/guildhall-admins'),'沒命名的群組名稱等於 ID')
  assert.equal((await json(await bob.fetch('/api/me'))).admin,false)

  const mark=`story${Date.now()}x${randomBytes(3).toString('hex')}`
  const body1=`# 企劃文件\n\n${mark} 初版：升星需要三枚星塵。\n`
  const body2=`# 企劃文件\n\n${mark} 第二版：升星改成兩枚星塵。\n`
  const upload=(s,{group,doc,text=body1,name=`${mark}.md`,source='other',sharedBy})=>{
    const f=new FormData()
    f.append('file',new Blob([text]),name);f.append('group',group);f.append('source',source);f.append('channel','檢查');f.append('sharedOn',today)
    if(sharedBy)f.append('sharedBy',sharedBy)
    if(doc)f.append('doc',doc)
    return s.fetch('/api/captures',{method:'POST',body:f})
  }
  const search=async(s,q)=>json(ok(await s.fetch('/api/search?q='+encodeURIComponent(q)),200,`搜尋 ${q}`))
  const putAccess=(s,doc,allowed)=>s.fetch(`/api/docs/${doc}/access`,{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({allowed})})

  // 一、alice 上傳企劃文件；預設的分享者是她的顯示名稱。
  const first=await json(ok(await upload(alice,{group:'dev-org/planning'}),201,'alice 上傳'))
  assert.equal(first.version,1);assert.equal(first.created,true)
  const doc=first.doc
  const found=await search(alice,mark)
  assert.equal(found.results.length,1,'alice 應搜得到');assert.equal(found.results[0].doc,doc)
  assert.equal(found.results[0].matches[0].sharing.sharedBy,'alice','分享者預設為上傳者的帳號名稱')
  assert.deepEqual(found.results[0].matches[0].sharing.group,{id:'dev-org/planning',name:'企劃組'},'分享所屬群組帶顯示名稱')
  // 來源只收固定清單（領域層唯一的定義）：上傳不在清單裡 422（大小寫不同也不行），搜尋 400；顯示名稱不能當群組 ID 用。
  ok(await upload(alice,{group:'dev-org/planning',source:'chat'}),422,'上傳來源 chat')
  ok(await upload(alice,{group:'dev-org/planning',source:'Discord'}),422,'上傳來源 Discord（大小寫不同）')
  ok(await alice.fetch('/api/search?source=chat'),400,'搜尋來源 chat')
  ok(await upload(alice,{group:'企劃組'}),403,'用顯示名稱當群組')

  // 一之一、收錄者由登入身分決定，不由請求決定：alice 自己上傳的那筆，收錄者是 alice。
  assert.deepEqual(found.results[0].matches[0].sharing.recordedBy,{subject:me.subject,name:'alice'},'收錄者是登入的 alice')
  // bob 上傳到全體可見的群組，把分享者填成「Alice」：recordedBy 仍然是 bob；alice 看到的那一筆也是。
  const bobMe=await json(await bob.fetch('/api/me'))
  assert.notEqual(bobMe.subject,me.subject)
  const impersonation=`imp${randomBytes(4).toString("hex")}z`
  const bobDoc=await json(ok(await upload(bob,{group:'dev-org/everyone',sharedBy:'Alice',text:`# 冒名測試\n\n${impersonation}\n`,name:`${impersonation}.md`}),201,'bob 上傳並把分享者填成 Alice'))
  for(const [who,s] of [['bob',bob],['alice',alice]]){
    const hit=(await search(s,impersonation)).results.find(r=>r.doc===bobDoc.doc)
    assert.ok(hit,`${who} 應搜得到 bob 上傳的文件`)
    const sh=hit.matches[0].sharing
    assert.equal(sh.sharedBy,'Alice',`${who} 看到的 sharedBy 是 bob 填的「Alice」`)
    assert.deepEqual(sh.recordedBy,{subject:bobMe.subject,name:bobMe.name},`${who} 看到的 recordedBy 仍是 bob，不是 Alice`)
  }
  const bobPage=await json(ok(await alice.fetch(`/api/docs/${bobDoc.doc}`),200,'alice 開 bob 上傳的文件'))
  assert.deepEqual(bobPage.sharings.map(s=>s.recordedBy),[{subject:bobMe.subject,name:bobMe.name}],'文件頁的每筆分享也帶 recordedBy')

  // 一之二、版本號只收 ^[1-9][0-9]*$：01、+1、1e0、空白、超大數字都是 404（開啟與下載原檔一樣）。
  ok(await alice.fetch(`/api/docs/${doc}/versions/1`),200,'版本 1')
  for(const bad of ['01','%2B1','1e0','%201','1%20','99999999999999999999'])for(const suffix of ['','/raw','/sheets','/pictures/1','/slides','/slides/preview'])
    ok(await alice.fetch(`/api/docs/${doc}/versions/${bad}${suffix}`),404,`版本 ${bad}${suffix}`)

  // 二、bob（美術組）搜不到、打不開；看不到的與不存在的 404 一模一樣，不洩漏「它存在」。
  assert.equal((await search(bob,mark)).results.length,0,'bob 不該搜到')
  const hidden=ok(await bob.fetch(`/api/docs/${doc}`),404,'bob 開啟')
  const hiddenBody=await hidden.text()
  const missing=ok(await bob.fetch('/api/docs/doc-does-not-exist'),404,'不存在的文件')
  assert.equal(await missing.text(),hiddenBody,'兩種 404 的本文必須相同')
  ok(await bob.fetch(`/api/docs/${doc}/versions/1`),404,'bob 開啟版本 1')
  ok(await bob.fetch(`/api/docs/${doc}/versions/1/raw`),404,'bob 下載')
  ok(await bob.fetch(`/api/docs/${doc}/versions/1/sheets`),404,'bob 看表格')
  ok(await bob.fetch(`/api/docs/${doc}/versions/1/pictures/1`),404,'bob 看表格裡的圖片')
  ok(await bob.fetch(`/api/docs/${doc}/versions/1/slides`),404,'bob 看投影片')
  ok(await bob.fetch(`/api/docs/${doc}/versions/1/slides/preview`),404,'bob 看投影片的畫面')

  // 三、bob 對他看不到的文件補傳 → 404，而且什麼都沒改。
  ok(await upload(bob,{group:'dev-org/art',doc,text:`# 偷改\n\n${mark} bob 的版本\n`}),404,'bob 對看不到的文件補傳')
  const afterBob=await json(ok(await alice.fetch(`/api/docs/${doc}`),200,'alice 開啟'))
  assert.deepEqual(afterBob.versions,[1],'bob 的補傳不該新增版本')
  assert.equal(afterBob.sharings.length,1,'bob 的補傳不該新增分享')
  assert.ok(afterBob.version.text.includes('初版'))
  // bob 也不能把新文件放進他不屬於的群組。
  ok(await upload(bob,{group:'dev-org/planning'}),403,'bob 上傳到企劃組')

  // 四、重複上傳同樣內容不增加版本；內容變了才有第二版，而且舊版還是分享當時的那一版。
  const again=await json(ok(await upload(alice,{group:'dev-org/planning',doc}),201,'alice 重傳相同內容'))
  assert.equal(again.created,false);assert.equal(again.version,1)
  const second=await json(ok(await upload(alice,{group:'dev-org/planning',doc,text:body2}),201,'alice 上傳第二版'))
  assert.equal(second.created,true);assert.equal(second.version,2)
  const latest=await json(ok(await alice.fetch(`/api/docs/${doc}`),200,'開啟最新'))
  assert.equal(latest.version.n,2);assert.ok(latest.version.text.includes('兩枚'))
  const v1=await json(ok(await alice.fetch(`/api/docs/${doc}/versions/1`),200,'開啟版本 1'))
  assert.ok(v1.version.text.includes('三枚')&&!v1.version.text.includes('兩枚'),'版本 1 應是分享當時的那一版')
  const raw=ok(await alice.fetch(`/api/docs/${doc}/versions/1/raw`),200,'下載版本 1')
  assert.equal(await raw.text(),body1,'下載的是上傳時的原始位元組')
  assert.match(raw.headers.get('content-disposition'),/^attachment;/)
  assert.equal(raw.headers.get('x-content-type-options'),'nosniff')
  assert.equal(raw.headers.get('cache-control'),'private, no-store')
  assert.equal(raw.headers.get('content-security-policy'),'sandbox')
  assert.ok(raw.headers.get('etag'))

  // 四之一、別的網站發出的 /api 請求（Sec-Fetch-Site: cross-site）：讀取一律回和不存在相同的 404，寫入 403；
  // 惡意網站用 window.open 開原檔網址，看不出受害者看不看得到某一版。全站帶 COOP，不准被嵌。
  const cross={headers:{'Sec-Fetch-Site':'cross-site'}}
  const missingBody=await (await bob.fetch('/api/docs/doc-does-not-exist')).text()
  for(const path of [`/api/docs/${doc}`,`/api/docs/${doc}/versions/1/raw`,'/api/me','/api/search?q='+mark]){
    const r=await alice.fetch(path,cross)
    assert.equal(r.status,404,`跨站讀取 ${path} 應 404`)
    assert.equal(await r.text(),missingBody,'跨站讀取的 404 要和不存在完全相同')
  }
  ok(await alice.fetch(`/api/docs/${doc}/access`,{method:'PUT',headers:{'Content-Type':'application/json','Sec-Fetch-Site':'cross-site'},body:'{"allowed":false}'}),403,'跨站撤下')
  ok(await alice.fetch(`/api/docs/${doc}`,{headers:{'Sec-Fetch-Site':'same-origin'}}),200,'同源讀取照舊')
  assert.equal(raw.headers.get('cross-origin-opener-policy'),'same-origin')
  assert.match(raw.headers.get('content-security-policy'),/sandbox/)

  // 五、只有管理者能撤下；撤下後連 alice 也看不到，也不能再補傳；恢復後回來。
  ok(await putAccess(alice,doc,false),403,'非管理者撤下')
  ok(await putAccess(dave,doc,false),204,'dave 撤下')
  assert.equal((await search(alice,mark)).results.length,0,'撤下後 alice 搜不到')
  ok(await alice.fetch(`/api/docs/${doc}`),404,'撤下後 alice 開啟')
  ok(await alice.fetch(`/api/docs/${doc}/versions/1/raw`),404,'撤下後 alice 下載')
  ok(await upload(alice,{group:'dev-org/planning',doc,text:body2+'再改\n'}),404,'撤下後 alice 補傳')
  ok(await putAccess(dave,doc,true),204,'dave 恢復')
  assert.equal((await search(alice,mark)).results.length,1,'恢復後 alice 又搜得到')
  assert.equal((await search(bob,mark)).results.length,0,'bob 仍然看不到')

  // 六、改狀態的請求 Origin 不對 → 403；登出後 → 401。
  ok(await alice.fetch(`/api/docs/${doc}/access`,{method:'PUT',headers:{'Content-Type':'application/json',Origin:'https://evil.example'},body:'{"allowed":false}'}),403,'跨站撤下')
  ok(await alice.fetch('/auth/logout',{method:'POST'}),204,'登出')
  ok(await alice.fetch('/api/search?q=x'),401,'登出後搜尋')

  // 七、種子資料：企劃組看得到升星規則的兩個版本，美術組看不到；全體看得到手冊。
  if(seeded){
    const bobSeed=new Session(base);await bobSeed.login('bob')
    const aliceSeed=new Session(base);await aliceSeed.login('alice')
    const rules=await search(aliceSeed,'升星')
    const seededDoc=rules.results.find(r=>r.doc==='seed-upgrade-rules')
    assert.ok(seededDoc,'alice 應搜得到種子的升星規則');assert.equal(seededDoc.latest,2)
    assert.ok(!(await search(bobSeed,'升星')).results.some(r=>r.doc==='seed-upgrade-rules'),'bob 不該搜到企劃組的種子文件')
    assert.ok((await search(bobSeed,'配色')).results.some(r=>r.doc==='seed-palette'))
    for(const s of [aliceSeed,bobSeed])assert.ok((await search(s,'手冊')).results.some(r=>r.doc==='seed-handbook'),'全體都該看得到手冊')
    const old=await json(ok(await aliceSeed.fetch('/api/docs/seed-upgrade-rules/versions/1'),200,'種子版本 1'))
    assert.ok(old.version.text.includes('三枚'))
    assert.deepEqual(seededDoc.matches[0].sharing.recordedBy,{subject:'seed',name:'種子資料'},'種子資料的收錄者是 seed')
  }
  console.log(`  ${label}：故事通過（${since(t0)}）`)
  return {mark,doc}
}

// ---- Team Tracker 工單 ----

const png=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==','base64')

// 工單的接口和根本不存在的接口，狀態碼與本文都相同，/api/me 也不說有這個功能。
async function noTracker(s,what,ticket=1){
  const missing=await (await s.fetch('/api/no-such-route')).text()
  for(const path of ['/api/tracker/me','/api/tracker/tickets',`/api/tracker/tickets/${ticket}`,'/api/tracker/people']){
    const r=await s.fetch(path)
    assert.equal(r.status,404,`${what}：${path} 應為 404`)
    assert.equal(await r.text(),missing,`${what}：${path} 要和不存在的接口一模一樣`)
  }
  assert.equal((await (await s.fetch('/api/me')).json()).tracker,false,`${what}：/api/me 不該說有工單`)
}

// 開放給企劃組：alice（企劃）回報、carol（企劃，設成 QA）認證並指派回 alice；bob（美術）不能用；dave 是網站管理者。
// 回傳 look：重新登入後讀到的全部內容，前後要相同。
async function trackerStory(base){
  const as=async(b,who)=>{const s=new Session(b);await s.login(who);return s}
  const send=async(s,status,method,path,body)=>{
    const r=await s.fetch('/api/tracker'+path,{method,...(body instanceof FormData?{body}:body?{headers:{'Content-Type':'application/json'},body:JSON.stringify(body)}:{})})
    const text=await r.text()
    assert.equal(r.status,status,`${method} ${path}：${text}`)
    return text?JSON.parse(text):null
  }
  const [alice,bob,carol,dave]=await Promise.all(['alice','bob','carol','dave'].map(who=>as(base,who)))
  await noTracker(bob,'群組外的人')
  const aliceMe=(await send(alice,200,'GET','/me')).person,carolMe=(await send(carol,200,'GET','/me')).person
  assert.equal(carolMe.role,'member')
  await send(alice,403,'PUT','/people',{rev:aliceMe.rev,subject:aliceMe.subject,role:'admin',displayName:'',active:true})
  await send(dave,200,'PUT','/people',{rev:carolMe.rev,subject:carolMe.subject,role:'qa',displayName:'',active:true})
  let t=await send(alice,201,'POST','/tickets',{kind:'bug',fields:{title:'返回鍵後畫面全黑',steps:'按返回'}})
  const file=(name,bytes)=>{const f=new FormData();f.append('file',new Blob([bytes]),name);return f}
  await send(alice,415,'POST',`/tickets/${t.id}/files`,file('假的.png','<script>alert(1)</script>'))
  const shot=await send(alice,201,'POST',`/tickets/${t.id}/files`,file('截圖.png',png))
  t=await send(carol,200,'POST',`/tickets/${t.id}/actions/accept`,{rev:t.rev,fields:{assignee:aliceMe.subject,rank:'A'}})
  assert.equal(t.state.key,'ready')
  await send(carol,201,'POST',`/tickets/${t.id}/comments`,{text:'@甲 先看設定頁',mentions:[{at:0,length:2,person:aliceMe.subject}]})
  await send(alice,409,'POST',`/tickets/${t.id}/actions/start`,{rev:t.rev-1})
  // 日報：alice 卡住、連著那張單請 carol 幫忙；carol 只存草稿，別人看不出來。
  const {today}=await send(alice,200,'GET','/daily')
  const daily=over=>({day:today,rev:0,submit:true,attendance:'present',health:'normal',yesterday:'整理清單',plan:'修返回鍵',blockers:'',helper:'',tickets:[t.id],...over})
  await send(alice,200,'PUT','/daily',daily({health:'blocked',blockers:'重現不出來',helper:carolMe.subject}))
  await send(alice,409,'PUT','/daily',daily())
  await send(carol,200,'PUT','/daily',daily({submit:false}))
  assert.deepEqual((await send(alice,200,'GET','/daily/team')).people.filter(p=>p.daily).map(p=>p.who.subject),[aliceMe.subject],'草稿只有本人看得到')
  assert.equal((await send(carol,200,'GET','/notices')).notices[0].daily.author.subject,aliceMe.subject)
  const other=await send(alice,201,'POST','/tickets',{kind:'task',fields:{title:'整理設定頁'}})
  assert.deepEqual((await send(alice,200,'PUT',`/tickets/${other.id}/links/${t.id}`)).links.map(l=>l.id),[t.id])

  const look=async(b)=>{
    const [a,c]=await Promise.all(['alice','carol'].map(who=>as(b,who)))
    const raw=await a.fetch(`/api/tracker/files/${shot.id}/raw`)
    assert.equal(raw.status,200);assert.equal(raw.headers.get('content-type'),'image/png')
    return {ticket:await send(a,200,'GET','/tickets/'+t.id),notices:await send(a,200,'GET','/notices'),role:(await send(c,200,'GET','/me')).person.role,
      list:await send(c,200,'GET','/tickets'),daily:await send(c,200,'GET','/daily'),team:await send(c,200,'GET','/daily/team'),file:Buffer.from(await raw.arrayBuffer()).toString('base64')}
  }
  const seen=await look(base)
  assert.equal(seen.role,'qa');assert.equal(seen.file,png.toString('base64'));assert.equal(seen.list.tickets.length,2)
  assert.deepEqual(seen.ticket.events.map(e=>e.kind),['created','file_added','moved','commented','linked']);assert.equal(seen.notices.unread,2)
  assert.equal(seen.notices.notices[0].reason,'mention');assert.deepEqual(seen.ticket.links.map(l=>l.title),['整理設定頁'])
  return {ticket:t.id,seen,look}
}

// 以後要把工單搬去別的系統：倒出 tracker_ 開頭的資料表，不靠其他資料表就能還原，每一列都相同。
function trackerMovesOut(from){
  const to=freshDatabase('guildhall_tracker_moved')
  pgTool(to,['psql','-qX','-v','ON_ERROR_STOP=1'],pgTool(from,['pg_dump','--no-owner','-t','tracker_*']))
  const psql=(dsn,sql)=>pgTool(dsn,['psql','-XAt','-v','ON_ERROR_STOP=1','-c',sql]).trim().split('\n')
  const tables=psql(to,"SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY 1")
  assert.deepEqual(tables,['tracker_dailies','tracker_events','tracker_files','tracker_links','tracker_notices','tracker_people','tracker_tickets'],'倒出來的資料表')
  const rows=tables.map(t=>`SELECT '${t}',count(*),md5(string_agg(r::text,chr(10) ORDER BY r::text)) FROM ${t} r`).join(' UNION ALL ')+' ORDER BY 1'
  const before=psql(from,rows)
  for(const line of before)assert.ok(Number(line.split('|')[1])>0,`沒有資料可以比：${line}`)
  assert.deepEqual(psql(to,rows),before,'還原後每一張表的筆數與內容都要相同')
  return before.map(l=>l.split('|').slice(0,2).join(' ')).join('、')
}

// ---- 主流程 ----

try{
  const bin=join(work,'server'),idpBin=join(work,'devidp'),ctlIdpBin=join(work,'serveridp')
  go(['build','-ldflags','-X main.version=check-1.2.3','-o',bin,'./cmd/server'])
  go(['build','-o',idpBin,'./cmd/devidp'])
  go(['build','-o',ctlIdpBin,'./tools/checks/serveridp'])
  const seed=resolve('deploy/dev/seed/events.json')

  // 一、提供者連不上。
  {
    const s=await startServer(bin,'dead-idp')
    const base=s.base
    assert.deepEqual(await (await fetch(base+'/healthz')).json(),{status:'ok',version:'check-1.2.3'},'版本應來自 ldflags')
    const branding=await (await fetch(base+'/api/branding')).json()
    assert.equal(branding.name,'檢查用');assert.deepEqual(branding.colors,{primary:'#0a1b2c',accent:'#123456'},'契約只有 primary 與 accent');assert.equal(branding.logoUrl,'/branding/logo.png','標誌是本站的固定路徑')
    const logo=await fetch(base+branding.logoUrl)
    assert.equal(logo.status,200,'沒登入也拿得到標誌');assert.equal(logo.headers.get('content-type'),'image/png');assert.equal(logo.headers.get('x-content-type-options'),'nosniff')
    assert.deepEqual(Buffer.from(await logo.arrayBuffer()),logoBytes,'標誌原樣送出')
    const me=await fetch(base+'/api/me')
    assert.equal(me.status,401);assert.equal(me.headers.get('content-type'),'application/problem+json')
    assert.equal((await fetch(base+'/auth/logout',{method:'POST',headers:{Origin:'https://evil.example'}})).status,403)
    assert.equal((await fetch(base+'/auth/logout',{method:'POST',headers:{Origin:base}})).status,204)
    assert.equal((await fetch(base+'/api/anything/else')).status,401)
    assert.equal((await fetch(base+'/auth/login',{redirect:'manual'})).status,502,'提供者連不上時登入回 502')
    const spa=await fetch(base+'/some/client/route')
    assert.equal(spa.status,200);assert.match(await spa.text(),/<title>spa<\/title>/)
    assert.equal((await fetch(base+'/assets/missing.js')).status,404)
    // 未登入時知識庫的每一條路由都是 401（改狀態的帶對的 Origin，確認擋的是登入而不是 Origin）。
    const form=new FormData();form.append('file',new Blob(['x']),'x.md')
    for(const [method,path,init] of [
      ['GET','/api/search?q=x'],['GET','/api/docs/d'],['GET','/api/docs/d/versions/1'],['GET','/api/docs/d/versions/1/raw'],
      ['PUT','/api/docs/d/access',{headers:{'Content-Type':'application/json'},body:'{"allowed":false}'}],['POST','/api/captures',{body:form}],
    ]){
      const r=await fetch(base+path,{method,redirect:'manual',...init,headers:{Origin:base,...(init?.headers||{})}})
      assert.equal(r.status,401,`${method} ${path} 未登入應為 401`)
      assert.equal(r.headers.get('content-type'),'application/problem+json')
    }
    await stop(s)
    console.log('  提供者連不上：通過')
  }

  // 二、有登入服務。
  const idpPort=await freePort()
  const idpURL=`http://127.0.0.1:${idpPort}`
  const idp=launch(idpBin,['-listen',`127.0.0.1:${idpPort}`,'-issuer',idpURL])
  await waitUp(idpURL+'/.well-known/openid-configuration',idp,'devidp')

  {
    const s=await startServer(bin,'memory',{issuer:idpURL,extra:`seed: ${JSON.stringify(seed)}\n`})
    assert.match(s.stderr(),/seed/i,'啟動紀錄應說明有套用 seed')
    await story(s.base,'記憶體加種子資料',{seeded:true})
    await stop(s)
  }

  // 三、PostgreSQL。
  {
    const t0=Date.now()
    const dsn=freshDatabase('guildhall_server_check')
    console.log(`  PostgreSQL：${process.env.GUILDHALL_PG_DSN?'用 GUILDHALL_PG_DSN':'一次性容器'}，資料庫已建立（${since(t0)}）`)
    const config=`database: {url: ${JSON.stringify(dsn)}}\n`
    const withTracker=config+'tracker: {groups: [dev-org/planning]}\n'
    let s=await startServer(bin,'postgres',{issuer:idpURL,storage:'postgres',extra:withTracker})
    assert.match(s.stderr(),/工作階段.*PostgreSQL|PostgreSQL.*工作階段/,'啟動紀錄應說明工作階段存在資料庫')
    const {mark,doc}=await story(s.base,'PostgreSQL',{seeded:false})
    const work1=await trackerStory(s.base)

    // 工作階段在資料庫裡。keep 用來測「兩個行程共用」，survivor 用來測「重啟後仍登入」。
    const keep=new Session(s.base),survivor=new Session(s.base)
    await keep.login('alice');await survivor.login('carol')
    const meOf=async x=>x.fetch('/api/me')
    const keepMe=await (await meOf(keep)).json()
    const survivorMe=await (await meOf(survivor)).json()
    assert.equal(survivorMe.name,'carol')
    // 第二個行程：同一個資料庫、同一把金鑰，另一個埠（等於兩台伺服器）。
    const second=await startServer(bin,'postgres-second',{issuer:idpURL,storage:'postgres',extra:config})
    const keepOnSecond=new Session(second.base);keepOnSecond.cookies=new Map(keep.cookies)
    const seenBySecond=await meOf(keepOnSecond)
    assert.equal(seenBySecond.status,200,'在甲登入，拿同一個 cookie 打乙應為登入狀態')
    assert.equal((await seenBySecond.json()).subject,keepMe.subject,'乙看到的是同一個人')
    const out=await keepOnSecond.fetch('/auth/logout',{method:'POST'})
    assert.equal(out.status,204,'在乙登出')
    assert.equal((await meOf(keep)).status,401,'在乙登出後，甲拿同一個 cookie 應為 401')
    assert.equal((await meOf(keepOnSecond)).status,401,'乙自己也是 401')
    assert.equal((await meOf(survivor)).status,200,'登出的只是 keep 那一個，別人的登入不受影響')
    await stop(second)
    await stop(s)

    // 密碼與金鑰都從檔案來：連線網址不帶密碼（database.password_file）、login_state_key 也用檔案，伺服器照常起來、能登入。
    // 這是部署範本（deploy/config.example.yaml）的寫法；單元測試驗規則，這裡驗真的行程組得出能連上資料庫的網址。
    {
      const u=new URL(dsn),pwFile=join(work,'db_password'),loginKeyFile=join(work,'login_state_key')
      writeFileSync(pwFile,decodeURIComponent(u.password)+'\n');writeFileSync(loginKeyFile,randomBytes(32).toString('base64')+'\n')
      u.password=''
      const viaFiles=await startServer(bin,'postgres-secret-files',{issuer:idpURL,storage:'postgres',
        extra:`database: {url: ${JSON.stringify(u.toString())}, password_file: ${JSON.stringify(pwFile)}}\n`,
        authExtra:`  login_state_key_file: ${JSON.stringify(loginKeyFile)}\n`})
      assert.equal((await meOf(new Session(viaFiles.base))).status,401,'沒登入是 401（伺服器起來了，連得上資料庫）')
      const fresh=new Session(viaFiles.base);await fresh.login('alice')
      assert.equal((await meOf(fresh)).status,200,'用 login_state_key_file 完成登入')
      await stop(viaFiles)
    }

    // 重啟後資料還在：證明資料真的在資料庫裡，不是記憶體。
    s=await startServer(bin,'postgres-again',{issuer:idpURL,storage:'postgres',extra:config})
    const survivorAfter=new Session(s.base);survivorAfter.cookies=new Map(survivor.cookies)
    const stillIn=await meOf(survivorAfter)
    assert.equal(stillIn.status,200,'重啟後同一個 cookie 仍是登入狀態，不必重新登入')
    assert.equal((await stillIn.json()).subject,survivorMe.subject)
    const alice=new Session(s.base),bob=new Session(s.base)
    await alice.login('alice');await bob.login('bob')
    const search=async(x)=>JSON.parse(await (await x.fetch('/api/search?q='+mark)).text())
    const after=await search(alice)
    assert.equal(after.results.length,1,'重啟後 alice 仍應搜得到');assert.equal(after.results[0].doc,doc)
    assert.equal((await search(bob)).results.length,0,'重啟後 bob 仍看不到')
    const page=JSON.parse(await (await alice.fetch(`/api/docs/${doc}`)).text())
    assert.deepEqual(page.versions,[1,2],'兩個版本都還在')
    // 這一次的設定沒有 tracker：連網站管理者也看不到，資料原封不動留在資料庫。
    const dave=new Session(s.base);await dave.login('dave')
    for(const [who,x] of [['alice',alice],['dave',dave]])await noTracker(x,`沒開功能的 ${who}`,work1.ticket)
    await stop(s)

    // 對照：金鑰換掉，舊的工作階段讀不回來（使用者要重新登入），紀錄說得出原因；資料本身不受影響。
    s=await startServer(bin,'postgres-other-key',{issuer:idpURL,storage:'postgres',extra:withTracker,key:randomBytes(32).toString('base64')})
    const survivorOtherKey=new Session(s.base);survivorOtherKey.cookies=new Map(survivor.cookies)
    assert.equal((await meOf(survivorOtherKey)).status,401,'金鑰不同的伺服器讀不回舊的工作階段')
    assert.match(s.stderr(),/解不開/,'紀錄應說明有工作階段解不開')
    const fresh=new Session(s.base);await fresh.login('alice')
    assert.equal((await meOf(fresh)).status,200,'重新登入就好')
    // 工單功能關掉又打開、伺服器重啟過兩次：單、歷程、附件、角色與通知都和重啟前相同。
    assert.deepEqual(await work1.look(s.base),work1.seen,'重啟後的工單要和重啟前相同')
    await stop(s)
    console.log(`  工單：重啟後相同；倒出再還原也相同（${trackerMovesOut(dsn)}）`)
    console.log(`  PostgreSQL：重啟後資料仍在；這一段共 ${since(t0)}`)

    // 身分重新確認：另一個假登入服務（可以停權、可以讓 refresh 失敗），兩台伺服器共用資料庫與金鑰，claims_max_age 2 秒。
    {
      const t1=Date.now()
      const ctlPort=await freePort(),ctlURL=`http://127.0.0.1:${ctlPort}`
      const ctl=launch(ctlIdpBin,['-listen',`127.0.0.1:${ctlPort}`,'-issuer',ctlURL])
      await waitUp(ctlURL+'/.well-known/openid-configuration',ctl,'serveridp')
      const adm=async(path)=>{const r=await fetch(ctlURL+'/_adm/'+path);assert.equal(r.status,200,`serveridp ${path}`);return (await r.text()).trim()}
      const opts={issuer:ctlURL,storage:'postgres',extra:config,authExtra:'  claims_max_age: 2s\n'}
      const a=await startServer(bin,'reconfirm-a',opts),b=await startServer(bin,'reconfirm-b',opts)
      const meOf=(srv,from)=>{const x=new Session(srv.base);x.cookies=new Map(from.cookies);return x.fetch('/api/me')}
      const wait=ms=>sleep(ms)

      // 一、兩台同時遇到確認到期：同一個 cookie 不被登出（審查原本 6 次裡 6 次被登出）。六個工作階段一起到期、同時打兩台。
      const who=['alice','bob','carol','dave','alice','bob']
      const sessions=[]
      for(const u of who){const x=new Session(a.base);await x.login(u);sessions.push(x)}
      await wait(2300)
      const before=Number(await adm('stats'))
      const results=await Promise.all(sessions.flatMap(x=>[meOf(a,x),meOf(b,x),meOf(a,x),meOf(b,x)]))
      assert.deepEqual(results.map(r=>r.status),results.map(()=>200),'兩台同時遇到確認到期，每個請求都該是登入狀態')
      const asked=Number(await adm('stats'))-before
      assert.equal(asked,sessions.length,`每個工作階段只該向提供者確認一次，實際共 ${asked} 次（${sessions.length} 個工作階段）`)

      // 二、提供者的 token 端點失敗一次：那個請求回 503（帶 Retry-After），不登出；恢復後下一個請求立刻 200。
      const flaky=new Session(a.base);await flaky.login('carol')
      await wait(2300)
      await adm('fail?n=1&status=503')
      const down=await meOf(a,flaky)
      assert.equal(down.status,503,'確認到期那一刻提供者失敗：該回 503，不是 401');assert.ok(down.headers.get('retry-after'),'503 要帶 Retry-After')
      assert.equal(down.headers.get('content-type'),'application/problem+json')
      const t2=Date.now()
      const up=await meOf(b,flaky)
      assert.equal(up.status,200,'提供者恢復後的下一個請求（換一台）應 200：工作階段沒有被刪');assert.ok(Date.now()-t2<3000,'失敗的那台要放掉持有，下一個請求不必等到期')
      assert.equal((await meOf(a,flaky)).status,200)

      // 三、提供者明確撤銷（停權）：到期後回 401，而且之後一直是 401；別人不受影響。
      const victim=new Session(a.base);await victim.login('bob')
      const victimSub=(await (await victim.fetch('/api/me')).json()).subject
      const bystander=new Session(a.base);await bystander.login('carol')
      await adm('disable?sub='+encodeURIComponent(victimSub))
      await wait(2300)
      assert.equal((await meOf(a,victim)).status,401,'被停權的人在確認到期後該 401')
      assert.equal((await meOf(b,victim)).status,401,'另一台也是 401（工作階段已被刪）')
      assert.equal((await meOf(a,bystander)).status,200,'沒被停權的人不受影響')

      // 三之二、帳號在提供者那邊被刪除（Casdoor 回 HTTP 200 加 {status:error}，沒有 access_token）：和停權一樣 401，不是一直 503。
      const gone=new Session(a.base);await gone.login('dave')
      const goneSub=(await (await gone.fetch('/api/me')).json()).subject
      await adm('delete?sub='+encodeURIComponent(goneSub))
      await wait(2300)
      const goneNow=await meOf(a,gone)
      assert.equal(goneNow.status,401,'帳號被刪除的人在確認到期後該 401（503 表示被當成暫時故障，會一直卡到工作階段過期）')
      assert.equal((await meOf(b,gone)).status,401,'另一台也是 401（工作階段已被刪）')
      assert.equal((await meOf(a,bystander)).status,200,'別人不受影響')

      // 四、強制登出：同一個人的 cookie 兩台都立刻 401；別人不受影響。
      const target=new Session(a.base);await target.login('alice')
      const targetSub=(await (await target.fetch('/api/me')).json()).subject
      assert.equal((await meOf(a,target)).status,200);assert.equal((await meOf(b,target)).status,200)
      const run=(extra,env={})=>spawnSync(bin,['-config',a.cfg,...extra],{encoding:'utf8',env:{...process.env,GUILDHALL_SESSION_KEY:sessionKey,...env}})
      const revoked=run(['-revoke-subject',targetSub])
      assert.equal(revoked.status,0,`-revoke-subject 失敗：${revoked.stderr}`)
      const count=Number(revoked.stdout.match(/已刪除 (\d+) 個工作階段/)?.[1])
      assert.ok(count>=1,`應印出刪了幾個：${revoked.stdout}`)
      assert.equal((await meOf(a,target)).status,401,'強制登出後，甲立刻 401');assert.equal((await meOf(b,target)).status,401,'強制登出後，乙立刻 401')
      assert.equal(Number((run(['-revoke-subject',targetSub]).stdout.match(/已刪除 (\d+) 個/)||[])[1]),0,'再執行一次沒有東西可刪')
      assert.equal((await meOf(b,bystander)).status,200,'別人的登入不受影響')
      // 記憶體儲存碰不到執行中的行程：拒絕並說明，不假裝做了。
      const mem=await startServer(bin,'reconfirm-memory',{issuer:ctlURL})
      await stop(mem) // 只要它的設定檔
      const refused=spawnSync(bin,['-config',mem.cfg,'-revoke-subject',targetSub],{encoding:'utf8'})
      assert.notEqual(refused.status,0,'記憶體儲存的 -revoke-subject 應以非 0 結束');assert.match(refused.stderr,/碰不到/);assert.equal(refused.stdout,'')

      await stop(a);await stop(b)
      ctl.child.kill('SIGTERM');await ctl.exited;children.delete(ctl.child) // 檢查用的假服務沒有收尾邏輯，被訊號結束就是正常
      console.log(`  身分重新確認：兩台同時到期、提供者失敗一次、撤銷、帳號刪除、強制登出都通過（${since(t1)}）`)
    }
  }

  await stop(idp)

  // 四、啟動規則。
  {
    // 設定錯了要拒絕啟動，而且說得出為什麼；每一種都是真的行程、真的結束碼。
    const refuse=async(name,opts,pattern)=>{
      const p=await startServer(bin,name,{...opts,expectUp:false})
      const code=await p.exited
      children.delete(p.child)
      assert.notEqual(code,0,`${name}：應拒絕啟動`)
      assert.match(p.stderr(),pattern,`${name}：拒絕的原因不對\n${p.stderr()}`)
    }
    const db='database: {url: "postgres://u@127.0.0.1:1/db"}\n'
    await refuse('postgres-with-seed',{storage:'postgres',extra:`seed: ${JSON.stringify(seed)}\n${db}`},/seed/)
    await refuse('brand-color-other-key',{colors:'{surface: "#ffffff"}'},/surface/)
    await refuse('brand-color-bad-format',{colors:'{accent: "#fff"}'},/#RRGGBB/)
    await refuse('old-logo-url',{branding:'{name: X, logo_url: "https://cdn.example/logo.png"}'},/logo_file/)
    await refuse('logo-file-missing',{branding:`{name: X, logo_file: ${JSON.stringify(join(work,'none.png'))}}`},/logo_file/)
    await refuse('logo-wrong-type',{branding:`{name: X, logo_file: ${JSON.stringify(join(work,'web','index.html'))}}`},/logo_file/)
    await refuse('no-listen',{listen:false},/listen/)
    await refuse('claims-max-age-too-long',{authExtra:'  claims_max_age: 2h\n'},/claims_max_age/)
    // 工作階段金鑰：postgres 必填、夠長、不和 login_state_key 相同；memory 不能寫。
    const goodKey=randomBytes(32).toString('base64')
    await refuse('postgres-no-session-key',{storage:'postgres',key:null,extra:db},/必須設工作階段金鑰/)
    await refuse('postgres-short-session-key',{storage:'postgres',key:'too-short',extra:db},/session_key 太短/)
    await refuse('postgres-session-key-is-login-state-key',{storage:'postgres',key:goodKey,authExtra:`  login_state_key: ${JSON.stringify(goodKey)}\n`,extra:db},/login_state_key/)
    await refuse('memory-with-session-key',{key:goodKey},/storage 是 memory，卻設了工作階段金鑰/)
    // 資料庫密碼與 login_state_key 的來源：只能設一個、檔案讀不到都拒絕（公開網站不准寫在設定檔的規則，單元測試驗過）。
    const pwFile=join(work,'refuse_db_password');writeFileSync(pwFile,'x\n')
    await refuse('database-password-twice',{storage:'postgres',extra:`database: {url: "postgres://u:pw@127.0.0.1:1/db", password_file: ${JSON.stringify(pwFile)}}\n`},/只能擇一/)
    await refuse('database-password-file-missing',{storage:'postgres',extra:`database: {url: "postgres://u@127.0.0.1:1/db", password_file: ${JSON.stringify(join(work,'none'))}}\n`},/database\.password_file/)
    await refuse('login-state-key-two-sources',{storage:'postgres',key:goodKey,authExtra:`  login_state_key: ${JSON.stringify(goodKey+'x')}\n  login_state_key_file: ${JSON.stringify(pwFile)}\n`,extra:db},/只能設一個/)
    await refuse('login-state-key-env-unset',{storage:'postgres',key:goodKey,authExtra:'  login_state_key_env: GUILDHALL_NO_SUCH_VARIABLE\n',extra:db},/login_state_key_env/)
    // 資料庫連得上、卻永遠不回應：要在 connect_timeout 內以非 0 結束，並說「連不上」，不能卡住。
    const silent=createServer(()=>{});silent.on('connection',c=>c.on('error',()=>{}))
    await new Promise(r=>silent.listen(0,'127.0.0.1',r))
    try{
      const t1=Date.now()
      await refuse('database-silent',{storage:'postgres',extra:`database: {url: "postgres://u:s3cret-pw@127.0.0.1:${silent.address().port}/db?sslmode=disable", connect_timeout: 1s}\n`},/連不上/)
      assert.ok(Date.now()-t1<20000,'資料庫不回應時應在上限內結束')
    }finally{silent.closeAllConnections?.();silent.close()}
    await refuse('no-storage',{storage:'',extra:''},/storage/)
    await refuse('memory-with-database',{extra:db},/database\.url/)
  }
  // 沒有 ldflags 的建置：版本要來自建置資訊（commit），不能是籠統的 dev。
  if(spawnSync('git',['rev-parse','--git-dir'],{encoding:'utf8'}).status===0){
    const plain=join(work,'server-plain')
    go(['build','-o',plain,'./cmd/server'])
    const p=await startServer(plain,'plain')
    const v=(await (await fetch(p.base+'/healthz')).json()).version
    assert.match(v,/^(dev-[0-9a-f]{12}(-dirty)?|v[0-9].*)$/,`沒有 ldflags 時版本應來自 git：${v}`)
    await stop(p)
  }
  console.log(`server check ok（${since()}）`)
}finally{
  for(const c of children)c.kill('SIGKILL')
  rmSync(work,{recursive:true,force:true})
}
