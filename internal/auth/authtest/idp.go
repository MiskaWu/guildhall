// Package authtest 提供測試用的假 OIDC 提供者，不連外：
// discovery、JWKS、token 端點都在 httptest 伺服器上。
// 只給測試用，正式程式不要引用。
package authtest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const keyID = "test-key"

// IDP 是假的提供者。欄位可以在測試中改，用來製造各種壞掉的情況。
type IDP struct {
	URL          string // 同時是 issuer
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

	srv      *httptest.Server
	key      *rsa.PrivateKey
	otherKey *rsa.PrivateKey

	mu       sync.Mutex
	codes    map[string]grant
	users    map[string]map[string]any // sub → 目前的 claims（提供者端的使用者資料）
	refresh  map[string]string         // 目前有效的 refresh token → sub；用過就換新，舊的失效（和 Casdoor 相同）
	disabled map[string]bool           // 被停權的 sub：refresh 一律 invalid_grant
	issued   int

	refreshCalls atomic.Int64
}

type grant struct {
	claims    map[string]any
	nonce     string
	challenge string
	redirect  string
}

func New(t testing.TB, clientID, clientSecret string) *IDP {
	t.Helper()
	key, other := testKeys(t)
	i := &IDP{
		ClientID: clientID, ClientSecret: clientSecret, key: key, otherKey: other,
		codes: map[string]grant{}, users: map[string]map[string]any{}, refresh: map[string]string{}, disabled: map[string]bool{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", i.discovery)
	mux.HandleFunc("GET /keys", i.jwks)
	mux.HandleFunc("POST /token", i.token)
	i.srv = httptest.NewServer(mux)
	i.URL = i.srv.URL
	t.Cleanup(i.srv.Close)
	return i
}

func (i *IDP) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"issuer":                                i.URL,
		"authorization_endpoint":                i.URL + "/authorize",
		"token_endpoint":                        i.URL + "/token",
		"jwks_uri":                              i.URL + "/keys",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

func (i *IDP) jwks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": keyID,
		"n": b64(i.key.N.Bytes()),
		"e": b64(big.NewInt(int64(i.key.E)).Bytes()),
	}}})
}

// Approve 假裝使用者在提供者的頁面登入成功：location 是應用程式導向提供者的網址，
// user 是這個使用者要放進 ID token 的 claims（至少要有 sub）。
// 回傳的 query 是提供者導回應用程式 /auth/callback 時會帶的 code 與 state。
func (i *IDP) Approve(t testing.TB, location string, user map[string]any) url.Values {
	t.Helper()
	u, err := url.Parse(location)
	if err != nil || !strings.HasPrefix(location, i.URL+"/authorize") {
		t.Fatalf("導向的不是假提供者的 authorize: %q (%v)", location, err)
	}
	q := u.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != i.ClientID ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" ||
		q.Get("state") == "" || q.Get("nonce") == "" {
		t.Fatalf("authorize 參數不完整（缺 PKCE、state 或 nonce？）: %v", q)
	}
	code := "code-" + q.Get("state")[:8]
	i.mu.Lock()
	if sub, _ := user["sub"].(string); sub != "" {
		i.users[sub] = cloneClaims(user)
	}
	i.codes[code] = grant{claims: user, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")}
	i.mu.Unlock()
	return url.Values{"code": {code}, "state": {q.Get("state")}}
}

func (i *IDP) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != i.ClientID || secret != i.ClientSecret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		i.codeGrant(w, r)
	case "refresh_token":
		i.refreshGrant(w, r)
	default:
		http.Error(w, `{"error":"unsupported_grant_type"}`, http.StatusBadRequest)
	}
}

func (i *IDP) codeGrant(w http.ResponseWriter, r *http.Request) {
	if i.TokenStatus != 0 {
		http.Error(w, `{"error":"server_error"}`, i.TokenStatus)
		return
	}
	i.mu.Lock()
	g, found := i.codes[r.PostForm.Get("code")]
	delete(i.codes, r.PostForm.Get("code")) // 授權碼只能用一次
	i.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !found || r.PostForm.Get("redirect_uri") != g.redirect || b64(sum[:]) != g.challenge {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}
	claims := i.baseClaims(g.claims)
	claims["nonce"] = g.nonce
	if i.Tweak != nil {
		i.Tweak(claims)
	}
	resp := map[string]any{
		"access_token": "access-" + g.nonce[:8], "token_type": "Bearer", "expires_in": 3600,
		"id_token": i.sign(claims),
	}
	if !i.NoRefreshToken {
		sub, _ := g.claims["sub"].(string)
		resp["refresh_token"] = i.newRefreshToken(sub)
	}
	writeJSON(w, resp)
}

func (i *IDP) refreshGrant(w http.ResponseWriter, r *http.Request) {
	i.refreshCalls.Add(1)
	i.mu.Lock()
	sub, found := i.refresh[r.PostForm.Get("refresh_token")]
	delete(i.refresh, r.PostForm.Get("refresh_token")) // 輪替：舊的立刻失效
	disabled := i.disabled[sub]
	current := cloneClaims(i.users[sub])
	i.mu.Unlock()
	if !found || disabled {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}
	claims := i.baseClaims(current) // 提供者端「現在」的使用者資料，不是登入當時的
	if i.Tweak != nil {
		i.Tweak(claims)
	}
	resp := map[string]any{"access_token": "access-refreshed", "token_type": "Bearer", "expires_in": 3600, "refresh_token": i.newRefreshToken(sub)}
	if !i.RefreshOmitsIDToken {
		resp["id_token"] = i.sign(claims)
	}
	writeJSON(w, resp)
}

func (i *IDP) baseClaims(user map[string]any) map[string]any {
	now := time.Now()
	claims := map[string]any{"iss": i.URL, "aud": i.ClientID, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	for k, v := range user {
		claims[k] = v
	}
	return claims
}

func (i *IDP) newRefreshToken(sub string) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.issued++
	t := "refresh-" + strconv.Itoa(i.issued) + "-" + b64([]byte(sub))
	i.refresh[t] = sub
	return t
}

// UpdateUser 改提供者端的使用者資料（例如被移出群組），下一次 refresh 的 ID token 會反映。
func (i *IDP) UpdateUser(sub string, change func(claims map[string]any)) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.users[sub] == nil {
		i.users[sub] = map[string]any{"sub": sub}
	}
	change(i.users[sub])
}

// Disable 把使用者停權：之後的 refresh 一律被拒。
func (i *IDP) Disable(sub string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.disabled[sub] = true
}

// RefreshCalls 是提供者收過的 refresh 請求次數。
func (i *IDP) RefreshCalls() int { return int(i.refreshCalls.Load()) }

func cloneClaims(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (i *IDP) sign(claims map[string]any) string {
	key := i.key
	if i.WrongKey {
		key = i.otherKey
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
	keysOnce         sync.Once
	sharedKey, other *rsa.PrivateKey
	keysErr          error
)

// testKeys 整個測試程序只產生一次金鑰，RSA 2048 產生很慢。
func testKeys(t testing.TB) (*rsa.PrivateKey, *rsa.PrivateKey) {
	t.Helper()
	keysOnce.Do(func() {
		var err1, err2 error
		sharedKey, err1 = rsa.GenerateKey(rand.Reader, 2048)
		other, err2 = rsa.GenerateKey(rand.Reader, 2048)
		keysErr = errors.Join(err1, err2)
	})
	if keysErr != nil {
		t.Fatal(keysErr)
	}
	return sharedKey, other
}

// Close 關掉假提供者，模擬它連不上。
func (i *IDP) Close() { i.srv.Close() }
