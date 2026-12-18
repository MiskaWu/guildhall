package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"guildhall/internal/server/problem"
)

// Service 實作授權碼流程加 PKCE，並管理工作階段。
type Service struct {
	cfg    Config
	store  SessionStore
	client *http.Client
	logger *slog.Logger
	now    func() time.Time
	login  *sealer
	flight flights

	mu       sync.Mutex // 保護下面兩個欄位；探索（discovery）失敗時下次再試
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// Option 調整 Service。
type Option func(*Service)

// WithHTTPClient 指定連 OIDC 提供者用的 HTTP 客戶端（測試用）。
func WithHTTPClient(c *http.Client) Option { return func(s *Service) { s.client = c } }

// WithLogger 指定紀錄器。
func WithLogger(l *slog.Logger) Option { return func(s *Service) { s.logger = l } }

// WithClock 指定時鐘（測試用），工作階段的過期與 claims 重新確認都看它。
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

func New(cfg Config, store SessionStore, opts ...Option) (*Service, error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	sealer, err := newSealer(cfg.LoginStateKey)
	if err != nil {
		return nil, err
	}
	s := &Service{cfg: cfg, store: store, logger: slog.Default(), now: time.Now, login: sealer}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

// ready 第一次用到時才向提供者做探索，提供者暫時連不上不會讓整個服務起不來。
func (s *Service) ready() (*oauth2.Config, *oidc.IDTokenVerifier, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.oauth != nil {
		return s.oauth, s.verifier, nil
	}
	// 提供者會保留這個 context 去抓金鑰，所以不能用單次請求的 context；
	// 每次連線的等待上限由 HTTP 客戶端的逾時負責。
	ctx := oidc.ClientContext(context.Background(), clientOrDefault(s.client))
	p, err := oidc.NewProvider(ctx, s.cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("OIDC 探索失敗: %w", err)
	}
	s.oauth = &oauth2.Config{
		ClientID:     s.cfg.ClientID,
		ClientSecret: s.cfg.ClientSecret,
		RedirectURL:  s.cfg.RedirectURL,
		Endpoint:     p.Endpoint(),
		Scopes:       s.cfg.Scopes,
	}
	s.verifier = p.Verifier(&oidc.Config{ClientID: s.cfg.ClientID})
	return s.oauth, s.verifier, nil
}

func clientOrDefault(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// withClient 讓 oauth2 與 go-oidc 用指定的 HTTP 客戶端連提供者。
func (s *Service) withClient(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, clientOrDefault(s.client))
}

// Login 導向提供者的登入頁。等待完成的登入不存在伺服器上，整份加密放進瀏覽器的 cookie。
func (s *Service) Login(w http.ResponseWriter, r *http.Request) {
	oc, _, err := s.ready()
	if err != nil {
		s.logger.Error("登入無法開始", "err", err)
		problem.Write(w, http.StatusBadGateway, "login service unavailable")
		return
	}
	state, err1 := randomToken(32)
	nonce, err2 := randomToken(32)
	verifier := oauth2.GenerateVerifier()
	sealed, err3 := s.login.seal(loginState{
		State: state, Nonce: nonce, Verifier: verifier,
		Next:    safeNext(r.URL.Query().Get("next")),
		Expires: s.now().Add(loginTTL).Unix(),
	})
	if err := errors.Join(err1, err2, err3); err != nil {
		s.logger.Error("無法產生登入狀態", "err", err)
		problem.Write(w, http.StatusInternalServerError, "")
		return
	}
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce)}
	// 換身分用：提供者的單一登入還在時，帶 prompt=login 強迫重新輸入帳密。
	if r.URL.Query().Get("prompt") == "login" {
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "login"))
	}
	http.SetCookie(w, s.cookie(s.cfg.loginCookieName(), sealed, int(loginTTL.Seconds())))
	http.Redirect(w, r, oc.AuthCodeURL(state, opts...), http.StatusFound)
}

// Callback 處理提供者導回來的授權碼。
func (s *Service) Callback(w http.ResponseWriter, r *http.Request) {
	oc, verifier, err := s.ready()
	if err != nil {
		s.logger.Error("登入無法完成", "err", err)
		problem.Write(w, http.StatusBadGateway, "login service unavailable")
		return
	}
	fail := func(status int, reason string, err error) {
		s.logger.Warn("登入失敗", "reason", reason, "err", err)
		problem.Write(w, status, "login failed; start again from the login page")
	}
	// 登入用的 cookie 一次有效，不論成敗都清掉。
	c, cerr := r.Cookie(s.cfg.loginCookieName())
	http.SetCookie(w, s.cookie(s.cfg.loginCookieName(), "", -1))

	q := r.URL.Query()
	if cerr != nil {
		fail(http.StatusBadRequest, "沒有登入用的 cookie（不是從這個瀏覽器開始的，或已用過）", nil)
		return
	}
	login, ok := s.login.open(c.Value, s.now())
	// state 要和瀏覽器 cookie 裡加密的那份一致，防登入偽造（login CSRF）。
	if !ok || q.Get("state") == "" || subtle.ConstantTimeCompare([]byte(login.State), []byte(q.Get("state"))) != 1 {
		fail(http.StatusBadRequest, "登入用的 cookie 無效、已過期，或 state 不符", nil)
		return
	}
	if e := q.Get("error"); e != "" {
		fail(http.StatusBadRequest, "提供者回報錯誤: "+e, errors.New(q.Get("error_description")))
		return
	}
	code := q.Get("code")
	if code == "" {
		fail(http.StatusBadRequest, "缺少授權碼", nil)
		return
	}

	ctx := s.withClient(r.Context())
	tok, err := oc.Exchange(ctx, code, oauth2.VerifierOption(login.Verifier))
	if err != nil {
		fail(http.StatusBadGateway, "授權碼換 token 失敗", err)
		return
	}
	if tok.RefreshToken == "" {
		// 沒有 refresh token 就無法在群組變動後重新確認身分；寧可不讓登入。
		fail(http.StatusBadGateway, "提供者沒有發 refresh token（scope 要含 offline_access？）", nil)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		fail(http.StatusBadGateway, "回應沒有 id_token", nil)
		return
	}
	idt, err := verifier.Verify(ctx, raw)
	if err != nil {
		fail(http.StatusUnauthorized, "id_token 驗證失敗", err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(login.Nonce)) != 1 {
		fail(http.StatusUnauthorized, "nonce 不符", nil)
		return
	}
	viewer, err := s.viewerFromToken(idt)
	if err != nil {
		fail(http.StatusBadGateway, "無法解析 claims", err)
		return
	}

	// 換身分：這個瀏覽器原本若有登入，舊的工作階段先作廢再發新的。
	if old, err := r.Cookie(s.cfg.sessionCookieName()); err == nil {
		_ = s.store.Delete(r.Context(), old.Value)
	}
	id, err := randomToken(32)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "")
		return
	}
	now := s.now()
	sess := Session{ID: id, Viewer: viewer, ExpiresAt: now.Add(s.cfg.SessionTTL), RefreshToken: tok.RefreshToken, ClaimsAt: now}
	if err := s.store.Create(r.Context(), sess); err != nil {
		fail(http.StatusInternalServerError, "無法建立工作階段", err)
		return
	}
	http.SetCookie(w, s.cookie(s.cfg.sessionCookieName(), id, int(s.cfg.SessionTTL.Seconds())))
	http.Redirect(w, r, login.Next, http.StatusFound)
}

// Logout 讓目前的工作階段失效並清掉 cookie。沒登入也回 204。
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cfg.sessionCookieName()); err == nil {
		if err := s.store.Delete(r.Context(), c.Value); err != nil {
			s.logger.Error("登出時刪除工作階段失敗", "err", err)
		}
	}
	http.SetCookie(w, s.cookie(s.cfg.sessionCookieName(), "", -1))
	w.WriteHeader(http.StatusNoContent)
}

// RevokeSubject 強制某個人登出：刪掉他所有的工作階段，回傳刪了幾個。
func (s *Service) RevokeSubject(ctx context.Context, subject string) (int, error) {
	return s.store.DeleteBySubject(ctx, subject)
}

// Identify 若請求帶著有效的工作階段，就把觀看者放進 context。
// 身分資料超過 ClaimsMaxAge 沒向提供者確認時，先重新取得；失敗就視為沒登入。
func (s *Service) Identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(s.cfg.sessionCookieName()); err == nil && c.Value != "" {
			if sess, ok := s.session(r.Context(), c.Value); ok {
				r = r.WithContext(WithViewer(r.Context(), sess.Viewer))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) session(ctx context.Context, id string) (Session, bool) {
	sess, ok, err := s.store.Get(ctx, id)
	if err != nil {
		s.logger.Error("讀取工作階段失敗", "err", err)
		return Session{}, false
	}
	if !ok {
		return Session{}, false
	}
	now := s.now()
	if !now.Before(sess.ExpiresAt) {
		_ = s.store.Delete(ctx, id)
		return Session{}, false
	}
	if now.Sub(sess.ClaimsAt) < s.cfg.ClaimsMaxAge {
		return sess, true
	}
	return s.flight.do(id, func() (Session, bool) { return s.refresh(ctx, id) })
}

// refresh 用 refresh token 向提供者重新取得身分資料。任何失敗都讓工作階段失效：
// 被停權、被撤銷、提供者連不上時，寧可請使用者重新登入，也不繼續信任過期的群組。
func (s *Service) refresh(ctx context.Context, id string) (Session, bool) {
	// 不跟著觸發的那個請求一起被取消；它斷線不該害同時在等的其他請求失敗。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	fail := func(reason string, err error) (Session, bool) {
		s.logger.Warn("重新確認身分失敗，工作階段作廢", "reason", reason, "err", err)
		_ = s.store.Delete(ctx, id)
		return Session{}, false
	}
	sess, ok, err := s.store.Get(ctx, id)
	if err != nil || !ok {
		return Session{}, false
	}
	if s.now().Sub(sess.ClaimsAt) < s.cfg.ClaimsMaxAge { // 排隊時別人剛做完
		return sess, true
	}
	oc, verifier, err := s.ready()
	if err != nil {
		return fail("無法連上提供者", err)
	}
	tok, err := oc.TokenSource(s.withClient(ctx), &oauth2.Token{RefreshToken: sess.RefreshToken}).Token()
	if err != nil {
		return fail("向提供者 refresh 失敗（被拒絕、停權或連不上）", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return fail("refresh 的回應沒有 id_token", nil)
	}
	idt, err := verifier.Verify(s.withClient(ctx), raw)
	if err != nil {
		return fail("refresh 的 id_token 驗證失敗", err)
	}
	if idt.Subject != sess.Viewer.Subject {
		return fail("refresh 回來的是另一個人", fmt.Errorf("%q → %q", sess.Viewer.Subject, idt.Subject))
	}
	viewer, err := s.viewerFromToken(idt)
	if err != nil {
		return fail("無法解析 claims", err)
	}
	sess.Viewer = viewer
	sess.ClaimsAt = s.now() // 絕對上限 ExpiresAt 不動
	if tok.RefreshToken != "" {
		sess.RefreshToken = tok.RefreshToken // 提供者輪替 refresh token 時，舊的已經作廢
	}
	if ok, err := s.store.Update(ctx, sess); err != nil || !ok {
		return Session{}, false // 處理中被登出或強制登出了
	}
	return sess, true
}

func (s *Service) viewerFromToken(idt *oidc.IDToken) (Viewer, error) {
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return Viewer{}, err
	}
	name := stringClaim(claims, s.cfg.NameClaim)
	if name == "" {
		name = stringClaim(claims, "preferred_username")
	}
	if name == "" {
		name = idt.Subject
	}
	return Viewer{Subject: idt.Subject, Name: name, Groups: groupsClaim(claims, s.cfg.GroupsClaim)}, nil
}

func stringClaim(claims map[string]any, key string) string {
	s, _ := claims[key].(string)
	return s
}

// groupsClaim 接受字串陣列或單一字串；其他型別一律當作沒有群組。
func groupsClaim(claims map[string]any, key string) []string {
	out := []string{}
	switch v := claims[key].(type) {
	case []any:
		for _, e := range v {
			if s, ok := e.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case string:
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// maxNextLen 限制 next 的長度，登入用的 cookie 要放得下。
const maxNextLen = 1024

// safeNext 只放行站內路徑，其餘一律退回 "/"。用允許清單判斷，不靠擋特定字元：
// 瀏覽器處理 Location 時會刪掉 tab、換行，也會把反斜線當成斜線，
// 所以 "/\t/evil.example" 在瀏覽器眼中是 "//evil.example"（跨站）。
func safeNext(p string) string {
	if p == "" || len(p) > maxNextLen || p[0] != '/' {
		return "/"
	}
	if hasUnsafeByte(p) {
		return "/"
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	// 解碼後的路徑也要檢查：%09、%5c、%2f 解碼後同樣會變成上述的跨站寫法。
	if !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || hasUnsafeByte(u.Path) {
		return "/"
	}
	return p
}

// hasUnsafeByte 為真表示含有控制字元（小於 0x20 或 0x7f）或反斜線。
func hasUnsafeByte(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c == 0x7f || c == '\\' {
			return true
		}
	}
	return false
}

// cookie 的 Path 一律是 /：__Host- 前綴要求如此，登入用的 cookie 用完即清，不差這一點。
func (s *Service) cookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.cfg.Secure, SameSite: http.SameSiteLaxMode,
	}
}
