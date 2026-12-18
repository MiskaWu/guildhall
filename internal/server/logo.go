package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// 標誌是部署者提供的圖檔，由本站在固定路徑送出。不收外部網址：頁面的 CSP 只讓 img 載入本站的圖片（img-src 'self'），
// 外部網址一律被擋、畫面上是一片空白；與其讓設定看起來有效卻不生效，不如在設定時就沒有這個選項。
const (
	logoPathPrefix = "/branding/logo"
	maxLogoBytes   = 1 << 20
)

// logoTypes 是標誌只收的格式：副檔名（小寫）對應 Content-Type。
var logoTypes = map[string]string{
	".png":  "image/png",
	".svg":  "image/svg+xml",
	".webp": "image/webp",
	".jpg":  "image/jpeg",
}

// logoAsset 是啟動時讀進記憶體、檢查過的標誌。
type logoAsset struct {
	path        string // 本站上的路徑，/api/branding 的 logoUrl 就是它
	contentType string
	body        []byte
	svg         bool
}

// loadLogo 讀 branding.logo_file：副檔名要在 logoTypes 內、檔案存在且是一般檔案、大小有上限、內容真的是那種格式。
// 任何一項不符都回錯誤，讓伺服器拒絕啟動，而不是上線後才發現標誌空白。
func loadLogo(file string) (*logoAsset, error) {
	ext := strings.ToLower(filepath.Ext(file))
	ct, ok := logoTypes[ext]
	if !ok {
		return nil, fmt.Errorf("branding.logo_file %q：只收 png、svg、webp、jpg（副檔名 %q 不在其中）", file, filepath.Ext(file))
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("branding.logo_file：%w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("branding.logo_file %q 必須是一般檔案", file)
	}
	body, err := io.ReadAll(io.LimitReader(f, maxLogoBytes+1))
	if err != nil {
		return nil, fmt.Errorf("branding.logo_file：%w", err)
	}
	if len(body) > maxLogoBytes {
		return nil, fmt.Errorf("branding.logo_file %q 超過 %d 位元組", file, maxLogoBytes)
	}
	if err := checkLogoContent(ext, body); err != nil {
		return nil, fmt.Errorf("branding.logo_file %q：%w", file, err)
	}
	return &logoAsset{path: logoPathPrefix + ext, contentType: ct, body: body, svg: ext == ".svg"}, nil
}

// checkLogoContent 確認內容符合副檔名：副檔名是 .png 的文字檔、或換了副檔名的 HTML，都不放行。
func checkLogoContent(ext string, b []byte) error {
	ok := false
	switch ext {
	case ".png":
		ok = bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
	case ".jpg":
		ok = bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF})
	case ".webp":
		ok = len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
	case ".svg":
		head := b[:min(len(b), 1024)]
		ok = bytes.Contains(head, []byte("<svg")) && !bytes.Contains(bytes.ToLower(head), []byte("<!doctype html"))
	}
	if !ok {
		return errors.New("內容不是副檔名所說的格式")
	}
	return nil
}

// serve 送出標誌。直接開網址時 svg 會在本站的來源下執行腳本，所以 svg 加上 sandbox；其他格式不會執行任何東西。
func (l *logoAsset) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", l.contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "public, max-age=300")
	if l.svg {
		h.Set("Content-Security-Policy", "sandbox")
	}
	h.Set("Content-Length", strconv.Itoa(len(l.body)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(l.body)
}
