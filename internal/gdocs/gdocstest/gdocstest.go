// Package gdocstest 是測試用的假 Google：真的走 TLS、HTTP 與轉址，只把連線導到本機。
// 回應的樣子照 2026-12-23 實際抓到的：先轉到 googleusercontent.com，內容是帶檔名的附件；不存在的是 404 說明頁。
package gdocstest

import (
	"archive/zip"
	"bytes"
	"context"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// Google 是假的 Google。
type Google struct {
	Transport http.RoundTripper

	mu    sync.Mutex
	pages map[string]page // 網址裡的「格式 文件 ID」
	asked []string
}

type page struct {
	name  string
	raw   []byte
	reply http.HandlerFunc
}

// New 開一個假的 Google，測試結束時關掉。
func New(t testing.TB) *Google {
	t.Helper()
	g := &Google{pages: map[string]page{}}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(g.serve))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "example.com" // httptest 憑證上的名字
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	g.Transport = tr
	return g
}

// Put 放一份文件：format 是 md、txt、xlsx、pptx，或 file（雲端硬碟的檔案）；name 是 Google 給的檔名。
func (g *Google) Put(format, id, name string, raw []byte) {
	g.set(format, id, page{name: name, raw: raw})
}

// Reply 讓一份文件回別的東西。
func (g *Google) Reply(format, id string, h http.HandlerFunc) { g.set(format, id, page{reply: h}) }

func (g *Google) set(format, id string, p page) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pages[format+" "+id] = p
}

// Asked 是到目前為止被要過的「格式 文件 ID」。
func (g *Google) Asked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.asked...)
}

func (g *Google) serve(w http.ResponseWriter, r *http.Request) {
	const content = "doc-00-docs.googleusercontent.com"
	q := r.URL.Query()
	key := ""
	switch parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/"); {
	case r.Host == content:
		key = q.Get("key")
	case r.Host == "drive.usercontent.google.com" && r.URL.Path == "/download":
		key = "file " + q.Get("id")
	case r.Host == "docs.google.com" && len(parts) >= 4 && parts[1] == "d" && parts[3] == "export":
		format := q.Get("format")
		if len(parts) == 5 {
			format = parts[4]
		}
		key = format + " " + parts[2]
	}
	g.mu.Lock()
	p, ok := g.pages[key]
	if r.Host != content {
		g.asked = append(g.asked, key)
	}
	g.mu.Unlock()
	switch {
	case !ok:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
	case p.reply != nil:
		p.reply(w, r)
	case r.Host == "docs.google.com":
		http.Redirect(w, r, "https://"+content+"/export?key="+url.QueryEscape(key), http.StatusTemporaryRedirect)
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
		plain := mime.FormatMediaType("attachment", map[string]string{"filename": "plain" + p.name[strings.LastIndexByte(p.name, '.'):]})
		w.Header().Set("Content-Disposition", plain+"; filename*=UTF-8''"+url.PathEscape(p.name))
		_, _ = w.Write(p.raw)
	}
}

// Login 是要登入才看得到的文件：轉去登入頁。
func Login(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "https://accounts.google.com/v3/signin", http.StatusFound)
}

// Zip 組一個 Office 檔案：parts 是「路徑、內容」一對一對，at 是寫進壓縮檔的時間。
func Zip(t testing.TB, at time.Time, parts ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		w, err := z.CreateHeader(&zip.FileHeader{Name: parts[i], Method: zip.Deflate, Modified: at})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(parts[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
