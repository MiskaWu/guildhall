package server

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"guildhall/internal/auth"
)

// Access 宣告一條路由要不要登入。每條路由註冊時都必須明寫。
type Access int

const (
	Public        Access = iota // 不用登入
	Authenticated               // 沒登入回 401
)

// Route 是已註冊路由的紀錄，給測試逐一檢查用。
type Route struct {
	Pattern string
	Access  Access
}

type Server struct {
	cfg     Config
	auth    *auth.Service
	version string
	logger  *slog.Logger
	mux     *http.ServeMux
	routes  []Route
}

func New(cfg Config, a *auth.Service, version string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{cfg: cfg, auth: a, version: version, logger: logger, mux: http.NewServeMux()}
	s.register()
	return s
}

// register 是全部路由唯一的註冊處。新增路由只能走 handle，才會進得了路由表。
func (s *Server) register() {
	s.handle("GET /healthz", Public, s.healthz)
	s.handle("GET /api/branding", Public, s.branding)
	s.handle("GET /api/me", Authenticated, s.me)
	// Knowledge 的 API 之後掛在 /api/ 底下；沒有對應的路徑回 JSON 404，不要落到前端頁面。
	s.handle("/api/", Authenticated, notFoundJSON)

	s.handle("GET /auth/login", Public, s.auth.Login)
	s.handle("GET /auth/callback", Public, s.auth.Callback)
	s.handle("POST /auth/logout", Public, s.auth.Logout)
	s.handle("/auth/", Public, notFoundJSON)

	// 不寫方法：Go 的路由不允許「GET /」和「/api/」並存；方法限制在 staticHandler 裡。
	s.handle("/", Public, staticHandler(s.cfg.WebDir).ServeHTTP)
}

func (s *Server) handle(pattern string, access Access, h http.HandlerFunc) {
	var handler http.Handler = h
	if access == Authenticated {
		handler = requireViewer(handler)
	}
	s.mux.Handle(pattern, s.auth.Identify(handler))
	s.routes = append(s.routes, Route{Pattern: pattern, Access: access})
}

// Routes 回傳所有已註冊的路由。
func (s *Server) Routes() []Route { return append([]Route(nil), s.routes...) }

// Handler 是完整的 handler：復原 panic、請求紀錄、再進路由。
func (s *Server) Handler() http.Handler {
	return recoverPanics(s.logger, logRequests(s.logger, securityHeaders(s.mux)))
}

func requireViewer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := auth.ViewerFrom(r.Context()); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.version})
}

func (s *Server) branding(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.Branding)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	v, _ := auth.ViewerFrom(r.Context())
	writeJSON(w, http.StatusOK, v)
}

func notFoundJSON(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
