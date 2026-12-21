// 建容器映像。只從打了 tag 的 commit 建置：
//   node tools/image.mjs            正式建置。HEAD 必須恰好打了一個 vX.Y.Z 的 tag、工作樹必須乾淨，否則拒絕；
//                                   映像標籤與 /healthz 的 version 都是那個 tag（例如 v0.2.0）。內容取自 git archive，
//                                   不是工作目錄，所以工作目錄裡多出來的檔案進不了映像。
//   node tools/image.mjs --dev      開發用建置，必須明寫旗標：版本是 dev-<提交編號前 12 碼>，有未提交的修改加 -dirty
//                                   （和 cmd/server 的 versionFrom 對沒有 tag 的建置給的版本相同）。內容取自工作目錄。
//   --name <名稱>                    映像名稱，預設 guildhall（要推到登錄庫時寫完整名稱，例如 registry.example/guildhall）
//   --repo <目錄>                    在別的 git 工作樹建置（測試用），預設是目前的
// 這個指令不推送映像，也不打 latest：部署只用 tag。需要 podman。
import {spawnSync} from 'node:child_process'
import {mkdtempSync,rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {fileURLToPath} from 'node:url'

// 版本 tag 的格式。.gitlab-ci.yml 的觸發條件必須是同一個正規式（tools/checks/gitlab-ci.mjs 比對）。
export const TAG=/^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/

function git(repo,args){
  const r=spawnSync('git',['-C',repo,...args],{encoding:'utf8'})
  if(r.status!==0)throw new Error(`git ${args.join(' ')} 失敗：${r.stderr.trim()}`)
  return r.stdout
}

export function describeRepo(repo){
  const head=git(repo,['rev-parse','HEAD']).trim()
  const dirty=git(repo,['status','--porcelain','--untracked-files=all']).trim()!==''
  const tags=git(repo,['tag','--points-at','HEAD']).split('\n').map(s=>s.trim()).filter(Boolean)
  return {head,dirty,tags}
}

// 正式建置的版本：HEAD 恰好打了 tag、工作樹乾淨才給，否則丟出說明原因的錯誤。
export function releaseVersion(repo){
  const {head,dirty,tags}=describeRepo(repo)
  const versions=tags.filter(t=>TAG.test(t))
  if(versions.length===0){
    const near=spawnSync('git',['-C',repo,'describe','--tags','--abbrev=0'],{encoding:'utf8'}).stdout.trim()
    throw new Error(`HEAD（${head.slice(0,12)}）沒有打 vX.Y.Z 格式的 tag${tags.length?`（只有 ${tags.join('、')}）`:''}，拒絕建置正式映像。`+
      `先打 tag（git tag v0.2.0），或明寫 --dev 做開發用建置。${near?`最近的 tag 是 ${near}。`:''}`)
  }
  if(versions.length>1)throw new Error(`HEAD 同時有多個版本 tag（${versions.join('、')}），分不出該用哪個，拒絕建置`)
  if(dirty)throw new Error('工作樹不乾淨（有未提交的修改或未追蹤的檔案），拒絕建置正式映像：先 commit 或清掉')
  return versions[0]
}

export function devVersion(repo){
  const {head,dirty}=describeRepo(repo)
  return `dev-${head.slice(0,12)}${dirty?'-dirty':''}`
}

// podman build 的參數，建置參數只在這裡定義。context 是建置內容的目錄；--format docker 才會保留 HEALTHCHECK。
// GitLab 上建映像的 .gitlab-ci.yml 沒有 node，直接呼叫 podman，它的參數必須和這裡逐項相同（tools/checks/gitlab-ci.mjs 比對）。
export function buildArgs({context,version,ref}){
  return ['build','--format','docker','-f',join(context,'deploy/Containerfile'),'--build-arg',`VERSION=${version}`,'-t',ref,context]
}

// 實際呼叫 podman build。quiet 為真時不印建置過程（冒煙測試用），失敗時才把輸出印出來。
export function buildImage({context,version,name,quiet=false}){
  const ref=`${name}:${version}`
  const r=spawnSync('podman',buildArgs({context,version,ref}),
    quiet?{encoding:'utf8',maxBuffer:64*1024*1024}:{stdio:'inherit'})
  if(r.error)throw new Error(`無法執行 podman：${r.error.message}`)
  if(r.status!==0)throw new Error(`podman build 失敗（結束碼 ${r.status}）${quiet?'\n'+r.stdout+r.stderr:''}`)
  return ref
}

function main(argv){
  const opt={dev:false,name:'guildhall',repo:null}
  for(let i=0;i<argv.length;i++){
    const a=argv[i]
    if(a==='--dev')opt.dev=true
    else if(a==='--name')opt.name=argv[++i]
    else if(a==='--repo')opt.repo=argv[++i]
    else throw new Error(`不認得的參數 ${a}（見檔案開頭的說明）`)
  }
  if(!opt.name||/\s/.test(opt.name))throw new Error('--name 需要一個映像名稱')
  const repo=opt.repo??git('.',['rev-parse','--show-toplevel']).trim()
  const version=opt.dev?devVersion(repo):releaseVersion(repo)
  let context=repo,tmp=null
  if(!opt.dev){
    // 內容取自 tag 指向的 commit：映像就是那個 commit 的內容，不受工作目錄裡其他東西影響。
    tmp=mkdtempSync(join(tmpdir(),'guildhall-image-'))
    const tar=spawnSync('sh',['-c','git -C "$1" archive --format=tar HEAD | tar -x -C "$2"','sh',repo,tmp],{encoding:'utf8'})
    if(tar.status!==0)throw new Error(`git archive 失敗：${tar.stderr}`)
    context=tmp
  }
  try{
    const ref=buildImage({context,version,name:opt.name})
    console.log(`映像 ${ref}（版本 ${version}${opt.dev?'，開發用建置':''}）`)
  }finally{
    if(tmp)rmSync(tmp,{recursive:true,force:true})
  }
}

if(process.argv[1]===fileURLToPath(import.meta.url)){
  try{main(process.argv.slice(2))}catch(e){console.error('image：'+e.message);process.exit(1)}
}
