package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"guildhall/internal/server/problem"
)

// Config 是 OIDC 登入的設定，對應設定檔的 auth 區塊。
type Config struct {
	Issuer       string        `yaml:"issuer"`
	ClientID     string        `yaml:"client_id"`
	ClientSecret string        `yaml:"client_secret"`
	RedirectURL  string        `yaml:"redirect_url"`
	Scopes       []string      `yaml:"scopes"`
	GroupsClaim  string        `yaml:"groups_claim"`
	NameClaim    string        `yaml:"name_claim"`
	CookieName   string        `yaml:"cookie_name"`
	CookieSecure bool          `yaml:"cookie_secure"`
	SessionTTL   time.Duration `yaml:"session_ttl"`
}

// WithDefaults 補上沒填的欄位。
func (c Config) WithDefaults() Config {
	if len(c.Scopes) == 0 {
		c.Scopes = []string{oidc.ScopeOpenID, "profile", "email"}
	}
	if c.GroupsClaim == "" {
		c.GroupsClaim = "groups"
	}
	if c.NameClaim == "" {
		c.NameClaim = "name"
	}
	if c.CookieName == "" {
		c.CookieName = "guildhall_session"
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 8 * time.Hour
	}
	return c
}

// Validate 檢查必填欄位。
func (c Config) Validate() error {
	for name, v := range map[string]string{
		"auth.issuer":        c.Issuer,
		"auth.client_id":     c.ClientID,
		"auth.client_secret": c.ClientSecret,
		"auth.redirect_url":  c.RedirectURL,
	} {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("設定缺少 %s", name)
		}
	}
	return nil
}

const loginTTL = 10 * time.Minute

// Service 實作授權碼流程加 PKCE，並管理工作階段。
type Service struct {
	cfg    Config
	store  SessionStore
	client *http.Client
	logger *slog.Logger

	pending *pendingStore

	mu       sync.Mutex // 保護下面三個欄位；探索（discovery）失敗時下次登入再試
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// Option 調整 Service。
type Option func(*Service)

// WithHTTPClient 指定連 OIDC 提供者用的 HTTP 客戶端（測試用）。
func WithHTTPClient(c *http.Client) Option { return func(s *Service) { s.client = c } }

// WithLogger 指定紀錄器。
func WithLogger(l *slog.Logger) Option { return func(s *Service) { s.logger = l } }

func New(cfg Config, store SessionStore, opts ...Option) (*Service, error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	s := &Service{cfg: cfg, store: store, logger: slog.Default(), pending: newPendingStore()}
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

// Login 導向提供者的登入頁。
func (s *Service) Login(w http.ResponseWriter, r *http.Request) {
	oc, _, err := s.ready()
	if err != nil {
		s.logger.Error("登入無法開始", "err", err)
		problem.Write(w, http.StatusBadGateway, "login service unavailable")
		return
	}
	state, err1 := randomToken(32)
	nonce, err2 := randomToken(32)
	if err := errors.Join(err1, err2); err != nil {
		problem.Write(w, http.StatusInternalServerError, "")
		return
	}
	verifier := oauth2.GenerateVerifier()
	s.pending.put(state, pendingLogin{
		nonce:    nonce,
		verifier: verifier,
		next:     safeNext(r.URL.Query().Get("next")),
		expires:  time.Now().Add(loginTTL),
	})
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce)}
	// 換身分用：提供者的單一登入還在時，帶 prompt=login 強迫重新輸入帳密。
	switch p := r.URL.Query().Get("prompt"); p {
	case "login", "select_account":
		opts = append(opts, oauth2.SetAuthURLParam("prompt", p))
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.loginCookie(), Value: state, Path: "/auth", MaxAge: int(loginTTL.Seconds()),
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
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
	fail := func(status int, msg string, err error) {
		s.logger.Warn("登入失敗", "reason", msg, "err", err)
		problem.Write(w, status, "login failed; start again from the login page")
	}
	// 登入用的 cookie 一次有效，不論成敗都清掉。
	c, cerr := r.Cookie(s.loginCookie())
	http.SetCookie(w, &http.Cookie{
		Name: s.loginCookie(), Path: "/auth", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})

	q := r.URL.Query()
	state := q.Get("state")
	// state 同時要和瀏覽器的 cookie、伺服器記下的登入紀錄對得上，防登入偽造（login CSRF）。
	if cerr != nil || state == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		fail(http.StatusBadRequest, "state 與 cookie 不符", cerr)
		return
	}
	login, ok := s.pending.take(state)
	if !ok {
		fail(http.StatusBadRequest, "state 不存在或已過期", nil)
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

	ctx := r.Context()
	if s.client != nil {
		ctx = oidc.ClientContext(ctx, s.client)
	}
	tok, err := oc.Exchange(ctx, code, oauth2.VerifierOption(login.verifier))
	if err != nil {
		fail(http.StatusBadGateway, "授權碼換 token 失敗", err)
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
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(login.nonce)) != 1 {
		fail(http.StatusUnauthorized, "nonce 不符", nil)
		return
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		fail(http.StatusBadGateway, "無法解析 claims", err)
		return
	}
	viewer := s.viewerFromClaims(idt.Subject, claims)

	// 換身分：這個瀏覽器原本若有登入，舊的工作階段先作廢再發新的。
	if old, err := r.Cookie(s.cfg.CookieName); err == nil {
		_ = s.store.Delete(r.Context(), old.Value)
	}
	id, err := randomToken(32)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "")
		return
	}
	exp := time.Now().Add(s.cfg.SessionTTL)
	if err := s.store.Create(r.Context(), Session{ID: id, Viewer: viewer, ExpiresAt: exp}); err != nil {
		fail(http.StatusInternalServerError, "無法建立工作階段", err)
		return
	}
	http.SetCookie(w, s.sessionCookie(id, int(s.cfg.SessionTTL.Seconds())))
	http.Redirect(w, r, login.next, http.StatusFound)
}

// Logout 讓目前的工作階段失效並清掉 cookie。沒登入也回 204。
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cfg.CookieName); err == nil {
		if err := s.store.Delete(r.Context(), c.Value); err != nil {
			s.logger.Error("登出時刪除工作階段失敗", "err", err)
		}
	}
	http.SetCookie(w, s.sessionCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

// Identify 若請求帶著有效的工作階段，就把觀看者放進 context。
func (s *Service) Identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(s.cfg.CookieName); err == nil && c.Value != "" {
			sess, ok, err := s.store.Get(r.Context(), c.Value)
			if err != nil {
				s.logger.Error("讀取工作階段失敗", "err", err)
			} else if ok {
				r = r.WithContext(WithViewer(r.Context(), sess.Viewer))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) viewerFromClaims(subject string, claims map[string]any) Viewer {
	name := stringClaim(claims, s.cfg.NameClaim)
	if name == "" {
		name = stringClaim(claims, "preferred_username")
	}
	if name == "" {
		name = subject
	}
	return Viewer{Subject: subject, Name: name, Groups: groupsClaim(claims, s.cfg.GroupsClaim)}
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

// safeNext 只允許站內的相對路徑，避免登入後被導去別的網站。
func safeNext(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n") {
		return "/"
	}
	return p
}

func (s *Service) loginCookie() string { return s.cfg.CookieName + "_login" }

func (s *Service) sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: s.cfg.CookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	}
}

type pendingLogin struct {
	nonce, verifier, next string
	expires               time.Time
}

type pendingStore struct {
	mu sync.Mutex
	m  map[string]pendingLogin
}

func newPendingStore() *pendingStore { return &pendingStore{m: map[string]pendingLogin{}} }

func (p *pendingStore) put(state string, l pendingLogin) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for k, v := range p.m {
		if now.After(v.expires) {
			delete(p.m, k)
		}
	}
	p.m[state] = l
}

// take 取出並刪除；每個 state 只能用一次。
func (p *pendingStore) take(state string) (pendingLogin, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l, ok := p.m[state]
	delete(p.m, state)
	if !ok || time.Now().After(l.expires) {
		return pendingLogin{}, false
	}
	return l, true
}
