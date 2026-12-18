// 對跑在本機的 Guildhall 伺服器，用 devidp（假登入服務）以固定帳號登入。
// 兩種用法：
//   一、被別的腳本 import：`const s = new Session(base); await s.login('alice'); await s.fetch('/api/me')`，
//       會自己管 cookie、替改狀態的請求補上正確的 Origin。tools/checks/server.mjs 用它。
//   二、直接執行，存成 Playwright 的登入狀態檔（檔案權限 600，放在不進版控的 .local/）：
//       node deploy/dev/login.mjs http://localhost:8080 alice .local/e2e/alice.json
//       網址的主機名稱要和設定檔的 public_url 相同（localhost，不要換成 127.0.0.1），cookie 才對得上。
//       前端 e2e 怎麼用這些檔案（E2E_STATE_DIR 指向存放的資料夾）只看 web/e2e/README.md。
// 只能對 devidp 用：它靠 authorize 的 login_hint 直接選帳號；Casdoor 沒有這個參數，請用 smoke.sh。
import {writeFileSync,mkdirSync} from 'node:fs'
import {dirname} from 'node:path'
import {fileURLToPath} from 'node:url'

export class Session {
  constructor(base) { this.base = base.replace(/\/$/, ''); this.cookies = new Map() }

  #store(res) {
    for (const line of res.headers.getSetCookie()) {
      const [pair, ...attrs] = line.split(';').map(s => s.trim())
      const eq = pair.indexOf('=')
      const name = pair.slice(0, eq), value = pair.slice(eq + 1)
      const gone = value === '' || attrs.some(a => /^max-age=0$/i.test(a) || (/^expires=/i.test(a) && Date.parse(a.slice(8)) < Date.now()))
      if (gone) this.cookies.delete(name)
      else this.cookies.set(name, {value, attrs})
    }
  }

  // 與 fetch 相同，但不自動跟轉址、帶著這個 session 的 cookie；改狀態的請求預設帶本站的 Origin。
  async fetch(pathOrUrl, init = {}) {
    const url = pathOrUrl.startsWith('http') ? pathOrUrl : this.base + pathOrUrl
    const headers = new Headers(init.headers)
    const method = (init.method ?? 'GET').toUpperCase()
    if (this.cookies.size) headers.set('Cookie', [...this.cookies].map(([k, c]) => `${k}=${c.value}`).join('; '))
    if (!['GET', 'HEAD', 'OPTIONS'].includes(method) && !headers.has('Origin')) headers.set('Origin', this.base)
    const res = await fetch(url, {...init, method, headers, redirect: 'manual'})
    this.#store(res)
    return res
  }

  // 從應用程式開始登入，在 devidp 以 login_hint 選帳號，再回到應用程式；回傳 /auth/callback 的回應。
  async login(user, next = '/search') {
    const start = await this.fetch('/auth/login?next=' + encodeURIComponent(next))
    if (start.status !== 302) throw new Error(`/auth/login 應導向登入服務，實際 ${start.status}`)
    const authorize = new URL(start.headers.get('location'))
    authorize.searchParams.set('login_hint', user)
    const idp = await fetch(authorize, {redirect: 'manual'})
    if (idp.status !== 302) throw new Error(`devidp 登入 ${user} 失敗：${idp.status} ${await idp.text()}`)
    const back = new URL(idp.headers.get('location'))
    const done = await this.fetch(back.pathname + back.search)
    if (done.status !== 302) throw new Error(`/auth/callback 應為 302，實際 ${done.status}：${await done.text()}`)
    return done
  }

  // Playwright 的 storageState 格式。
  storageState() {
    const host = new URL(this.base).hostname
    return {
      cookies: [...this.cookies].map(([name, c]) => ({
        name, value: c.value, domain: host, path: '/', expires: -1,
        httpOnly: c.attrs.some(a => /^httponly$/i.test(a)),
        secure: c.attrs.some(a => /^secure$/i.test(a)),
        sameSite: 'Lax',
      })),
      origins: [],
    }
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const [base, user, out] = process.argv.slice(2)
  if (!base || !user || !out) {
    console.error('用法：node deploy/dev/login.mjs <伺服器網址> <帳號> <輸出檔>')
    process.exit(2)
  }
  const s = new Session(base)
  await s.login(user)
  mkdirSync(dirname(out), {recursive: true})
  writeFileSync(out, JSON.stringify(s.storageState(), null, 2), {mode: 0o600})
  console.log(`已存 ${user} 的登入狀態到 ${out}（網址 ${base}）`)
}
