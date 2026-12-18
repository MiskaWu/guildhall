// 指令 devidp 啟動只給開發與端對端測試用的假登入服務（OIDC）。
// 預設值與 deploy/dev 的設定相同：聽 127.0.0.1:8000、issuer 是 http://localhost:8000，
// 所以 `go run ./cmd/server -config deploy/dev/server.dev.yaml` 不必改設定就能接上它，不需要 Casdoor。
// 它不驗密碼，只允許聽本機位址；絕不能用在正式環境。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"guildhall/internal/auth/devidp"
)

func main() {
	listen := flag.String("listen", devidp.DevListen, "監聽位址（只接受本機位址）")
	issuer := flag.String("issuer", "", "issuer 網址，必須和應用程式設定的 auth.issuer 完全一致；預設 http://localhost:<埠>")
	clientID := flag.String("client-id", devidp.DevClientID, "應用程式的 client id")
	clientSecret := flag.String("client-secret", devidp.DevClientSecret, "應用程式的 client secret（本機假值）")
	flag.Parse()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(*listen, *issuer, *clientID, *clientSecret, logger); err != nil {
		logger.Error("devidp 結束", "err", err)
		os.Exit(1)
	}
}

func run(listen, issuer, clientID, clientSecret string, logger *slog.Logger) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("listen 格式不對: %w", err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("devidp 不驗密碼，只允許聽本機位址（127.0.0.1、::1 或 localhost）")
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	if issuer == "" {
		_, actual, _ := net.SplitHostPort(ln.Addr().String())
		issuer = "http://localhost:" + actual
	}
	p, err := devidp.New(clientID, clientSecret)
	if err != nil {
		return err
	}
	p.URL = issuer
	srv := &http.Server{Handler: p.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	logger.Warn("devidp 啟動：假登入服務，只供開發與測試", "listen", ln.Addr().String(), "issuer", issuer)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
