package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"guildhall/internal/auth"
	"guildhall/internal/gdocs"
	"guildhall/internal/knowledge"
	"guildhall/internal/preview"
	"guildhall/internal/server/problem"
	"guildhall/internal/tracker"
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
	// Op 是知識路由的操作種類（錯誤對照表用它挑狀態碼）；其他路由為空。
	Op op
}

type Server struct {
	cfg     Config
	auth    *auth.Service
	lib     knowledge.Library
	version string
	logger  *slog.Logger
	google  gdocs.Fetcher        // 抓 Google 文件的內容
	tracker tracker.Service      // 工單；沒開時是 nil，見 UseTracker
	daily   tracker.DailyService // 日報，和 tracker 一起有
	origin  string               // 允許的 Origin；設定不合法時為空，改狀態請求一律拒絕
	hsts    bool                 // 公開的 https 網站才送 Strict-Transport-Security
	admins  map[string]bool
	names   map[string]string // 群組 ID → 顯示名稱，來自設定
	mux     *http.ServeMux
	routes  []Route
	// apiFallback 是「/api 底下沒有對應路由」的處理：沒登入 401、登入後 404。
	// 路徑不乾淨（/api、/api/../x）時 ServeMux 會先轉址，所以 apiEdge 直接交給它，不讓轉址洩漏任何事。
	apiFallback http.Handler

	overview tracker.Overview // 團隊總覽；見 UseOverview

	slides *preview.Converter // 把簡報轉成 PDF；設定沒有 slides 這一段時是 nil
}

func New(cfg Config, a *auth.Service, lib knowledge.Library, version string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{cfg: cfg, auth: a, lib: lib, version: version, logger: logger, google: gdocs.NewFetcher(nil), mux: http.NewServeMux(), admins: map[string]bool{}, names: map[string]string{}}
	if cfg.Slides != nil {
		s.slides = preview.New(cfg.Slides.ConverterURL)
	}
	var local bool
	s.origin, local, _ = publicOrigin(cfg.PublicURL)
	s.hsts = strings.HasPrefix(s.origin, "https://") && !local
	for _, g := range cfg.AdminGroups {
		s.admins[g] = true
	}
	for _, g := range cfg.Groups {
		s.names[g.ID] = g.Name
	}
	// 管理者群組寫成內容群組時，那個群組的所有成員都會變成管理者；伺服器分不出來，至少讓維運在紀錄裡看得到。
	logger.Info("管理者群組", "admin_groups", cfg.AdminGroups)
	s.register()
	return s
}

// register 註冊全部的路由，工單的除外（有開才註冊，見 UseTracker）。新增路由只能走 handle，才會進得了路由表。
func (s *Server) register() {
	s.handle("GET /healthz", Public, s.healthz)
	s.handle("GET /api/branding", Public, s.branding)
	if logo := s.cfg.Branding.logo; logo != nil {
		s.handle("GET "+logo.path, Public, logo.serve) // 固定路徑；登入頁也要用，所以不要求登入
	}
	s.handle("GET /api/me", Authenticated, s.me)
	s.registerKnowledge()
	s.registerDiscord()
	// 沒有對應的 /api 路徑回 problem+json 404，不要落到前端頁面。
	s.apiFallback = s.handleOp("/api/", Authenticated, "", notFound)

	s.handle("GET /auth/login", Public, s.auth.Login)
	s.handle("GET /auth/callback", Public, s.auth.Callback)
	s.handle("POST /auth/logout", Public, s.auth.Logout)
	s.handle("/auth/", Public, notFound)

	// 不寫方法：Go 的路由不允許「GET /」和「/api/」並存；方法限制在 staticHandler 裡。
	s.handle("/", Public, staticHandler(s.cfg.WebDir).ServeHTTP)
}

func (s *Server) handle(pattern string, access Access, h http.HandlerFunc) {
	s.handleOp(pattern, access, "", h)
}

func (s *Server) handleOp(pattern string, access Access, o op, h http.HandlerFunc) http.Handler {
	// 順序：先認身分，沒登入的 /api 一律 401、不透露其他事；再查 Origin；最後才進處理函式。
	var handler http.Handler = sameOrigin(s.origin, h)
	if access == Authenticated {
		handler = requireViewer(handler)
	}
	handler = s.auth.Identify(handler)
	s.mux.Handle(pattern, handler)
	s.routes = append(s.routes, Route{Pattern: pattern, Access: access, Op: o})
	return handler
}

// Routes 回傳所有已註冊的路由。
func (s *Server) Routes() []Route { return append([]Route(nil), s.routes...) }

// Handler 是完整的 handler：復原 panic、請求紀錄、安全標頭、/api 的入口檢查，再進路由。
func (s *Server) Handler() http.Handler {
	return recoverPanics(s.logger, logRequests(s.logger, s.securityHeaders(s.apiEdge(s.mux))))
}

// identityRetryAfter 是身分提供者暫時問不到時請對方幾秒後再試。
const identityRetryAfter = 5

// requireViewer 擋下沒登入的請求（401）。帶著工作階段、但這次確認不了身分的（提供者暫時連不上），回 503 請對方稍後再試：
// 工作階段還在，回 401 會把人導去重新登入，提供者恢復前登入也一樣會失敗。
func requireViewer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := auth.ViewerFrom(r.Context()); !ok {
			if auth.Unavailable(r.Context()) {
				w.Header().Set("Retry-After", strconv.Itoa(identityRetryAfter))
				problem.Write(w, http.StatusServiceUnavailable, "busy; try again shortly")
				return
			}
			problem.Write(w, http.StatusUnauthorized, "login required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.version})
}

func (s *Server) branding(w http.ResponseWriter, _ *http.Request) {
	b := s.cfg.Branding
	out := struct {
		Name     string            `json:"name"`
		LogoURL  *string           `json:"logoUrl"` // 本站上的路徑；沒設標誌是 null
		Colors   map[string]string `json:"colors"`
		HomeText string            `json:"homeText"`
	}{Name: b.Name, Colors: b.Colors.present(), HomeText: b.HomeText}
	if b.logo != nil {
		out.LogoURL = &b.logo.path
	}
	writeJSON(w, http.StatusOK, out)
}

// viewerOf 是「這個請求是誰在問」唯一的算法：身分來自工作階段，群組來自登入資訊，
// 是否為管理者由設定的管理者群組決定。所有路由（/api/me、之後的知識路由）都只用它，
// 不各自去讀 context 或比對群組。沒登入回 ok=false。
func (s *Server) viewerOf(r *http.Request) (knowledge.Viewer, bool) {
	v, ok := auth.ViewerFrom(r.Context())
	if !ok {
		return knowledge.Viewer{}, false
	}
	return s.viewer(v), true
}

// viewer 把確認過的登入身分變成領域的觀看者。網頁與機器人（discordPeople）都經過這裡，管理者的判斷只有這一份。
func (s *Server) viewer(v auth.Viewer) knowledge.Viewer {
	out := knowledge.Viewer{Subject: v.Subject, Name: v.Name, Groups: append([]string{}, v.Groups...)}
	for _, g := range v.Groups {
		if s.admins[g] {
			out.Admin = true
			break
		}
	}
	return out
}

// groupJSON 是線上格式的群組：ID 是領域與身分提供者用的值，name 給人看。
type groupJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// group 把群組 ID 配上顯示名稱；設定沒命名的群組，名稱就是 ID。這是群組 ID 變成畫面文字的唯一一處。
func (s *Server) group(id string) groupJSON {
	if name, ok := s.names[id]; ok {
		return groupJSON{id, name}
	}
	return groupJSON{id, id}
}

func (s *Server) groupsJSON(ids []string) []groupJSON {
	out := make([]groupJSON, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.group(id))
	}
	return out
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	v, _ := s.viewerOf(r)
	_, tracker := s.trackerVisitor(v)
	writeJSON(w, http.StatusOK, struct {
		Subject string      `json:"subject"`
		Name    string      `json:"name"`
		Groups  []groupJSON `json:"groups"`
		Admin   bool        `json:"admin"`
		Discord bool        `json:"discord"`
		Tracker bool        `json:"tracker"`
	}{v.Subject, v.Name, s.groupsJSON(v.Groups), v.Admin, s.auth.LinksEnabled(), tracker})
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	problem.Write(w, http.StatusNotFound, "")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
