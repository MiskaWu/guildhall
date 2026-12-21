// Package devidp 是只給開發與測試用的假 OIDC 提供者：discovery、JWKS、authorize、token（含 refresh 輪替）。
// 它不驗任何密碼、金鑰每次啟動重新產生，絕對不能放在正式環境；
// 正式的 cmd/server 不得連結它（cmd/server 的測試會檢查依賴樹）。
// 單元測試經 internal/auth/authtest 使用它，本機與端對端測試經 cmd/devidp 以獨立行程使用它。
package devidp

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const keyID = "dev-key"

// Provider 是假的提供者。欄位可以在測試中改，用來製造各種壞掉的情況。
type Provider struct {
	URL          string // 同時是 issuer；handler 收到請求時才讀，所以可以在伺服器啟動後再設
	ClientID     string
	ClientSecret string

	// Tweak 在簽發 ID token 前最後一次修改 claims（例如改 nonce、exp）。
	Tweak func(claims map[string]any)
	// WrongKey 為真時用另一把金鑰簽章，驗證簽章檢查。
	WrongKey bool
	// TokenStatus 非 0 時，授權碼換 token 直接回這個狀態碼。
	TokenStatus int
	// NoRefreshToken 為真時，授權碼換 token 不發 refresh token。
	NoRefreshToken bool
	// RefreshOmitsIDToken 為真時，refresh 的回應不帶 id_token。
	RefreshOmitsIDToken bool

	key      *rsa.PrivateKey
	otherKey *rsa.PrivateKey
	otherMu  sync.Once

	mu       sync.Mutex
	codes    map[string]grant
	users    map[string]map[string]any // sub → 目前的 claims（提供者端的使用者資料）
	refresh  map[string]string         // 目前有效的 refresh token → sub；用過就換新，舊的失效（和 Casdoor 相同）
	disabled map[string]bool           // 被停權的 sub：refresh 一律 invalid_grant
	deleted  map[string]bool           // 帳號被刪除的 sub：refresh 照 Casdoor 的寫法回 HTTP 200 加 {"status":"error",…}，沒有 access_token
	issued   int

	refreshCalls atomic.Int64

	// KeysStatus 非 0 時，JWKS 端點直接回這個狀態碼：簽章金鑰抓不到（客戶端有快取時，只有遇到不認得的簽章才會去抓）。
	KeysStatus atomic.Int64

	// PlainTextTokenErrors 為真時，token 端點的錯誤回應本文照樣是 JSON，但 Content-Type 是 text/plain：
	// 有的提供者與閘道這樣回，客戶端函式庫讀不到錯誤碼，只剩狀態碼可以判斷。
	PlainTextTokenErrors atomic.Bool

	failRefreshes atomic.Int64 // 接下來還要失敗的 refresh 請求數
	failStatus    atomic.Int64
}

type grant struct {
	claims    map[string]any
	nonce     string
	challenge string
	redirect  string
}

// New 建立提供者。URL 要在使用前由呼叫端設定。
func New(clientID, clientSecret string) (*Provider, error) {
	key, err := sharedKey()
	if err != nil {
		return nil, err
	}
	return &Provider{
		ClientID: clientID, ClientSecret: clientSecret, key: key,
		codes: map[string]grant{}, users: map[string]map[string]any{}, refresh: map[string]string{}, disabled: map[string]bool{}, deleted: map[string]bool{},
	}, nil
}

// Handler 提供 discovery、JWKS、authorize 與 token 四個端點。
func (p *Provider) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /keys", p.jwks)
	mux.HandleFunc("GET /authorize", p.authorize)
	mux.HandleFunc("POST /token", p.token)
	return mux
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"issuer":                                p.URL,
		"authorization_endpoint":                p.URL + "/authorize",
		"token_endpoint":                        p.URL + "/token",
		"jwks_uri":                              p.URL + "/keys",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

func (p *Provider) jwks(w http.ResponseWriter, _ *http.Request) {
	if st := p.KeysStatus.Load(); st != 0 {
		http.Error(w, "keys unavailable", int(st))
		return
	}
	writeJSON(w, map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": keyID,
		"n": b64(p.key.N.Bytes()),
		"e": b64(big.NewInt(int64(p.key.E)).Bytes()),
	}}})
}

// checkAuthorize 檢查應用程式導來的 authorize 參數：少了 PKCE、state 或 nonce 的請求一律拒絕。
func (p *Provider) checkAuthorize(q url.Values) error {
	if q.Get("response_type") != "code" || q.Get("client_id") != p.ClientID ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" ||
		q.Get("state") == "" || q.Get("nonce") == "" {
		return fmt.Errorf("authorize 參數不完整（缺 PKCE、state 或 nonce？）: %v", q)
	}
	return nil
}

// Approve 假裝使用者在提供者的頁面登入成功：location 是應用程式導向提供者的網址，
// user 是這個使用者要放進 ID token 的 claims（至少要有 sub）。
// 回傳的 query 是提供者導回應用程式 /auth/callback 時會帶的 code 與 state。
func (p *Provider) Approve(location string, user map[string]any) (url.Values, error) {
	u, err := url.Parse(location)
	if err != nil || !strings.HasPrefix(location, p.URL+"/authorize") {
		return nil, fmt.Errorf("導向的不是假提供者的 authorize: %q (%v)", location, err)
	}
	q := u.Query()
	if err := p.checkAuthorize(q); err != nil {
		return nil, err
	}
	code := p.issueCode(q, user)
	return url.Values{"code": {code}, "state": {q.Get("state")}}, nil
}

func (p *Provider) issueCode(q url.Values, user map[string]any) string {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	code := "code-" + hex.EncodeToString(raw[:])
	p.mu.Lock()
	defer p.mu.Unlock()
	if sub, _ := user["sub"].(string); sub != "" {
		p.users[sub] = cloneClaims(user)
	}
	p.codes[code] = grant{claims: user, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")}
	return code
}

// authorize 是瀏覽器走的路：帶 login_hint=<帳號> 就直接當作那個人登入並導回；沒帶就列出固定帳號讓人點。
// 只接受導回本機網址（localhost、127.0.0.1、::1），免得授權碼被送到別處。
func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if err := p.checkAuthorize(q); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || (redirect.Scheme != "http" && redirect.Scheme != "https") || !isLoopbackHost(redirect.Hostname()) {
		http.Error(w, "redirect_uri 只能是本機網址", http.StatusBadRequest)
		return
	}
	if hint := q.Get("login_hint"); hint != "" {
		acct, ok := AccountByName(hint)
		if !ok {
			http.Error(w, "沒有這個帳號: "+hint, http.StatusBadRequest)
			return
		}
		code := p.issueCode(q, acct.Claims())
		back := redirect.Query()
		back.Set("code", code)
		back.Set("state", q.Get("state"))
		redirect.RawQuery = back.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
		return
	}
	type choice struct {
		Account
		Href string
	}
	var choices []choice
	for _, a := range Accounts {
		next := cloneValues(q)
		next.Set("login_hint", a.Name)
		choices = append(choices, choice{a, "/authorize?" + next.Encode()})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = chooser.Execute(w, choices)
}

var chooser = template.Must(template.New("chooser").Parse(`<!doctype html>
<html lang="zh-Hant"><meta charset="utf-8"><title>開發用登入</title>
<h1>開發用登入</h1>
<p>這是只在本機與測試使用的假登入服務，不驗密碼。點一個帳號就以他的身分登入。</p>
<ul>{{range .}}<li><a href="{{.Href}}" data-account="{{.Name}}">{{.DisplayName}}（{{.Name}}）</a></li>{{end}}</ul>
</html>`))

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != p.ClientID || secret != p.ClientSecret {
		p.tokenError(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		p.codeGrant(w, r)
	case "refresh_token":
		p.refreshGrant(w, r)
	default:
		p.tokenError(w, http.StatusBadRequest, "unsupported_grant_type")
	}
}

func (p *Provider) codeGrant(w http.ResponseWriter, r *http.Request) {
	if p.TokenStatus != 0 {
		p.tokenError(w, p.TokenStatus, "server_error")
		return
	}
	p.mu.Lock()
	g, found := p.codes[r.PostForm.Get("code")]
	delete(p.codes, r.PostForm.Get("code")) // 授權碼只能用一次
	p.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !found || r.PostForm.Get("redirect_uri") != g.redirect || b64(sum[:]) != g.challenge {
		p.tokenError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	claims := p.baseClaims(g.claims)
	claims["nonce"] = g.nonce
	if p.Tweak != nil {
		p.Tweak(claims)
	}
	resp := map[string]any{
		"access_token": "access-" + g.nonce[:min(8, len(g.nonce))], "token_type": "Bearer", "expires_in": 3600,
		"id_token": p.sign(claims),
	}
	if !p.NoRefreshToken {
		sub, _ := g.claims["sub"].(string)
		resp["refresh_token"] = p.newRefreshToken(sub)
	}
	writeJSON(w, resp)
}

func (p *Provider) refreshGrant(w http.ResponseWriter, r *http.Request) {
	p.refreshCalls.Add(1)
	for { // 失敗的請求不動任何 refresh token：提供者暫時故障，恢復後同一顆 token 仍然有效
		n := p.failRefreshes.Load()
		if n <= 0 {
			break
		}
		if p.failRefreshes.CompareAndSwap(n, n-1) {
			p.tokenError(w, int(p.failStatus.Load()), "server_error")
			return
		}
	}
	p.mu.Lock()
	sub, found := p.refresh[r.PostForm.Get("refresh_token")]
	delete(p.refresh, r.PostForm.Get("refresh_token")) // 輪替：舊的立刻失效
	disabled, deleted := p.disabled[sub], p.deleted[sub]
	current := cloneClaims(p.users[sub])
	p.mu.Unlock()
	if found && deleted {
		// Casdoor 2.404.0 實測：帳號刪除後 refresh 回 HTTP 200，本文是這樣的 JSON，沒有 access_token，也沒有 error 欄位。
		name, _ := current["name"].(string)
		writeJSON(w, map[string]any{"status": "error", "msg": "The user: dev-org/" + name + " doesn't exist", "data": nil, "data2": nil})
		return
	}
	if !found || disabled {
		p.tokenError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	claims := p.baseClaims(current) // 提供者端「現在」的使用者資料，不是登入當時的
	if p.Tweak != nil {
		p.Tweak(claims)
	}
	resp := map[string]any{"access_token": "access-refreshed", "token_type": "Bearer", "expires_in": 3600, "refresh_token": p.newRefreshToken(sub)}
	if !p.RefreshOmitsIDToken {
		resp["id_token"] = p.sign(claims)
	}
	writeJSON(w, resp)
}

func (p *Provider) baseClaims(user map[string]any) map[string]any {
	now := time.Now()
	claims := map[string]any{"iss": p.URL, "aud": p.ClientID, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	for k, v := range user {
		claims[k] = v
	}
	return claims
}

func (p *Provider) newRefreshToken(sub string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.issued++
	t := "refresh-" + strconv.Itoa(p.issued) + "-" + b64([]byte(sub))
	p.refresh[t] = sub
	return t
}

// UpdateUser 改提供者端的使用者資料（例如被移出群組），下一次 refresh 的 ID token 會反映。
func (p *Provider) UpdateUser(sub string, change func(claims map[string]any)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.users[sub] == nil {
		p.users[sub] = map[string]any{"sub": sub}
	}
	change(p.users[sub])
}

// Disable 把使用者停權：之後的 refresh 一律被拒。
func (p *Provider) Disable(sub string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.disabled[sub] = true
}

// Delete 把使用者的帳號刪除：之後的 refresh 照 Casdoor 的寫法回 HTTP 200 加 {"status":"error","msg":"The user: … doesn't exist"}。
func (p *Provider) Delete(sub string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.deleted[sub] = true
}

// FailRefreshes 讓接下來的 n 個 refresh 請求直接回 status（例如 503），不動任何 token；用來模擬提供者暫時故障。
func (p *Provider) FailRefreshes(n, status int) {
	p.failStatus.Store(int64(status))
	p.failRefreshes.Store(int64(n))
}

// RefreshCalls 是提供者收過的 refresh 請求次數。
func (p *Provider) RefreshCalls() int { return int(p.refreshCalls.Load()) }

func cloneClaims(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v))
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

func (p *Provider) sign(claims map[string]any) string {
	key := p.key
	if p.WrongKey {
		p.otherMu.Do(func() { p.otherKey, _ = rsa.GenerateKey(rand.Reader, 2048) })
		key = p.otherKey
	}
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": keyID})
	payload, _ := json.Marshal(claims)
	signing := b64(header) + "." + b64(payload)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return signing + "." + b64(sig)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

var (
	keyOnce sync.Once
	theKey  *rsa.PrivateKey
	keyErr  error
)

// sharedKey 同一個行程只產生一次簽章金鑰，RSA 2048 產生很慢；測試裡每個提供者共用。
func sharedKey() (*rsa.PrivateKey, error) {
	keyOnce.Do(func() { theKey, keyErr = rsa.GenerateKey(rand.Reader, 2048) })
	return theKey, keyErr
}

// tokenError 回 RFC 6749 的錯誤回應：JSON 本文加 application/json。真的提供者都這樣回；
// 用純文字回，客戶端函式庫就讀不到錯誤碼，分不出「明確拒絕」與「提供者壞了」。
func (p *Provider) tokenError(w http.ResponseWriter, status int, code string) {
	if p.PlainTextTokenErrors.Load() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"error":%q}`, code)
}
