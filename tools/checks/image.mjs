// 映像建置的檢查（很快，不建映像）：
//   一、tools/image.mjs 的「只從 tag 建置」：在暫時的 git 倉庫、用假的 podman 實際執行它——
//       HEAD 沒打 tag、tag 打在更早的 commit、工作樹不乾淨（改了檔或有未追蹤的檔）、tag 不是 vX.Y.Z、同時多個 tag，都要拒絕且不呼叫 podman；
//       打了 tag 且乾淨才建，映像標籤與 VERSION 建置參數都是那個 tag，內容取自 git archive（不含 .git 與被忽略的檔案）；
//       --dev 要明寫，版本是 dev-<提交編號前 12 碼>（有修改加 -dirty）。
//   二、deploy/Containerfile 與 .containerignore 的不變條件：基底映像寫完整名稱並釘 digest、最終映像以非 root 數字使用者執行、
//       有 HEALTHCHECK、版本必須由建置帶進來、不帶秘密。
// 真的建映像與起容器的冒煙測試是 tools/image-smoke.mjs（太慢，不放在驗收裡）。
import {spawnSync} from 'node:child_process'
import {mkdtempSync,mkdirSync,writeFileSync,readFileSync,rmSync,chmodSync,existsSync,copyFileSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
import assert from 'node:assert/strict'

const root=resolve(import.meta.dirname,'../..')
const work=mkdtempSync(join(resolve(process.env.TMPDIR||tmpdir()),'guildhall-image-check-'))
process.on('exit',()=>rmSync(work,{recursive:true,force:true}))
const run=(cmd,args,opt={})=>spawnSync(cmd,args,{encoding:'utf8',...opt})
const git=(repo,...args)=>{
  const r=run('git',['-C',repo,'-c','user.name=t','-c','user.email=t@example.invalid','-c','commit.gpgsign=false','-c','tag.gpgsign=false',...args])
  assert.equal(r.status,0,`git ${args.join(' ')}：${r.stderr}`);return r.stdout.trim()
}

// ---- 一、只從 tag 建置 ----

// 假的 podman：把收到的參數一行一個記下來，並把建置內容目錄（最後一個參數）的檔案清單存起來。
const bin=join(work,'bin');mkdirSync(bin)
const log=join(work,'podman.log'),ctxList=join(work,'context.txt')
writeFileSync(join(bin,'podman'),`#!/bin/sh
for a in "$@"; do printf '%s\\n' "$a" >> "${log}"; done
printf -- '---\\n' >> "${log}"
for last in "$@"; do :; done
(cd "$last" && find . -mindepth 1 -not -path './.git/*' | sort) > "${ctxList}"
exit 0
`)
chmodSync(join(bin,'podman'),0o755)

let n=0
function newRepo(){
  const repo=join(work,'repo'+(++n));mkdirSync(join(repo,'deploy'),{recursive:true})
  git(work,'init','-q','-b','main',repo)
  copyFileSync(join(root,'deploy/Containerfile'),join(repo,'deploy/Containerfile'))
  writeFileSync(join(repo,'a.txt'),'一\n');writeFileSync(join(repo,'.gitignore'),'secret.local\n')
  git(repo,'add','-A');git(repo,'commit','-q','-m','first')
  return repo
}
function image(repo,...args){
  rmSync(log,{force:true});rmSync(ctxList,{force:true})
  const r=run(process.execPath,[join(root,'tools/image.mjs'),'--repo',repo,...args],{env:{...process.env,PATH:bin+':'+process.env.PATH}})
  const calls=existsSync(log)?readFileSync(log,'utf8').split('---\n').filter(Boolean).map(c=>c.trim().split('\n')):[]
  return {status:r.status,stderr:r.stderr,stdout:r.stdout,calls,ctx:existsSync(ctxList)?readFileSync(ctxList,'utf8').trim().split('\n'):[]}
}
function refused(r,why,pattern){
  assert.notEqual(r.status,0,`${why}：應該拒絕建置`)
  assert.equal(r.calls.length,0,`${why}：拒絕時不該呼叫 podman`)
  assert.match(r.stderr,pattern,`${why}：要說明拒絕的原因`)
}
const arg=(call,flag)=>call[call.indexOf(flag)+1]

{ // HEAD 沒打 tag
  const repo=newRepo()
  refused(image(repo),'HEAD 沒打 tag',/沒有打 vX\.Y\.Z/)
}
{ // tag 在更早的 commit，HEAD 又往前走了
  const repo=newRepo();git(repo,'tag','v0.1.0')
  writeFileSync(join(repo,'a.txt'),'二\n');git(repo,'commit','-q','-am','second')
  refused(image(repo),'tag 在更早的 commit',/沒有打 vX\.Y\.Z/)
}
{ // 打了 tag 且乾淨：建，版本與標籤都是 tag；內容取自 git archive
  const repo=newRepo();git(repo,'tag','v0.2.0')
  writeFileSync(join(repo,'secret.local'),'被 .gitignore 忽略的檔案不能進映像\n') // 被忽略的檔案不算「不乾淨」，但絕不能進映像
  const r=image(repo)
  assert.equal(r.status,0,r.stderr);assert.equal(r.calls.length,1,'只呼叫一次 podman')
  const [call]=r.calls
  assert.equal(call[0],'build');assert.equal(arg(call,'--format'),'docker','要用 docker 格式才保留 HEALTHCHECK')
  assert.equal(arg(call,'--build-arg'),'VERSION=v0.2.0','映像裡的版本就是 tag')
  assert.equal(arg(call,'-t'),'guildhall:v0.2.0','映像標籤就是 tag')
  assert.ok(!call.includes('guildhall:latest')&&!call.some(a=>/latest/.test(a)),'不打 latest')
  assert.ok(r.ctx.includes('./a.txt')&&r.ctx.includes('./deploy/Containerfile'),`建置內容應是 tag 的內容：${r.ctx}`)
  assert.ok(!r.ctx.includes('./secret.local')&&!r.ctx.some(f=>f.startsWith('./.git/')),`建置內容不該有被忽略的檔案與 .git：${r.ctx}`)
  // 映像名稱可換，tag 不變。
  const named=image(repo,'--name','registry.example/guildhall');assert.equal(arg(named.calls[0],'-t'),'registry.example/guildhall:v0.2.0')
}
{ // 打了 annotated tag 也行；tag 帶預發行標記也行
  const repo=newRepo();git(repo,'tag','-a','v1.0.0-rc.1','-m','rc')
  const r=image(repo);assert.equal(r.status,0,r.stderr);assert.equal(arg(r.calls[0],'-t'),'guildhall:v1.0.0-rc.1')
}
{ // tag 在 HEAD，但工作樹不乾淨
  const repo=newRepo();git(repo,'tag','v0.2.0')
  writeFileSync(join(repo,'a.txt'),'改了還沒 commit\n')
  refused(image(repo),'已追蹤的檔案有修改',/工作樹不乾淨/)
  git(repo,'checkout','-q','--','a.txt')
  writeFileSync(join(repo,'new.txt'),'還沒追蹤\n')
  refused(image(repo),'有未追蹤的檔案',/工作樹不乾淨/)
}
{ // tag 不是 vX.Y.Z、或同時有多個版本 tag
  const repo=newRepo();git(repo,'tag','release-1')
  refused(image(repo),'tag 不是 vX.Y.Z 格式',/沒有打 vX\.Y\.Z/)
  git(repo,'tag','v0.2.0');git(repo,'tag','v0.2.1')
  refused(image(repo),'同時有兩個版本 tag',/多個版本 tag/)
}
{ // --dev 要明寫；版本是 dev-<提交編號前 12 碼>，有修改加 -dirty；就算 HEAD 有 tag，開發建置也不拿 tag 當版本
  const repo=newRepo();const sha=git(repo,'rev-parse','HEAD').slice(0,12)
  const r=image(repo,'--dev');assert.equal(r.status,0,r.stderr)
  assert.equal(arg(r.calls[0],'--build-arg'),`VERSION=dev-${sha}`);assert.equal(arg(r.calls[0],'-t'),`guildhall:dev-${sha}`)
  assert.match(r.stdout,/開發用建置/)
  writeFileSync(join(repo,'a.txt'),'改了\n')
  const dirty=image(repo,'--dev');assert.equal(arg(dirty.calls[0],'--build-arg'),`VERSION=dev-${sha}-dirty`)
  assert.ok(dirty.ctx.includes('./a.txt'),'開發建置用工作目錄當內容')
  git(repo,'checkout','-q','--','a.txt');git(repo,'tag','v0.3.0')
  assert.equal(arg(image(repo,'--dev').calls[0],'--build-arg'),`VERSION=dev-${sha}`)
}
{ // 看不懂的參數、沒有名稱：拒絕
  const repo=newRepo();git(repo,'tag','v0.2.0')
  refused(image(repo,'--force'),'不認得的參數',/不認得的參數/)
  refused(image(repo,'--name'),'--name 沒有值',/--name/)
}

// ---- 二、Containerfile 與 .containerignore ----

const cf=readFileSync(join(root,'deploy/Containerfile'),'utf8')
const lines=cf.split('\n').filter(l=>!l.trim().startsWith('#'))
const froms=lines.filter(l=>/^FROM\s/.test(l)).map(l=>l.split(/\s+/)[1])
assert.ok(froms.length>=3,'應是多階段建置（前端、伺服器、最終映像）')
for(const image of froms){
  assert.match(image,/^[a-z0-9.-]+\.[a-z]+\/[\w./-]+(?::[\w.-]+)?@sha256:[0-9a-f]{64}$/,`基底映像要寫完整名稱（含登錄庫）並釘 digest：${image}`)
}
const finalStage=lines.slice(lines.map(l=>/^FROM\s/.test(l)).lastIndexOf(true))
const users=finalStage.filter(l=>/^USER\s/.test(l)).map(l=>l.split(/\s+/)[1])
assert.ok(users.length>0,'最終映像要明寫 USER')
assert.match(users.at(-1),/^[1-9]\d*(:[1-9]\d*)?$/,`最終映像的使用者要是非 root 的數字 uid：${users.at(-1)}`)
assert.ok(finalStage.some(l=>/^HEALTHCHECK\s/.test(l)&&/-healthcheck/.test(l)),'最終映像要有 HEALTHCHECK（執行檔的 -healthcheck）')
assert.ok(finalStage.some(l=>/^ENTRYPOINT\s+\[/.test(l)),'ENTRYPOINT 用 exec 形式')
assert.ok(finalStage.filter(l=>/^COPY\s/.test(l)).every(l=>/--from=/.test(l)),'最終映像只從建置階段複製，不直接複製原始碼')
const versionArgs=lines.filter(l=>/^ARG VERSION\b/.test(l))
assert.ok(versionArgs.length>0&&versionArgs.every(l=>/^ARG VERSION\s*$/.test(l)),'版本由 --build-arg VERSION 帶進來，每個階段都不給預設值')
assert.ok(lines.some(l=>/test -n "\$VERSION"/.test(l)),'沒給版本要拒絕建置')
assert.ok(lines.some(l=>/CGO_ENABLED=0/.test(l)),'伺服器要 CGO_ENABLED=0')
assert.ok(lines.some(l=>/-X main\.version=\$VERSION/.test(l)),'版本用 ldflags 帶入 cmd/server 的 main.version')
assert.match(readFileSync(join(root,'cmd/server/main.go'),'utf8'),/\nvar version = ""/,'cmd/server 要有 ldflags 指向的 main.version')
for(const l of lines.filter(l=>/^(ENV|ARG)\s/.test(l)))assert.doesNotMatch(l,/PASSWORD|SECRET|TOKEN|KEY/i,`映像裡不放秘密：${l}`)
const ignore=readFileSync(join(root,'.containerignore'),'utf8').split('\n').map(s=>s.trim())
for(const want of ['.git','.local','.env*','**/node_modules'])assert.ok(ignore.includes(want),`.containerignore 要排除 ${want}`)
console.log('image check ok')
