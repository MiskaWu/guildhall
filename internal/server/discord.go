package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"guildhall/internal/auth"
	"guildhall/internal/discord"
	"guildhall/internal/knowledge"
	"guildhall/internal/server/problem"
)

// 這個檔案把 Discord 帳號連到登入的人：網頁這一側的四條路由，和機器人問「這個帳號是誰」的 discordPeople。
// 規則在 internal/auth/link.go。

// connectPage 是前端的連結頁；機器人給的網址與登入後導回的網址都是它。
const connectPage = "/connect/discord"

// maxTicket 是契約裡 ticket 的長度上限。
const maxTicket = 1000

func (s *Server) registerDiscord() {
	s.linking("GET /api/discord/links", s.listLinks)
	s.linking("POST /api/discord/links", s.startLink)
	s.linking("DELETE /api/discord/links", s.deleteLinks)
	s.linking("GET /api/discord/ticket", s.readTicket)
}

// linking 註冊一條帳號連結的路由：一定要登入；網站沒開 Discord 收錄時和不存在的路徑一樣回 404。
func (s *Server) linking(pattern string, h func(http.ResponseWriter, *http.Request, auth.Viewer)) {
	s.handle(pattern, Authenticated, func(w http.ResponseWriter, r *http.Request) {
		v, ok := auth.ViewerFrom(r.Context())
		if !ok || !s.auth.LinksEnabled() {
			notFound(w, r)
			return
		}
		h(w, r, v)
	})
}

// linkBusy 是連結的儲存或身分提供者暫時不行：都不是請求的錯，請對方稍後再試。
func (s *Server) linkBusy(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() == nil {
		s.logger.Error("帳號連結的請求失敗", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	w.Header().Set("Retry-After", strconv.Itoa(identityRetryAfter))
	problem.Write(w, http.StatusServiceUnavailable, "busy; try again shortly")
}

func (s *Server) listLinks(w http.ResponseWriter, r *http.Request, v auth.Viewer) {
	links, err := s.auth.Links(r.Context(), v.Subject)
	if err != nil {
		s.linkBusy(w, r, err)
		return
	}
	type link struct {
		Handle string `json:"handle"`
		Linked string `json:"linked"`
	}
	out := make([]link, 0, len(links))
	for _, l := range links {
		out = append(out, link{l.Handle, l.LinkedAt.UTC().Format(time.RFC3339)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": out})
}

func (s *Server) readTicket(w http.ResponseWriter, r *http.Request, _ auth.Viewer) {
	t, err := s.auth.OpenTicket(r.URL.Query().Get("ticket"))
	if err != nil {
		notFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"handle": t.Handle})
}

func (s *Server) startLink(w http.ResponseWriter, r *http.Request, v auth.Viewer) {
	var in struct {
		Ticket string `json:"ticket"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*maxTicket))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || in.Ticket == "" || dec.More() {
		problem.Write(w, http.StatusUnprocessableEntity, `body must be {"ticket": "..."}`)
		return
	}
	location, err := s.auth.StartLink(w, v, in.Ticket, connectPage)
	switch {
	case errors.Is(err, auth.ErrTicket):
		problem.Write(w, http.StatusUnprocessableEntity, "the ticket is invalid or has expired")
	case err != nil:
		s.linkBusy(w, r, err)
	default:
		writeJSON(w, http.StatusOK, map[string]string{"location": location})
	}
}

func (s *Server) deleteLinks(w http.ResponseWriter, r *http.Request, v auth.Viewer) {
	if err := s.auth.Unlink(r.Context(), v.Subject); err != nil {
		s.linkBusy(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// discordPeople 讓機器人用和網頁相同的身分規則：群組來自剛確認過的登入資訊，管理者由設定的群組決定。
type discordPeople struct{ s *Server }

func (p discordPeople) Viewer(ctx context.Context, account string) (knowledge.Viewer, error) {
	v, err := p.s.auth.Acting(ctx, account)
	switch {
	case errors.Is(err, auth.ErrNotLinked):
		return knowledge.Viewer{}, discord.ErrNotLinked
	case errors.Is(err, auth.ErrUnconfirmed):
		return knowledge.Viewer{}, discord.ErrUnconfirmed
	case err != nil:
		return knowledge.Viewer{}, err
	}
	return p.s.viewer(v), nil
}

func (p discordPeople) LinkURL(account, handle string) (string, error) {
	ticket, err := p.s.auth.LinkTicket(account, handle)
	if err != nil {
		return "", err
	}
	return p.s.origin + connectPage + "?" + url.Values{"ticket": {ticket}}.Encode(), nil
}

// DiscordBot 是接好身分與品牌的機器人，還缺連 Discord 的那一層。
func (s *Server) DiscordBot(c *discord.Capturer) *discord.Bot {
	return discord.NewBot(c, discordPeople{s}, s.origin, s.cfg.Branding.Name, func(id string) string { return s.group(id).Name }, s.logger)
}
