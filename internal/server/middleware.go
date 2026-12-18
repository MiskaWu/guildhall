package server

import (
	"log/slog"
	"net/http"
	"path"
	"runtime/debug"
	"strings"
	"time"

	"guildhall/internal/server/problem"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status, r.wrote = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.status, r.wrote = http.StatusOK, true
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests 每個請求記一行。只記路徑、不記查詢字串：登入回呼的網址帶著授權碼與 state。
func logRequests(l *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		l.Info("request",
			"method", r.Method, "path", r.URL.Path, "status", rec.status,
			"bytes", rec.bytes, "ms", time.Since(start).Milliseconds())
	})
}

// recoverPanics 把 panic 轉成 500，服務不會跟著掛。
func recoverPanics(l *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			l.Error("panic", "method", r.Method, "path", r.URL.Path, "panic", rec, "stack", string(debug.Stack()))
			problem.Write(w, http.StatusInternalServerError, "")
		}()
		next.ServeHTTP(w, r)
	})
}

// securityHeaders 是全站的安全標頭。
//   - Cross-Origin-Opener-Policy: same-origin：別的網站用 window.open 開我們的網址時，拿不到那個視窗的任何東西，
//     不能靠「視窗讀不讀得到」推出受害者看不看得到某份文件。
//   - frame-ancestors 'none'：不准被嵌進任何框架。前端頁面（staticHandler）與原檔下載（sandbox）會換成各自完整的 CSP。
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// pageCSP 是前端頁面的內容安全政策：只載入本站的腳本、樣式、圖片與連線，不准外掛、不准被嵌、
// 表單只能送回本站。樣式允許行內（元件庫用 style 屬性定位），腳本不允許行內。
const pageCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// apiEdge 是 /api 的入口檢查，在路由之前：
//   - Sec-Fetch-Site: cross-site（別的網站發出的請求，例如 window.open、<img>、fetch）：讀取一律回和「不存在」完全相同的 404，
//     寫入回 403。不看登入、不進路由，所以誰看得到什麼，別的網站一點都問不出來。
//     same-origin、same-site、none（使用者直接輸入網址）與沒帶這個標頭的（非瀏覽器）照舊。
//   - 路徑不乾淨（/api、/api/../x）：ServeMux 會先轉址（307），而轉址的目的地可以拿來探路；直接交給 apiFallback。
func (s *Server) apiEdge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean(r.URL.Path)
		if clean != "/api" && !strings.HasPrefix(clean, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				problem.Write(w, http.StatusNotFound, "")
			default:
				problem.Write(w, http.StatusForbidden, "cross-origin request refused")
			}
			return
		}
		if clean == "/api" || clean != r.URL.Path {
			s.apiFallback.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin 擋下跨站的改狀態請求：非讀取方法的 Origin 必須等於設定的公開網址，缺少也算不符。
// 只靠 SameSite=Lax 不夠，這是第二道。
func sameOrigin(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if origin == "" || r.Header.Get("Origin") != origin {
				problem.Write(w, http.StatusForbidden, "cross-origin request refused")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
