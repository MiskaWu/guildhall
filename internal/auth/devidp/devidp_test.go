package devidp

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const redirect = "http://localhost:8080/auth/callback"

func start(t *testing.T) *Provider {
	t.Helper()
	p, err := New(DevClientID, DevClientSecret)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(p.Handler())
	t.Cleanup(srv.Close)
	p.URL = srv.URL
	return p
}

func authorizeQuery(verifier string) url.Values {
	sum := sha256.Sum256([]byte(verifier))
	return url.Values{
		"response_type": {"code"}, "client_id": {DevClientID}, "redirect_uri": {redirect}, "scope": {"openid"},
		"state": {"state-1"}, "nonce": {"nonce-1"}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}
}

func noFollow() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func get(t *testing.T, u string) (*http.Response, string) {
	t.Helper()
	resp, err := noFollow().Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func exchange(t *testing.T, p *Provider, form url.Values) (int, map[string]any) {
	t.Helper()
	form.Set("client_id", DevClientID)
	form.Set("client_secret", DevClientSecret)
	resp, err := http.PostForm(p.URL+"/token", form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func claimsOf(t *testing.T, idToken string) map[string]any {
	t.Helper()
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		t.Fatalf("不是 JWT: %q", idToken)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestChooserListsEveryFixedAccount(t *testing.T) {
	p := start(t)
	resp, body := get(t, p.URL+"/authorize?"+authorizeQuery("v").Encode())
	if resp.StatusCode != 200 {
		t.Fatalf("選單頁 %d: %s", resp.StatusCode, body)
	}
	for _, a := range Accounts {
		if !strings.Contains(body, `data-account="`+a.Name+`"`) {
			t.Errorf("選單缺少帳號 %s", a.Name)
		}
	}
	if !strings.Contains(body, "login_hint=alice") {
		t.Error("每個帳號的連結應帶 login_hint")
	}
}

func TestLoginHintCompletesLoginAndRefreshRotates(t *testing.T) {
	p := start(t)
	q := authorizeQuery("verifier-1")
	q.Set("login_hint", "alice")
	resp, _ := get(t, p.URL+"/authorize?"+q.Encode())
	if resp.StatusCode != 302 {
		t.Fatalf("login_hint 應直接導回，實際 %d", resp.StatusCode)
	}
	back, _ := url.Parse(resp.Header.Get("Location"))
	if back.Scheme+"://"+back.Host+back.Path != redirect || back.Query().Get("state") != "state-1" {
		t.Fatalf("導回的網址不對: %s", back)
	}
	code := back.Query().Get("code")
	// PKCE 的 verifier 不對 → 拒絕；對 → 發 token。授權碼只能用一次。
	if status, _ := exchange(t, p, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {"wrong"}}); status != 400 {
		t.Fatalf("verifier 不對應回 400，實際 %d", status)
	}
	q2 := authorizeQuery("verifier-1")
	q2.Set("login_hint", "alice")
	resp, _ = get(t, p.URL+"/authorize?"+q2.Encode())
	back, _ = url.Parse(resp.Header.Get("Location"))
	form := url.Values{"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")}, "redirect_uri": {redirect}, "code_verifier": {"verifier-1"}}
	status, tok := exchange(t, p, form)
	if status != 200 {
		t.Fatalf("換 token 失敗 %d: %v", status, tok)
	}
	c := claimsOf(t, tok["id_token"].(string))
	if c["name"] != "alice" || c["displayName"] != "Alice（企劃）" || c["nonce"] != "nonce-1" || c["iss"] != p.URL || c["aud"] != DevClientID {
		t.Fatalf("ID token 內容不對: %v", c)
	}
	if g, _ := c["groups"].([]any); len(g) != 2 || g[1] != "dev-org/planning" {
		t.Fatalf("群組不對: %v", c["groups"])
	}
	if status, _ := exchange(t, p, form); status != 400 {
		t.Fatalf("授權碼不該能用第二次，實際 %d", status)
	}
	first, _ := tok["refresh_token"].(string)
	if first == "" {
		t.Fatal("應發 refresh token")
	}
	status, next := exchange(t, p, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {first}})
	if status != 200 || next["refresh_token"] == first || next["id_token"] == nil {
		t.Fatalf("refresh 應成功並輪替: %d %v", status, next)
	}
	if status, _ := exchange(t, p, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {first}}); status != 400 {
		t.Fatalf("舊的 refresh token 應失效，實際 %d", status)
	}
	if c := claimsOf(t, next["id_token"].(string)); c["name"] != "alice" {
		t.Fatalf("refresh 後使用者變了: %v", c)
	}
}

func TestAuthorizeRefusesBadRequests(t *testing.T) {
	p := start(t)
	cases := map[string]func(url.Values){
		"沒有 PKCE":          func(q url.Values) { q.Del("code_challenge") },
		"沒有 state":         func(q url.Values) { q.Del("state") },
		"沒有 nonce":         func(q url.Values) { q.Del("nonce") },
		"client id 不對":     func(q url.Values) { q.Set("client_id", "other") },
		"導回非本機網址":          func(q url.Values) { q.Set("redirect_uri", "https://evil.example/auth/callback") },
		"導回網址是 javascript": func(q url.Values) { q.Set("redirect_uri", "javascript:alert(1)") },
		"沒有這個帳號":           func(q url.Values) { q.Set("login_hint", "mallory") },
	}
	for name, mutate := range cases {
		q := authorizeQuery("v")
		q.Set("login_hint", "alice")
		mutate(q)
		if resp, _ := get(t, p.URL+"/authorize?"+q.Encode()); resp.StatusCode != 400 {
			t.Errorf("%s：應回 400，實際 %d（Location=%q）", name, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
}
