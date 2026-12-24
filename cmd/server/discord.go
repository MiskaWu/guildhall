package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"

	"guildhall/internal/auth"
	"guildhall/internal/discord"
	"guildhall/internal/discord/gateway"
	"guildhall/internal/server"
)

// outside 是和外面相連的地方，測試用它換成自己的；正式執行一律是零值。
type outside struct {
	discord []gateway.Option
	files   http.RoundTripper // Discord 放附件的主機
	google  http.RoundTripper // Google 文件
	listen  net.Listener      // 收請求的埠；沒給就照設定檔的 listen 開
}

// startDiscord 在背景連上 Discord，並每天確認帳號連結還有效。Discord 出任何問題都不影響網頁。
// 回傳的函式把兩件事停下來、等進行中的收錄做完。
func startDiscord(ctx context.Context, cfg *server.Discord, app *server.Server, people *auth.Service, lib discord.Library, logger *slog.Logger, out outside) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	bot := app.DiscordBot(discord.NewCapturer(cfg.Rules, lib, discord.NewFetcher(out.files), logger))
	conn := gateway.New(cfg.Token, bot, logger, out.discord...)
	for _, ch := range cfg.Channels {
		logger.Info("開放從 Discord 收錄", "channel", ch.ID, "name", ch.Name, "group", ch.Group)
	}
	var running sync.WaitGroup
	running.Go(func() { people.KeepLinks(ctx) })
	running.Go(func() {
		if err := conn.Run(ctx); err != nil {
			logger.Error("從 Discord 收錄已經停用，網頁不受影響；修好後要重啟伺服器", "err", err)
		}
	})
	return func() { cancel(); running.Wait() }
}
