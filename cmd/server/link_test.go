package main

import (
	"net/url"
	"strings"
	"testing"

	"guildhall/internal/gdocs/gdocstest"
)

// 貼連結到搜得到，在照設定檔跑起來的伺服器上走一次：假的 Google 與登入服務，其他都是正式的程式。
func TestCaptureLinkEndToEnd(t *testing.T) {
	const id = "1AbCdEfGhIjKlMnOpQrStUvWxYz_-0123456789"
	g := gdocstest.New(t)
	g.Put("md", id, "升星規格.md", []byte("hero\\_07 升星需要 8 枚碎片"))
	s := launch(t, "", outside{google: g.Transport})
	c := s.login(t, map[string]any{"sub": "u-alice", "name": "alice", "groups": []string{"planning"}})
	resp, body := s.send(t, c, "POST", "/api/captures/link",
		`{"url":"https://docs.google.com/document/d/`+id+`/edit?usp=sharing","group":"planning","source":"drive","sharedOn":"2026-12-23","sharedBy":"小明"}`)
	if resp.StatusCode != 201 || !strings.Contains(body, `"title":"升星規格"`) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if _, body := s.send(t, c, "GET", "/api/search?q="+url.QueryEscape("hero_07"), ""); !strings.Contains(body, `"sharedBy":"小明"`) {
		t.Errorf("搜不到剛收的：%s", body)
	}
}
