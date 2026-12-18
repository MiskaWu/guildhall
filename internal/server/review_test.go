package server

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"guildhall/internal/auth"
)

// ---- 1. 品牌標誌 ----

var (
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 32)...)
	jpgBytes  = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0}, 32)...)
	webpBytes = append(append([]byte("RIFF\x24\x00\x00\x00WEBP"), "VP8 "...), bytes.Repeat([]byte{0}, 32)...)
	svgBytes  = []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><script>alert(1)</script></svg>`)
)

func logoYAML(t *testing.T, name string, body []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return localYAML("http://localhost:8080") + "branding: {logo_file: " + p + "}\n"
}

// 標誌：設了 logo_file，伺服器在固定路徑送出它，/api/branding 的 logoUrl 就是那個路徑；沒設是 null。
// 送出時依副檔名給 Content-Type、加 nosniff；svg 另加 sandbox（直接開網址時 svg 會執行腳本）。
func TestLogoFileIsServedFromAFixedPath(t *testing.T) {
	for _, tc := range []struct {
		file string
		body []byte
		ct   string
		svg  bool
	}{
		{"brand.png", pngBytes, "image/png", false},
		{"brand.JPG", jpgBytes, "image/jpeg", false},
		{"brand.webp", webpBytes, "image/webp", false},
		{"brand.svg", svgBytes, "image/svg+xml", true},
	} {
		t.Run(tc.file, func(t *testing.T) {
			cfg, err := ParseConfig([]byte(logoYAML(t, tc.file, tc.body)))
			if err != nil {
				t.Fatal(err)
			}
			f := newFixtureWith(t, func(c *Config) { c.Branding.logo = cfg.Branding.logo })
			var b struct{ LogoURL *string }
			_, body := f.get(t, anon(), "GET", "/api/branding")
			decode(t, body, &b)
			if b.LogoURL == nil || !regexp.MustCompile(`^/[^/\\]`).MatchString(*b.LogoURL) {
				t.Fatalf("logoUrl 應是本站路徑（契約的 pattern），實際 %v", b.LogoURL)
			}
			resp, got := f.get(t, anon(), "GET", *b.LogoURL) // 沒登入也要拿得到：登入頁要用
			if resp.StatusCode != 200 || got != string(tc.body) {
				t.Fatalf("標誌應原樣送出：%d，%d 位元組", resp.StatusCode, len(got))
			}
			if resp.Header.Get("Content-Type") != tc.ct || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("標頭不對: %v", resp.Header)
			}
			csp := resp.Header.Get("Content-Security-Policy")
			if tc.svg != (csp == "sandbox") {
				t.Errorf("svg 才加 sandbox：svg=%v，CSP=%q", tc.svg, csp)
			}
			if r, _ := f.get(t, anon(), "POST", *b.LogoURL); r.StatusCode == 200 {
				t.Errorf("標誌路徑不該接受 POST")
			}
		})
	}
	// 沒設標誌：logoUrl 是 null，固定路徑底下沒有東西（落到前端頁面的 404 規則，不是圖）。
	f := newFixture(t)
	_, body := f.get(t, anon(), "GET", "/api/branding")
	if !strings.Contains(body, `"logoUrl":null`) {
		t.Errorf("沒設標誌應是 null: %s", body)
	}
	if r, _ := f.get(t, anon(), "GET", "/branding/logo.png"); r.Header.Get("Content-Type") == "image/png" {
		t.Errorf("沒設標誌卻送出了圖")
	}
}

// 標誌的設定錯誤要拒絕啟動，每一種各一個反例；對照組（合法的 png）先確認會過。
func TestLogoFileRejectsBadSettings(t *testing.T) {
	if _, err := ParseConfig([]byte(logoYAML(t, "ok.png", pngBytes))); err != nil {
		t.Fatalf("對照組應通過: %v", err)
	}
	dir := t.TempDir()
	tooBig := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, maxLogoBytes)...)
	for name, tc := range map[string]struct {
		yaml, want string
	}{
		"副檔名不在清單（gif）":  {logoYAML(t, "a.gif", pngBytes), "只收 png"},
		"沒有副檔名":         {logoYAML(t, "logo", pngBytes), "只收 png"},
		"檔案不存在":         {localYAML("http://localhost:8080") + "branding: {logo_file: " + filepath.Join(dir, "none.png") + "}\n", "no such file"},
		"目錄":            {localYAML("http://localhost:8080") + "branding: {logo_file: " + dir + "/x.png}\n", "no such file"},
		"內容不是 png":      {logoYAML(t, "a.png", []byte("<html>not an image</html>")), "格式"},
		"png 其實是 jpg":   {logoYAML(t, "a.png", jpgBytes), "格式"},
		"jpg 其實是 png":   {logoYAML(t, "a.jpg", pngBytes), "格式"},
		"webp 其實是文字":    {logoYAML(t, "a.webp", []byte("RIFF....WAVEfmt ")), "格式"},
		"svg 其實是 HTML":  {logoYAML(t, "a.svg", []byte("<!DOCTYPE html><html><body><svg></svg></body></html>")), "格式"},
		"svg 沒有 svg 標籤": {logoYAML(t, "a.svg", []byte("hello")), "格式"},
		"太大":            {logoYAML(t, "a.png", tooBig), "超過"},
		// 舊設定：直接拒絕，並指出改用 logo_file（連空字串也算，免得舊檔默默沿用）。
		"舊的 logo_url（外部網址）": {localYAML("http://localhost:8080") + "branding: {logo_url: 'https://cdn.example/logo.png'}\n", "logo_file"},
		"舊的 logo_url（本站路徑）": {localYAML("http://localhost:8080") + "branding: {logo_url: /logo.svg}\n", "logo_file"},
		"舊的 logo_url（空字串）":  {localYAML("http://localhost:8080") + "branding: {logo_url: ''}\n", "logo_file"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseConfig([]byte(tc.yaml))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("應拒絕並提到 %q，實際 %v", tc.want, err)
			}
		})
	}
}

// ---- 2. 資料庫連不上不能卡住 ----

// 只 accept、從不回應的 TCP 伺服器：連得上但永遠等不到資料庫的回答，正是原本卡住的情況。
func silentListener(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var conns []net.Conn
	done := make(chan struct{})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				close(done)
				return
			}
			conns = append(conns, c)
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		<-done
		for _, c := range conns {
			c.Close()
		}
	})
	return ln.Addr().String()
}

func TestDatabaseConnectGivesUpAndSaysSo(t *testing.T) {
	addr := silentListener(t)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	cfg := Config{Storage: StoragePostgres, Auth: auth.Config{SessionKey: testSessionKey}, Database: Database{
		URL: "postgres://guild:s3cret-pw@" + addr + "/db?sslmode=disable", ConnectTimeout: 400 * time.Millisecond}}
	type result struct {
		err error
		dur time.Duration
	}
	out := make(chan result, 1)
	go func() {
		start := time.Now()
		_, err := OpenStorage(context.Background(), cfg, logger)
		out <- result{err, time.Since(start)}
	}()
	select {
	case r := <-out:
		if r.err == nil {
			t.Fatal("對方不回應，應該失敗")
		}
		if r.dur > 5*time.Second {
			t.Errorf("上限 400ms，卻等了 %v", r.dur)
		}
		if !strings.Contains(r.err.Error(), "連不上") || !strings.Contains(r.err.Error(), addr) {
			t.Errorf("錯誤要說明是連不上，並指出主機: %v", r.err)
		}
		if strings.Contains(r.err.Error(), "s3cret-pw") || strings.Contains(logs.String(), "s3cret-pw") {
			t.Errorf("密碼不能出現在錯誤或紀錄裡:\n%v\n%s", r.err, logs.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("OpenStorage 卡住了：沒有在上限內結束")
	}
	// 連線之前就寫了一行紀錄，說正在連哪一台；不含使用者與密碼。
	if !strings.Contains(logs.String(), "連線資料庫") || !strings.Contains(logs.String(), addr) || strings.Contains(logs.String(), "guild:") {
		t.Errorf("連線前的紀錄不對:\n%s", logs.String())
	}
}

func TestDatabaseConnectTimeoutConfig(t *testing.T) {
	useSessionKeyEnv(t)
	base := publicYAML("https://wiki.example") + "auth: {client_secret_env: GUILDHALL_TEST_SECRET_ENV, session_key_env: " + sessionKeyEnv + "}\n"
	t.Setenv("GUILDHALL_TEST_SECRET_ENV", "x-long-random-secret-value")
	c, err := ParseConfig([]byte(strings.Replace(base, "database: {url: 'postgres://u@h/db'}", "database: {url: 'postgres://u@h/db', connect_timeout: 7s}", 1)))
	if err != nil || c.Database.ConnectTimeout != 7*time.Second {
		t.Fatalf("connect_timeout 應可設定: %v %v", c.Database.ConnectTimeout, err)
	}
	if c, err = ParseConfig([]byte(base)); err != nil || c.Database.ConnectTimeout != DefaultConnectTimeout {
		t.Fatalf("沒寫的預設值: %v %v", c.Database.ConnectTimeout, err)
	}
	if _, err = ParseConfig([]byte(strings.Replace(base, "url: 'postgres://u@h/db'", "url: 'postgres://u@h/db', connect_timeout: -1s", 1))); err == nil {
		t.Fatal("負的上限應拒絕")
	}
}

// ---- 3. 版本號寫法 ----

// 契約只收 ^[1-9][0-9]*$：其他寫法（前導零、正負號、科學記號、空白、全形、超大數字）一律 404，
// 開文件與下載原檔都一樣；對照組 1 和 2 要成功，確認 404 不是因為別的原因。
func TestVersionParameterOnlyTakesPlainDigits(t *testing.T) {
	f := newFixture(t)
	alice := f.loggedIn(t, aliceClaims)
	for i, body := range []string{"第一版內容", "第二版內容"} {
		fields := validFields("planning")
		if resp, b := f.upload(t, alice, fields, "a.md", body); resp.StatusCode != 201 {
			t.Fatalf("上傳 %d: %d %s", i, resp.StatusCode, b)
		}
	}
	_, body := f.get(t, alice, "GET", "/api/search?q="+"%E7%89%88")
	var r struct{ Results []struct{ Doc string } }
	decode(t, body, &r)
	// 兩次上傳是兩份不同文件（沒指定 doc），用第一份補第二版。
	doc := r.Results[0].Doc
	if resp, b := f.upload(t, alice, append(validFields("planning"), formField{"doc", doc}), "a.md", "補上的新內容"); resp.StatusCode != 201 {
		t.Fatalf("補傳 %d %s", resp.StatusCode, b)
	}
	for _, good := range []string{"1", "2", "10"} {
		want := 200
		if good == "10" {
			want = 404 // 合法寫法但沒有這一版
		}
		for _, suffix := range []string{"", "/raw"} {
			if resp, b := f.get(t, alice, "GET", "/api/docs/"+doc+"/versions/"+good+suffix); resp.StatusCode != want {
				t.Errorf("版本 %s%s 應 %d，實際 %d %.80s", good, suffix, want, resp.StatusCode, b)
			}
		}
	}
	for _, bad := range []string{"01", "001", "+1", "-1", "0", "1e0", "1.0", "0x1", "%201", "1%20", "%091", "１", "٠١", "1_0",
		"99999999999999999999", "9223372036854775808", "9223372036854775807000"} {
		for _, suffix := range []string{"", "/raw"} {
			resp, b := f.get(t, alice, "GET", "/api/docs/"+doc+"/versions/"+bad+suffix)
			if resp.StatusCode != 404 {
				t.Errorf("版本 %q%s 應 404，實際 %d %.80s", bad, suffix, resp.StatusCode, b)
			}
		}
	}
}

// ---- 4. listen 必填、管理者群組寫進紀錄 ----

func TestListenMustBeWrittenOut(t *testing.T) {
	good := "listen: 127.0.0.1:8080\npublic_url: http://localhost:8080\nstorage: memory\n"
	if _, err := ParseConfig([]byte(good)); err != nil {
		t.Fatalf("對照組應通過: %v", err)
	}
	for name, y := range map[string]string{
		"沒寫":    "public_url: http://localhost:8080\nstorage: memory\n",
		"寫成空字串": "listen: ''\npublic_url: http://localhost:8080\nstorage: memory\n",
	} {
		_, err := ParseConfig([]byte(y))
		if err == nil || !strings.Contains(err.Error(), "listen") {
			t.Errorf("%s：應拒絕並提到 listen，實際 %v", name, err)
		}
	}
}

func TestStartupLogsAdminGroups(t *testing.T) {
	f := newFixture(t) // 管理者群組是 admins
	if !strings.Contains(f.logbuf.String(), "管理者群組") || !strings.Contains(f.logbuf.String(), "admins") {
		t.Errorf("啟動紀錄應列出管理者群組:\n%s", f.logbuf.String())
	}
}
