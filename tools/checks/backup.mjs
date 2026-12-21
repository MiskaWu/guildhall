// 備份腳本（deploy/backup.sh）的檢查：用假的容器引擎實際執行它，不起任何容器（所以很快）。
//   成功：產生帶日期的 .dump 與記錄 .json（sha256、筆數）、沒有暫存檔殘留；
//   保留天數：只刪超過天數的 guildhall-*.dump 與它的記錄，不動別的檔案，也不動新的；
//   失敗要以非 0 結束、不留半份、而且不刪任何舊檔：pg_dump 失敗、匯出是空的、pg_restore 讀不回來、
//     匯出期間資料一直在變、容器不對、目錄不存在、--require-mount 但不是掛載點、參數不對；
//   備份目錄和 PostgreSQL 資料在同一個檔案系統就拒絕（反例），--allow-same-disk 才放行；在另一個檔案系統就放行。
// 真的 pg_dump 到真的 PostgreSQL 的備份與還原，由 tools/image-smoke.mjs 跑。
import {spawnSync} from 'node:child_process'
import {mkdtempSync,mkdirSync,writeFileSync,readFileSync,readdirSync,rmSync,chmodSync,existsSync,utimesSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join,resolve} from 'node:path'
import {createHash} from 'node:crypto'
import assert from 'node:assert/strict'

const root=resolve(import.meta.dirname,'../..')
const script=join(root,'deploy/backup.sh')
const work=mkdtempSync(join(resolve(process.env.TMPDIR||tmpdir()),'guildhall-backup-check-'))
process.on('exit',()=>rmSync(work,{recursive:true,force:true}))

// 假的引擎：看收到的指令回答。行為由環境變數控制。
const engine=join(work,'engine');const state=join(work,'state');mkdirSync(state)
writeFileSync(engine,`#!/bin/bash
cmd="$1"; shift
case "$cmd" in
  inspect) printf '%s' "\${FAKE_DATA_PATH:-}" ;;
  exec)
    [ "$1" = "-i" ] && { shift; cat > /dev/null; [ "\${FAKE_LIST_FAIL:-0}" = 0 ] || exit 1; exit 0; }
    shift  # 容器名稱
    [ "$1" = "sh" ] && shift && [ "$1" = "-c" ] && shift
    case "$1" in
      *'-n "$POSTGRES_USER"'*) exit "\${FAKE_ENV_FAIL:-0}" ;;
      *psql*)
        n=$(( $(cat "${state}/psql" 2>/dev/null || echo 0) + 1 )); echo "$n" > "${state}/psql"
        docs=7; [ "\${FAKE_FLAP:-0}" = 1 ] && docs=$((7 + n))
        printf '{"documents":%s,"versions":12,"sharings":9,"raw_bytes":3456,"migrations":8}\\n' "$docs" ;;
      *pg_dump*)
        [ "\${FAKE_DUMP_FAIL:-0}" = 0 ] || { printf 'PGDMP-partial'; exit 1; }
        [ "\${FAKE_DUMP_EMPTY:-0}" = 1 ] && exit 0
        printf 'PGDMP-fake-dump-bytes-%s' "$RANDOM" ;;
      *) echo "fake engine: 不認得 $*" >&2; exit 9 ;;
    esac ;;
  *) echo "fake engine: 不認得 $cmd" >&2; exit 9 ;;
esac
`)
chmodSync(engine,0o755)

let n=0
const newDir=()=>{const d=join(work,'backup'+(++n));mkdirSync(d);return d}
const days=d=>new Date(Date.now()-d*86400_000)
const age=(file,d)=>utimesSync(file,days(d),days(d))
function backup(args,env={}){
  rmSync(join(state,'psql'),{force:true})
  const r=spawnSync('bash',[script,...args],{encoding:'utf8',env:{...process.env,FAKE_DATA_PATH:'/proc',...env}})
  return {status:r.status,out:r.stdout,err:r.stderr}
}
const base=dir=>['--dir',dir,'--engine',engine,'--container','guildhall-db']
const dumps=dir=>readdirSync(dir).filter(f=>/^guildhall-.*\.dump$/.test(f))
const leftovers=dir=>readdirSync(dir).filter(f=>f.startsWith('.guildhall-backup.'))

// 一、成功：檔名帶日期、記錄正確、沒有暫存檔
{
  const dir=newDir()
  const r=backup(base(dir));assert.equal(r.status,0,r.err)
  const files=dumps(dir);assert.equal(files.length,1)
  assert.match(files[0],/^guildhall-\d{4}-\d{2}-\d{2}_\d{6}\.dump$/,'檔名要帶日期與時間')
  const meta=JSON.parse(readFileSync(join(dir,files[0]+'.json'),'utf8'))
  assert.equal(meta.file,files[0]);assert.deepEqual(meta.counts,{documents:7,versions:12,sharings:9,raw_bytes:3456,migrations:8})
  const body=readFileSync(join(dir,files[0]))
  assert.equal(meta.sha256,createHash('sha256').update(body).digest('hex'),'記錄的 sha256 要是檔案的');assert.equal(meta.bytes,body.length)
  assert.deepEqual(leftovers(dir),[]);assert.match(r.out,/備份完成/);assert.match(r.out,/文件 7、版本 12/)
}
// 二、保留天數：只刪超過天數的備份與它的記錄；不動別的檔案；新的在
{
  const dir=newDir()
  const mk=(name,d)=>{const f=join(dir,name);writeFileSync(f,'x');age(f,d);return f}
  mk('guildhall-2026-01-01_000000.dump',20);mk('guildhall-2026-01-01_000000.dump.json',20)
  mk('guildhall-2026-02-01_000000.dump',5);mk('guildhall-2026-02-01_000000.dump.json',5)
  mk('notes.txt',400);mk('other-2026.dump',400) // 不是我們的備份，再舊也不能刪
  const r=backup([...base(dir)]);assert.equal(r.status,0,r.err) // 預設 14 天
  const left=readdirSync(dir)
  assert.ok(!left.includes('guildhall-2026-01-01_000000.dump')&&!left.includes('guildhall-2026-01-01_000000.dump.json'),'超過 14 天的備份與記錄要刪')
  assert.ok(left.includes('guildhall-2026-02-01_000000.dump')&&left.includes('guildhall-2026-02-01_000000.dump.json'),'沒超過的要留')
  assert.ok(left.includes('notes.txt')&&left.includes('other-2026.dump'),'不是 guildhall-*.dump 的檔案不能動')
  assert.equal(left.filter(f=>/^guildhall-\d{4}-\d{2}-\d{2}_\d{6}\.dump$/.test(f)&&f>'guildhall-2026-12').length,1,'這次的備份在')
  const dir2=newDir();const old=join(dir2,'guildhall-2026-01-01_000000.dump');writeFileSync(old,'x');age(old,20)
  assert.equal(backup([...base(dir2),'--keep-days','30']).status,0);assert.ok(existsSync(old),'--keep-days 30：20 天的要留')
  const dir3=newDir();const old3=join(dir3,'guildhall-2026-01-01_000000.dump');writeFileSync(old3,'x');age(old3,3)
  assert.equal(backup([...base(dir3),'--keep-days','2']).status,0);assert.ok(!existsSync(old3),'--keep-days 2：3 天的要刪')
}
// 三、失敗：非 0、不留半份、不刪任何舊檔
const failures={
  'pg_dump 失敗':{env:{FAKE_DUMP_FAIL:'1'},err:/pg_dump 失敗/},
  '匯出的檔案是空的':{env:{FAKE_DUMP_EMPTY:'1'},err:/空的/},
  'pg_restore 讀不回來':{env:{FAKE_LIST_FAIL:'1'},err:/讀不回來/},
  '匯出期間資料一直在變':{env:{FAKE_FLAP:'1'},err:/一直在變/},
  '容器沒有資料庫環境變數':{env:{FAKE_ENV_FAIL:'1'},err:/POSTGRES_USER/},
}
for(const [name,{env,err}] of Object.entries(failures)){
  const dir=newDir();const old=join(dir,'guildhall-2026-01-01_000000.dump');writeFileSync(old,'舊的好備份');age(old,100)
  const r=backup(base(dir),env)
  assert.notEqual(r.status,0,`${name}：要以非 0 結束`);assert.match(r.err,err,`${name}：要說明原因：${r.err}`)
  assert.deepEqual(dumps(dir),['guildhall-2026-01-01_000000.dump'],`${name}：不能留下新的備份檔（半份也不行）`)
  assert.deepEqual(leftovers(dir),[],`${name}：暫存檔要收掉`)
  assert.equal(readFileSync(old,'utf8'),'舊的好備份',`${name}：失敗時不能刪舊的備份（就算已經超過保留天數）`)
  assert.ok(!existsSync(old+'.json'))
  assert.ok(!readdirSync(dir).some(f=>f.endsWith('.json')),`${name}：不能留下記錄檔`)
}
{ // 參數與目錄的問題
  const dir=newDir()
  for(const [name,args,err] of [
    ['沒給 --dir',['--engine',engine],/--dir/],
    ['目錄不存在',['--dir',join(dir,'沒有這個'),'--engine',engine],/不存在/],
    ['--keep-days 不是正整數',[...base(dir),'--keep-days','0'],/正整數/],
    ['--keep-days 不是數字',[...base(dir),'--keep-days','abc'],/正整數/],
    ['不認得的參數',[...base(dir),'--force'],/不認得/],
    ['--require-mount 但不是掛載點',[...base(dir),'--require-mount'],/不是掛載點/],
  ]){
    const r=backup(args);assert.notEqual(r.status,0,`${name}：要以非 0 結束`);assert.match(r.err,err,`${name}：${r.err}`);assert.deepEqual(dumps(dir),[],`${name}：不能留下備份`)
  }
}
// 四、備份目錄和 PostgreSQL 資料在同一個檔案系統：拒絕
{
  const dir=newDir();const data=join(work,'pgdata');mkdirSync(data) // 和備份目錄同一個檔案系統
  const same=backup(base(dir),{FAKE_DATA_PATH:data})
  assert.notEqual(same.status,0,'同一個檔案系統：要拒絕');assert.match(same.err,/同一個檔案系統/);assert.match(same.err,/--allow-same-disk/,'要說明怎麼明寫放行')
  assert.deepEqual(dumps(dir),[],'拒絕時不能留下備份')
  const allowed=backup([...base(dir),'--allow-same-disk'],{FAKE_DATA_PATH:data});assert.equal(allowed.status,0,allowed.err)
  const other=newDir();const different=backup(base(other),{FAKE_DATA_PATH:'/proc'}) // /proc 是另一個檔案系統
  assert.equal(different.status,0,different.err)
  // 也可以用 --data-path 直接指定，不問容器
  const viaFlag=newDir()
  assert.notEqual(backup([...base(viaFlag),'--data-path',data],{FAKE_DATA_PATH:'/proc'}).status,0,'--data-path 指到同一個檔案系統：要拒絕')
  assert.equal(backup([...base(newDir()),'--data-path','/proc'],{FAKE_DATA_PATH:data}).status,0,'--data-path 優先於容器查到的路徑')
  // 找不到資料目錄、讀不到：無法確認就拒絕，不當成安全
  const none=newDir()
  for(const [name,env,args] of [['容器沒有掛資料目錄',{FAKE_DATA_PATH:''},[]],['資料目錄讀不到',{FAKE_DATA_PATH:join(work,'不存在')},[]]]){
    const r=backup([...base(none),...args],env);assert.notEqual(r.status,0,`${name}：無法確認要拒絕`);assert.match(r.err,/--data-path|--allow-same-disk/);assert.deepEqual(dumps(none),[])
  }
}
console.log('backup check ok')
