// Package discordtest 是測試用的假 Discord：Gateway（websocket）加上用得到的三個 REST 端點。
// 訊息格式照官方文件手寫（docs.discord.com 的 Gateway Events、Receiving and Responding to Interactions），
// 不用受測的函式庫去產生，否則兩邊會錯得一樣。
package discordtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const (
	AppID   = "775799577604522054"
	Guild   = "100000000000000001"
	Channel = "200000000000000001"
	Author  = "600000000000000001"
)

// Server 是一台假的 Discord。
type Server struct {
	*httptest.Server
	Token string // 認得的機器人權杖

	// 下面這些由測試在需要時改；都要透過 Set 改，它會鎖住。
	Heartbeat    time.Duration // 要求對方多久送一次心跳
	Down         bool          // 整個連不上（回 503）
	Deaf         bool          // 不回應心跳（連線看起來還在，其實已經死了）
	Forget       bool          // 不記得舊的工作階段：要求接續的一律請它重新登入
	Garbled      int           // 接下來幾次登入回一個讀不懂的 READY
	FailCommands int           // 接下來幾次登記選單回 500
	FailReplies  int           // 接下來幾次修改回覆回 500
	AckDelay     time.Duration // 收到「處理中」之後多久才回應

	Replies chan Reply // 按的人看到的結果

	t          testing.TB
	mu         sync.Mutex
	conns      map[*websocket.Conn]*sync.Mutex
	seq        int
	Identifies []Identify
	Resumes    int
	Commands   []string // 每次登記選單送來的內容
	acked      map[string]string
	order      []string
	clicks     int
}

// Identify 是一次登入時對方說的話。
type Identify struct {
	Token   string `json:"token"`
	Intents int    `json:"intents"`
}

// Reply 是把「處理中」換成的結果。
type Reply struct {
	Interaction string
	Content     string
	Raw         string // 整個請求內容
}

// New 開一台只認得 token 的假 Discord。
func New(t testing.TB, token string) *Server {
	s := &Server{Token: token, Heartbeat: 41250 * time.Millisecond, Replies: make(chan Reply, 100), t: t,
		conns: map[*websocket.Conn]*sync.Mutex{}, acked: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /gateway", s.gateway)
	mux.HandleFunc("PUT /api/applications/{app}/commands", s.commands)
	mux.HandleFunc("POST /api/interactions/{id}/{token}/callback", s.ack)
	mux.HandleFunc("PATCH /api/webhooks/{app}/{token}/messages/@original", s.edit)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("假 Discord 收到沒料到的請求 %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(func() { s.Drop(); s.Close() })
	return s
}

func (s *Server) GatewayURL() string { return "ws" + strings.TrimPrefix(s.URL, "http") + "/gateway" }
func (s *Server) APIURL() string     { return s.URL + "/api" }

// Set 在鎖住的情況下改設定或讀紀錄。
func (s *Server) Set(f func(*Server)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

// Order 是依序發生的事：ack <id>、edit <id>。
func (s *Server) Order() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.order...)
}

// Connected 是現在登入中的連線數。
func (s *Server) Connected() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

// Drop 直接切斷所有連線，不說再見。
func (s *Server) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.UnderlyingConn().Close()
		delete(s.conns, c)
	}
}

// Hangup 用 Discord 的關閉代碼結束所有連線。
func (s *Server) Hangup(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, "test"), time.Now().Add(time.Second))
		delete(s.conns, c)
	}
}

func (s *Server) gateway(w http.ResponseWriter, r *http.Request) {
	if q := r.URL.Query(); q.Get("v") != "10" || q.Get("encoding") != "json" || q.Has("compress") {
		s.t.Errorf("連線參數 %s", r.URL.RawQuery)
	}
	s.mu.Lock()
	down := s.Down
	s.mu.Unlock()
	if down {
		fail(w, 503, 0, "Service Unavailable")
		return
	}
	c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	write := &sync.Mutex{}
	send := func(v string) {
		write.Lock()
		defer write.Unlock()
		_ = c.WriteMessage(websocket.TextMessage, []byte(v))
	}
	s.mu.Lock()
	beat := s.Heartbeat
	s.mu.Unlock()
	send(fmt.Sprintf(`{"op":10,"d":{"heartbeat_interval":%d,"_trace":["x"]},"s":null,"t":null}`, beat.Milliseconds()))
	for {
		_, raw, err := c.ReadMessage()
		if err != nil {
			s.mu.Lock()
			delete(s.conns, c)
			s.mu.Unlock()
			return
		}
		var m struct {
			Op int             `json:"op"`
			D  json.RawMessage `json:"d"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			s.t.Errorf("讀不懂送來的內容: %v", err)
			return
		}
		switch m.Op {
		case 1:
			s.mu.Lock()
			deaf := s.Deaf
			s.mu.Unlock()
			if !deaf {
				send(`{"op":11,"d":null,"s":null,"t":null}`)
			}
		case 2:
			var id Identify
			_ = json.Unmarshal(m.D, &id)
			s.mu.Lock()
			s.Identifies = append(s.Identifies, id)
			garbled := s.Garbled > 0
			if garbled {
				s.Garbled--
			}
			s.mu.Unlock()
			if id.Token != s.Token {
				_ = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4004, "Authentication failed."), time.Now().Add(time.Second))
				return
			}
			if garbled {
				send(`{"op":0,"t":"READY","s":1,"d":{"v":"ten","application":[]}}`)
				continue
			}
			s.join(c, write)
			send(fmt.Sprintf(`{"op":0,"t":"READY","s":%d,"d":{"v":10,"user_settings":{},"user":{"verified":true,"username":"guildhall-test","mfa_enabled":true,`+
				`"id":"%[2]s","global_name":null,"flags":0,"email":null,"discriminator":"1234","bot":true,"avatar":null},"session_type":"normal","session_id":"sess-1",`+
				`"resume_gateway_url":%[3]q,"relationships":[],"private_channels":[],"guilds":[{"unavailable":true,"id":"%[4]s"}],"guild_join_requests":[],`+
				`"geo_ordered_rtc_regions":["taiwan"],"application":{"id":"%[2]s","flags":565248},"_trace":["x"]}}`, s.next(), AppID, s.GatewayURL(), Guild))
		case 6:
			var in struct {
				Token string `json:"token"`
				ID    string `json:"session_id"`
			}
			_ = json.Unmarshal(m.D, &in)
			s.mu.Lock()
			ok := in.Token == s.Token && in.ID == "sess-1" && !s.Forget
			if ok {
				s.Resumes++
			}
			s.mu.Unlock()
			if !ok {
				send(`{"op":9,"d":false,"s":null,"t":null}`)
				continue
			}
			s.join(c, write)
			send(fmt.Sprintf(`{"op":0,"t":"RESUMED","s":%d,"d":{"_trace":["x"]}}`, s.next()))
		}
	}
}

func (s *Server) join(c *websocket.Conn, write *sync.Mutex) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conns[c] = write
}

func (s *Server) next() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return s.seq
}

// Dispatch 把一個事件送給所有登入中的連線，和 Discord 對同一個分片的多條連線一樣。
func (s *Server) Dispatch(event, data string) {
	n := s.next()
	s.mu.Lock()
	defer s.mu.Unlock()
	for c, write := range s.conns {
		write.Lock()
		_ = c.WriteMessage(websocket.TextMessage, fmt.Appendf(nil, `{"op":0,"t":%q,"s":%d,"d":%s}`, event, n, data))
		write.Unlock()
	}
}

// Click 是一次「對訊息按右鍵 → 收錄」。空的欄位用預設：在 Channel 這個文字頻道、訊息帶一個 hero.md。
type Click struct {
	Account, Handle string
	Channel         string // channel 物件的 JSON
	Message         string // 訊息物件裡額外或要蓋掉的欄位，例如 `"content":"…","attachments":[]`
	Command         string
	DM              bool
}

// ClickToken 是第 id 次點按的權杖；測試用它確認紀錄裡沒有。
func ClickToken(id string) string { return "aW50ZXJhY3Rpb24_" + id + "_SECRET" }

const attachment = `[{"id":"700000000000000001","filename":"hero.md","title":"升星規格","size":30,"url":"https://cdn.discordapp.com/attachments/1/2/hero.md?ex=1&is=2&hm=3",` +
	`"proxy_url":"https://media.discordapp.net/attachments/1/2/hero.md","content_type":"text/markdown; charset=utf-8","content_scan_version":0}]`

// Send 送出一次點按，回傳它的 ID。
func (s *Server) Send(c Click) string {
	s.mu.Lock()
	s.clicks++
	id := fmt.Sprintf("8677938733369%05d", s.clicks)
	s.mu.Unlock()
	if c.Account == "" {
		c.Account, c.Handle = "500000000000000001", "alice_dc"
	}
	if c.Channel == "" {
		c.Channel = `{"id":"` + Channel + `","type":0,"name":"玩法設計","guild_id":"` + Guild + `","parent_id":"200000000000000009","permissions":"2251799813685247","position":3,"nsfw":false,"topic":null,"rate_limit_per_user":0,"flags":0,"last_message_id":"300000000000000001"}`
	}
	if c.Command == "" {
		c.Command = "收錄"
	}
	var channel struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(c.Channel), &channel); err != nil {
		s.t.Fatalf("測試給的 channel 不是 JSON: %v", err)
	}
	message := map[string]json.RawMessage{}
	for _, part := range []string{
		`{"id":"300000000000000001","type":0,"channel_id":"` + channel.ID + `","content":"","timestamp":"2026-11-18T03:00:00.744000+00:00","edited_timestamp":null,"tts":false,"pinned":false,
		"mention_everyone":false,"mentions":[],"mention_roles":[],"embeds":[],"components":[],"flags":0,"attachments":` + attachment + `,
		"author":{"id":"` + Author + `","username":"ming_dc","global_name":"小明","avatar":null,"discriminator":"0","public_flags":0,"clan":null,"primary_guild":null,"avatar_decoration_data":null,"collectibles":null}}`,
		"{" + c.Message + "}",
	} {
		if err := json.Unmarshal([]byte(part), &message); err != nil {
			s.t.Fatalf("測試給的訊息不是 JSON: %v", err)
		}
	}
	msg, _ := json.Marshal(message)
	user := `{"id":"` + c.Account + `","username":"` + c.Handle + `","global_name":"Alice 暱稱","avatar":null,"discriminator":"0","public_flags":0}`
	who := `"guild_id":"` + Guild + `","guild":{"id":"` + Guild + `","locale":"zh-TW","features":[]},"guild_locale":"zh-TW","context":0,
		"member":{"user":` + user + `,"nick":"隨便改的","roles":[],"joined_at":"2026-01-01T00:00:00+00:00","premium_since":null,"deaf":false,"mute":false,"pending":false,"flags":0,"avatar":null,"permissions":"2251799813685247","communication_disabled_until":null,"unusual_dm_activity_until":null}`
	if c.DM {
		who = `"context":1,"user":` + user
	}
	s.Dispatch("INTERACTION_CREATE", `{"id":"`+id+`","application_id":"`+AppID+`","type":2,"version":1,"token":"`+ClickToken(id)+`","locale":"zh-TW","app_permissions":"442368",
		"attachment_size_limit":10485760,"entitlements":[],"entitlement_sku_ids":[],"authorizing_integration_owners":{"0":"`+Guild+`"},
		"channel_id":"`+channel.ID+`","channel":`+c.Channel+`,`+who+`,
		"data":{"id":"866818195033292851","name":"`+c.Command+`","type":3,"target_id":"300000000000000001","resolved":{"messages":{"300000000000000001":`+string(msg)+`}}}}`)
	return id
}

func fail(w http.ResponseWriter, status, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"message":%q,"code":%d}`, message, code)
}

func (s *Server) commands(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Header.Get("Authorization") != "Bot "+s.Token || r.PathValue("app") != AppID:
		fail(w, 401, 0, "401: Unauthorized")
	case s.FailCommands > 0:
		s.FailCommands--
		fail(w, 500, 0, "500: Internal Server Error")
	default:
		s.Commands = append(s.Commands, string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}
}

// ack 是第一次回應：每次點按只收一次，第二個回 40060。
func (s *Server) ack(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	id := r.PathValue("id")
	s.mu.Lock()
	delay := s.AckDelay
	s.mu.Unlock()
	select {
	case <-time.After(delay):
	case <-r.Context().Done():
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.PathValue("token") != ClickToken(id):
		fail(w, 404, 10062, "Unknown interaction")
	case s.acked[id] != "":
		fail(w, 400, 40060, "Interaction has already been acknowledged.")
	default:
		s.acked[id] = string(body)
		s.order = append(s.order, "ack "+id)
		w.WriteHeader(http.StatusNoContent)
	}
}

// Ack 是某次點按的第一次回應內容；還沒回應是空字串。
func (s *Server) Ack(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.acked[id]
}

func (s *Server) edit(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	id := strings.TrimSuffix(strings.TrimPrefix(r.PathValue("token"), "aW50ZXJhY3Rpb24_"), "_SECRET")
	if s.acked[id] == "" || r.PathValue("app") != AppID {
		fail(w, 404, 10015, "Unknown Webhook")
		return
	}
	if s.FailReplies > 0 {
		s.FailReplies--
		fail(w, 500, 0, "500: Internal Server Error")
		return
	}
	var in struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		s.t.Errorf("回覆不是 JSON: %v", err)
	}
	s.order = append(s.order, "edit "+id)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"id":"1"}`))
	s.Replies <- Reply{id, in.Content, string(body)}
}

// Next 等下一個結果。
func (s *Server) Next() Reply {
	s.t.Helper()
	select {
	case r := <-s.Replies:
		return r
	case <-time.After(10 * time.Second):
		s.t.Fatal("等不到收錄的結果")
		return Reply{}
	}
}
