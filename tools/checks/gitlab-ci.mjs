// .gitlab-ci.yml 只在版本 tag 建映像，而且建出來的必須和 node tools/image.mjs 建的是同一個東西。
// GitLab 的建映像主機沒有 node，那邊直接呼叫 podman；兩份建置參數各寫一次，這支檢查把它們綁在一起：
// tools/image.mjs 的 buildArgs() 是唯一定義，.gitlab-ci.yml 的 podman build 要逐項相同，tag 格式也要是同一個正規式。
// 另外守住：內容取自 tag 指向的 commit、同一版本不覆蓋、不推 latest、密碼不放在命令列、登入檔用完就刪、不寫任何主機名稱。
// 規則寫成純函式 problems()，先拿真正的檔案確認乾淨，再對它做一批改壞的反例，每一個都要被抓到（規則本身會咬人）。
import {readFileSync} from 'node:fs'
import {resolve,dirname} from 'node:path'
import {fileURLToPath} from 'node:url'
import assert from 'node:assert/strict'
import {TAG,buildArgs} from '../image.mjs'

const root=resolve(dirname(fileURLToPath(import.meta.url)),'../..')

// 很小的 shell 斷詞：空白分隔，雙引號與單引號內的空白不斷開，引號本身去掉。夠用來比對一行 podman build。
export function words(line){
  const out=[];let cur='',q=null,has=false
  for(const c of line){
    if(q){if(c===q)q=null;else cur+=c;continue}
    if(c==='"'||c==="'"){q=c;has=true;continue}
    if(/\s/.test(c)){if(has||cur){out.push(cur);cur='';has=false}continue}
    cur+=c
  }
  if(has||cur)out.push(cur)
  return out
}

// GitLab 的全域保留字（docs.gitlab.com/ci/yaml/ 的 Global keywords，含已不建議但仍有效的全域 image、services 等）。
const GLOBAL=new Set(['default','include','stages','variables','workflow','spec','image','services','cache','before_script','after_script'])
// 工作底下 GitLab 認得的設定（同一頁的 Job keywords）。頂層的 workflow 底下只會有 rules、name、auto_cancel，也一起放進來。
const JOB_KEYS=new Set(['after_script','allow_failure','artifacts','before_script','cache','coverage','dast_configuration','dependencies',
  'environment','extends','hooks','identity','id_tokens','image','inherit','interruptible','manual_confirmation','needs','pages','parallel',
  'release','resource_group','retry','rules','run','script','secrets','services','stage','tags','timeout','trigger','variables','when',
  'name','auto_cancel'])

// expected：buildArgs 用代號填出來的參數（CTX、VER、REF），CI 檔裡對應的是 ${CTX}、${CI_COMMIT_TAG}、${REF}。
export function problems(ci,{tag=TAG,expected=buildArgs({context:'CTX',version:'VER',ref:'REF'})}={}){
  const out=[]
  const lines=ci.split('\n')
  const code=lines.filter(l=>!/^\s*#/.test(l))
  const body=code.join('\n')

  // 〇、GitLab 讀得懂：頂層只有 workflow 與一個工作，工作名稱不能是 GitLab 的保留字（例如 image 是全域預設映像，
  //     取這個名字整份設定就讀不懂，連 workflow 的條件都來不及判斷，推任何分支都會生出一條失敗的 pipeline），
  //     工作底下的設定名稱要是 GitLab 認得的（打錯字一樣整份讀不懂）。
  const top=code.map(l=>l.match(/^([^\s#][^:]*):/)?.[1]).filter(Boolean)
  const jobs=top.filter(k=>k!=='workflow')
  if(!top.includes('workflow')||jobs.length!==1)out.push(`頂層只能有 workflow 與一個工作（目前：${top.join('、')}）`)
  for(const j of jobs)if(GLOBAL.has(j))out.push(`工作不能取名叫 ${j}：這是 GitLab 設定的保留字，整份設定會讀不懂`)
  const jobKeys=code.map(l=>l.match(/^ {2}([A-Za-z_]+):/)?.[1]).filter(Boolean)
  for(const k of jobKeys)if(!JOB_KEYS.has(k))out.push(`工作底下沒有 ${k} 這個設定（GitLab 不認得，整份設定會讀不懂）`)

  // 一、只在版本 tag 跑：整份只有一條 if 規則，而且就是 tools/image.mjs 的 TAG。
  const ifs=code.filter(l=>/^\s*-?\s*if:/.test(l)).map(l=>l.replace(/^\s*-?\s*if:\s*/,'').trim())
  const want=`$CI_COMMIT_TAG =~ /${tag.source}/`
  if(ifs.length!==1||ifs[0]!==want)out.push(`觸發條件只能有一條，而且是 ${want}（目前：${ifs.join(' | ')||'沒有'}）`)
  if(!/^workflow:\s*$/m.test(body))out.push('要用 workflow: rules 限制整條 pipeline，不是只限制某個工作')

  // 二、runner：有 podman 的 shell runner。
  if(!/^\s*tags:\s*\[image-build\]\s*$/m.test(body))out.push('建映像的工作要寫 tags: [image-build]')

  // 三、映像名稱與暫存位置。
  if(!/^\s*REF:\s*\$\{CI_REGISTRY_IMAGE\}:\$\{CI_COMMIT_TAG\}\s*$/m.test(body))out.push('REF 要是 ${CI_REGISTRY_IMAGE}:${CI_COMMIT_TAG}')
  if(!/^\s*CTX:\s*\/tmp\/guildhall-ci-\$\{CI_JOB_ID\}\s*$/m.test(body))out.push('CTX 要是 /tmp/guildhall-ci-${CI_JOB_ID}（每個工作自己的目錄）')
  if(!/^\s*REGISTRY_AUTH_FILE:\s*\/tmp\/guildhall-ci-\$\{CI_JOB_ID\}\.auth\.json\s*$/m.test(body))out.push('登入檔要放在這個工作自己的位置（REGISTRY_AUTH_FILE），才不會和別的工作互相登出')

  // 四、建置參數和 tools/image.mjs 逐項相同。
  const builds=code.filter(l=>/\bpodman\s+build\b/.test(l))
  if(builds.length!==1)out.push(`podman build 要剛好一行（目前 ${builds.length} 行）`)
  else{
    const got=words(builds[0].replace(/^\s*-\s*/,'')).slice(1)
      .map(w=>w.replaceAll('${CTX}','CTX').replaceAll('${CI_COMMIT_TAG}','VER').replaceAll('${REF}','REF'))
    if(JSON.stringify(got)!==JSON.stringify(expected))out.push(`podman build 的參數和 tools/image.mjs 不同：\n  CI   ${got.join(' ')}\n  本機 ${expected.join(' ')}`)
  }

  // 五、內容取自 tag 指向的 commit，不是工作目錄。
  const at=(re)=>code.findIndex(l=>re.test(l))
  const archive=at(/git archive\b.*"\$\{CI_COMMIT_SHA\}"/)
  if(archive<0)out.push('建置內容要用 git archive 從 ${CI_COMMIT_SHA} 取出')
  if(at(/tar -x\b.*-C "\$\{CTX\}"/)<0)out.push('git archive 的內容要解到 ${CTX}')

  // 六、同一版本不覆蓋：建之前先查映像庫，只有明確「manifest unknown」才往下。
  const inspect=at(/podman manifest inspect "\$\{REF\}"/),unknown=at(/manifest unknown/),build=at(/\bpodman\s+build\b/),push=at(/\bpodman\s+push\b/)
  if(inspect<0||unknown<0)out.push('建之前要用 podman manifest inspect 查映像庫，而且只在回「manifest unknown」時才繼續')
  else if(build>=0&&!(inspect<build&&unknown<build))out.push('查映像庫要在 podman build 之前')

  // 七、推送：只推 ${REF}，不推 latest；推之前確認映像標示的版本就是 tag。
  const pushes=code.filter(l=>/\bpodman\s+push\b/.test(l))
  if(pushes.length!==1||!/"\$\{REF\}"\s*$/.test(pushes[0]))out.push('podman push 要剛好一行，推的是 "${REF}"')
  if(/\blatest\b/.test(body))out.push('不推、也不提 latest：部署只認版本號')
  const label=at(/org\.opencontainers\.image\.version/)
  if(label<0||(push>=0&&label>push))out.push('推之前要確認映像的 org.opencontainers.image.version 就是這個 tag')
  if(!/--digestfile\b/.test(pushes[0]||''))out.push('推送要留下 digest（--digestfile），部署宣告寫 digest')

  // 八、密碼走標準輸入，不出現在命令列（ps 看得到）。
  const logins=code.filter(l=>/\bpodman\s+login\b/.test(l))
  if(logins.length!==1||!/--password-stdin\b/.test(logins[0])||/\s(-p|--password)(\s|=)/.test(logins[0]))out.push('podman login 要用 --password-stdin，不能用 -p 或 --password 把密碼放在命令列')

  // 九、收尾：after_script 刪掉暫存目錄與登入檔（CTX 開頭的都刪）、拿掉本機映像。
  const after=body.split(/^\s*after_script:\s*$/m)[1]||''
  if(!/rm -rf "\$\{CTX\}" "\$\{CTX\}"\.\*/.test(after))out.push('after_script 要刪掉 ${CTX} 與 ${CTX}.*（含登入檔與暫存的 tar）')
  if(!/podman rmi "\$\{REF\}"/.test(after))out.push('after_script 要拿掉建好的本機映像')

  // 十、repo 公開：不寫任何主機名稱或網址，只用 GitLab 內建的變數。
  for(const l of code){
    if(/:\/\//.test(l)||/\b[a-z0-9-]+\.(com|net|org|io|dev|local|tw|jp|cn|cloud)\b/i.test(l.replace(/org\.opencontainers\.image\.version/g,'')))
      out.push(`不寫主機名稱或網址：${l.trim()}`)
  }
  return out
}

// ---- 規則本身會咬人：拿真正的檔案改壞，每一種都要被抓到 ----
const real=readFileSync(resolve(root,'.gitlab-ci.yml'),'utf8')
const swap=(from,to)=>{assert.ok(real.includes(from),`反例的原文找不到：${from}`);return real.replace(from,to)}
const ruleLine=`    - if: $CI_COMMIT_TAG =~ /${TAG.source}/`
const bad=[
  ['工作取名叫保留字 image（2026-12-21 真的發生過，GitLab 回設定讀不懂）',swap('\nbuild-image:\n','\nimage:\n'),/保留字/],
  ['工作底下的設定打錯字',swap('  script:\n','  scripts:\n'),/沒有 scripts 這個設定/],
  ['多一個工作',swap('\nbuild-image:\n','\nlint:\n  script: [true]\n\nbuild-image:\n'),/一個工作/],
  ['main 也跑',swap(ruleLine,ruleLine+'\n    - if: $CI_COMMIT_BRANCH == "main"'),/觸發條件只能有一條/],
  ['tag 格式和本機不同',swap(ruleLine,'    - if: $CI_COMMIT_TAG =~ /^v.*$/'),/觸發條件只能有一條/],
  ['沒有 workflow',swap('workflow:\n','wf:\n'),/workflow: rules/],
  ['跑在別的 runner',swap('tags: [image-build]','tags: [linux, amd64]'),/tags: \[image-build\]/],
  ['少了 --format docker（HEALTHCHECK 會不見）',swap('podman build --format docker ','podman build '),/參數和 tools\/image\.mjs 不同/],
  ['版本寫死',swap('"VERSION=${CI_COMMIT_TAG}"','"VERSION=dev"'),/參數和 tools\/image\.mjs 不同/],
  ['從工作目錄建',swap('-t "${REF}" "${CTX}"','-t "${REF}" .'),/參數和 tools\/image\.mjs 不同/],
  ['兩行 build',swap('    - podman push','    - podman build -t x .\n    - podman push'),/podman build 要剛好一行/],
  ['不用 git archive',swap('git archive --format=tar -o "${CTX}.tar" "${CI_COMMIT_SHA}"','cp -r . "${CTX}"'),/git archive/],
  ['不查映像庫就建',swap('podman manifest inspect "${REF}"','true'),/manifest inspect/],
  ['查不到就當作沒有',swap('grep -q "manifest unknown"','grep -q "."'),/manifest inspect/],
  ['推 latest',swap('    - podman push','    - podman push "${CI_REGISTRY_IMAGE}:latest"\n    - podman push'),/latest|剛好一行/],
  ['推之前不看版本標示',swap('org.opencontainers.image.version','org.opencontainers.image.title'),/image\.version/],
  ['不留 digest',swap('podman push --digestfile "${CTX}.digest" ','podman push '),/digestfile/],
  ['密碼放在命令列',swap('printf \'%s\' "${CI_REGISTRY_PASSWORD}" | podman login -u "${CI_REGISTRY_USER}" --password-stdin','podman login -u "${CI_REGISTRY_USER}" -p "${CI_REGISTRY_PASSWORD}"'),/password-stdin/],
  ['共用登入檔',swap('REGISTRY_AUTH_FILE: /tmp/guildhall-ci-${CI_JOB_ID}.auth.json','REGISTRY_AUTH_FILE: /tmp/auth.json'),/登入檔/],
  ['不清登入檔',swap('rm -rf "${CTX}" "${CTX}".*','rm -rf "${CTX}"'),/after_script 要刪掉/],
  ['寫了主機名稱',swap('REF: ${CI_REGISTRY_IMAGE}:${CI_COMMIT_TAG}','REF: registry.example.com/guildhall:${CI_COMMIT_TAG}'),/主機名稱|REF 要是/],
]
for(const [why,text,pattern] of bad){
  const p=problems(text)
  assert.ok(p.some(m=>pattern.test(m)),`反例「${why}」沒有被抓到（得到：${p.join('；')||'沒有問題'}）`)
}
// tools/image.mjs 多了一個建置參數、CI 沒跟上，也要紅。
assert.ok(problems(real,{expected:[...buildArgs({context:'CTX',version:'VER',ref:'REF'}),'--pull=always']}).some(m=>/參數和 tools\/image\.mjs 不同/.test(m)),'本機多一個建置參數時沒有被抓到')
// 斷詞自測。
assert.deepEqual(words(`a "b c" 'd e' "" f`),['a','b c','d e','','f'])

const found=problems(real)
if(found.length){console.error('.gitlab-ci.yml：\n- '+found.join('\n- '));process.exit(1)}
console.log(`gitlab-ci：.gitlab-ci.yml 只在版本 tag 建映像，建置參數和 tools/image.mjs 相同（${bad.length+1} 個反例都抓得到）`)
