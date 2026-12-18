package server

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

// staticHandler 服務前端建置結果。找不到的路徑回 index.html（單頁路由），/assets/ 底下缺檔回 404。
func staticHandler(dir string) http.Handler {
	fsys := os.DirFS(dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Security-Policy", pageCSP)
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if info, err := fs.Stat(fsys, name); err == nil && info.Mode().IsRegular() {
			if strings.HasPrefix(name, "assets/") {
				// Vite 的檔名帶內容雜湊，可以長期快取。
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			http.ServeFileFS(w, r, fsys, name)
			return
		}
		// 只有 /assets/ 底下是建置出來的資源：缺檔回 404，免得瀏覽器把網頁當成腳本載入。
		// 其餘路徑都是前端的頁面路由（含 /docs/spec.v2 這種看起來像檔名的），一律給 index.html。
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		if _, err := fs.Stat(fsys, "index.html"); err != nil {
			http.Error(w, "前端尚未建置（找不到 index.html）", http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, fsys, "index.html")
	})
}
