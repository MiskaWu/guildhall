// 指令 serveridp 是 tools/checks/server.mjs 專用的假登入服務：devidp 加上幾個管理端點，
// 讓檢查能在伺服器執行中停權某個人、讓 refresh 失敗幾次（模擬身分提供者暫時故障）。
// 只聽本機位址、不驗密碼，只給檢查用；不進 cmd/server 的依賴樹。
//
//	GET /_adm/disable?sub=<subject>     之後這個人的 refresh 一律被明確拒絕（invalid_grant）
//	GET /_adm/delete?sub=<subject>      帳號被刪除：之後的 refresh 照 Casdoor 的寫法回 HTTP 200 加 {"status":"error",…}，沒有 access_token
//	GET /_adm/fail?n=<次數>&status=<碼>   接下來 n 個 refresh 請求直接回這個狀態碼，不動任何 token
//	GET /_adm/stats                     印出提供者收過幾次 refresh 請求
package main

import (
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"

	"guildhall/internal/auth/devidp"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:0", "監聽位址（只接受本機位址）")
	issuer := flag.String("issuer", "", "issuer 網址，必須和伺服器設定的 auth.issuer 完全一致")
	flag.Parse()
	host, _, err := net.SplitHostPort(*listen)
	if ip := net.ParseIP(host); err != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) || *issuer == "" {
		fmt.Fprintln(os.Stderr, "serveridp：需要本機的 -listen 與 -issuer")
		os.Exit(2)
	}
	p, err := devidp.New(devidp.DevClientID, devidp.DevClientSecret)
	if err != nil {
		fmt.Fprintln(os.Stderr, "serveridp:", err)
		os.Exit(1)
	}
	p.URL = *issuer
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_adm/disable", func(w http.ResponseWriter, r *http.Request) {
		p.Disable(r.URL.Query().Get("sub"))
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /_adm/delete", func(w http.ResponseWriter, r *http.Request) {
		p.Delete(r.URL.Query().Get("sub"))
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /_adm/fail", func(w http.ResponseWriter, r *http.Request) {
		n, err1 := strconv.Atoi(r.URL.Query().Get("n"))
		status, err2 := strconv.Atoi(r.URL.Query().Get("status"))
		if err1 != nil || err2 != nil || n < 0 || status < 400 || status > 599 {
			http.Error(w, "n 與 status（400 到 599）都要給", http.StatusBadRequest)
			return
		}
		p.FailRefreshes(n, status)
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /_adm/stats", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, p.RefreshCalls()) })
	mux.Handle("/", p.Handler())
	if err := http.ListenAndServe(*listen, mux); err != nil {
		fmt.Fprintln(os.Stderr, "serveridp:", err)
		os.Exit(1)
	}
}
