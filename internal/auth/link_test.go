package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"guildhall/internal/auth"
)

const (
	discordA = "100000000000000001"
	discordB = "100000000000000002"
)

var linkCtx = context.Background()

func bob() map[string]any {
	return map[string]any{"sub": "u-bob", "name": "Bob", "groups": []string{"美術組"}}
}

func ticket(t *testing.T, e *env, account string) string {
	t.Helper()
	tk, err := e.svc.LinkTicket(account, "handle-"+account[len(account)-1:])
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

// confirmLink 是使用者在連結頁按下確認：瀏覽器拿到登入用的 cookie，回傳要去的提供者網址。
func (e *env) confirmLink(t *testing.T, c *http.Client, who auth.Viewer, tk string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	location, err := e.svc.StartLink(rec, who, tk, "/connect")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(e.app.URL)
	c.Jar.SetCookies(u, rec.Result().Cookies())
	return location
}

// link 走完整個連結：who 按確認，在提供者以 user 登入。回傳結果頁的網址。
func (e *env) link(t *testing.T, c *http.Client, who auth.Viewer, account string, user map[string]any) string {
	t.Helper()
	q := e.idp.Approve(t, e.confirmLink(t, c, who, ticket(t, e, account)), user)
	resp := do(t, c, "GET", e.app.URL+"/auth/callback?"+q.Encode())
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("連結的回呼應導回頁面，實際 %d", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

func (e *env) linkAlice(t *testing.T, account string) *http.Client {
	t.Helper()
	c, _ := e.loginAs(t, alice())
	if got := e.link(t, c, auth.Viewer{Subject: "u-alice"}, account, alice()); got != "/connect?result=linked" {
		t.Fatalf("連結後應回結果頁，實際 %q", got)
	}
	return c
}

func (e *env) acting(t *testing.T, account string, want error) auth.Viewer {
	t.Helper()
	v, err := e.svc.Acting(linkCtx, account)
	if !errors.Is(err, want) || (want == nil) != (err == nil) {
		t.Fatalf("Acting(%s)：want %v，got %v（%+v）", account, want, err, v)
	}
	return v
}

func TestLinkedAccountActsAsThePersonWithFreshGroups(t *testing.T) {
	e := newEnv(t, nil)
	e.acting(t, discordA, auth.ErrNotLinked)
	c := e.linkAlice(t, discordA)
	want := auth.Viewer{Subject: "u-alice", Name: "Alice", Groups: []string{"企劃組", "全體"}}
	if v := e.acting(t, discordA, nil); !reflect.DeepEqual(v, want) {
		t.Fatalf("代表的人不對：%+v", v)
	}
	e.acting(t, discordB, auth.ErrNotLinked)

	// 群組變了：不必等網頁的 10 分鐘，下一次（隔 10 秒以上）就生效。
	e.idp.UpdateUser("u-alice", func(c map[string]any) { c["groups"] = []string{"全體"} })
	calls := e.idp.RefreshCalls()
	e.clock.Advance(9 * time.Second)
	e.acting(t, discordA, nil)
	if n := e.idp.RefreshCalls() - calls; n != 0 {
		t.Fatalf("10 秒內剛確認過，不該再問提供者，實際問了 %d 次", n)
	}
	for i := 1; i <= 3; i++ {
		e.clock.Advance(11 * time.Second)
		if v := e.acting(t, discordA, nil); !reflect.DeepEqual(v.Groups, []string{"全體"}) {
			t.Fatalf("第 %d 次：群組應是最新的，實際 %v", i, v.Groups)
		}
		if n := e.idp.RefreshCalls() - calls; n != i {
			t.Fatalf("每次都要問提供者：第 %d 次之後共問了 %d 次", i, n)
		}
	}

	// 連結與網頁登入各有各的授權：連結不動工作階段，登出也不取消連結。
	if v, status := e.whoami(t, c); status != 200 || v.Subject != "u-alice" {
		t.Fatalf("連結之後網頁應還在登入中：%d %+v", status, v)
	}
	do(t, c, "POST", e.app.URL+"/auth/logout")
	if _, status := e.whoami(t, c); status != 401 {
		t.Fatalf("登出後應是 401，實際 %d", status)
	}
	e.clock.Advance(time.Minute)
	e.acting(t, discordA, nil)
}

func TestLinkIsGoneWhenTheProviderRefuses(t *testing.T) {
	for name, refuse := range map[string]func(*env){
		"停權": func(e *env) { e.idp.Disable("u-alice") },
		"刪除": func(e *env) { e.idp.Delete("u-alice") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.linkAlice(t, discordA)
			refuse(e)
			e.clock.Advance(time.Minute)
			e.acting(t, discordA, auth.ErrNotLinked)
			if links, _ := e.svc.Links(linkCtx, "u-alice"); len(links) != 0 {
				t.Fatalf("被拒絕之後連結應刪掉，實際還有 %v", links)
			}
		})
	}
}

func TestLinkSurvivesAnOutageButDoesNotAct(t *testing.T) {
	e := newEnv(t, nil)
	e.linkAlice(t, discordA)
	e.clock.Advance(time.Minute)
	e.idp.FailRefreshes(1, http.StatusServiceUnavailable)
	if v := e.acting(t, discordA, auth.ErrUnconfirmed); v.Subject != "" || len(v.Groups) != 0 {
		t.Fatalf("確認不了時不能透露或沿用舊身分：%+v", v)
	}
	e.acting(t, discordA, nil) // 提供者恢復，連結還在
}

func TestLinkNeedsTheSamePersonOnBothSides(t *testing.T) {
	e := newEnv(t, nil)
	c, _ := e.loginAs(t, alice())
	if got := e.link(t, c, auth.Viewer{Subject: "u-alice"}, discordA, bob()); got != "/connect?result=other-person" {
		t.Fatalf("按確認的是 alice、登入的是 bob：實際 %q", got)
	}
	e.acting(t, discordA, auth.ErrNotLinked)
	if v, status := e.whoami(t, c); status != 200 || v.Subject != "u-alice" {
		t.Fatalf("沒連成也不能把網頁換成 bob：%d %+v", status, v)
	}
}

func TestLinkedAccountCannotBeTaken(t *testing.T) {
	e := newEnv(t, nil)
	e.linkAlice(t, discordA)
	b, _ := e.loginAs(t, bob())
	if got := e.link(t, b, auth.Viewer{Subject: "u-bob"}, discordA, bob()); got != "/connect?result=taken" {
		t.Fatalf("實際 %q", got)
	}
	if v := e.acting(t, discordA, nil); v.Subject != "u-alice" {
		t.Fatalf("應仍是 alice，實際 %+v", v)
	}
	if err := e.svc.Unlink(linkCtx, "u-alice"); err != nil {
		t.Fatal(err)
	}
	e.acting(t, discordA, auth.ErrNotLinked)
	if got := e.link(t, b, auth.Viewer{Subject: "u-bob"}, discordA, bob()); got != "/connect?result=linked" {
		t.Fatalf("alice 取消之後 bob 應連得上，實際 %q", got)
	}
}

func TestLinkFailuresReturnToThePage(t *testing.T) {
	e := newEnv(t, nil)
	c, _ := e.loginAs(t, alice())
	u, _ := url.Parse(e.confirmLink(t, c, auth.Viewer{Subject: "u-alice"}, ticket(t, e, discordA)))
	q := url.Values{"state": {u.Query().Get("state")}, "error": {"access_denied"}}
	resp := do(t, c, "GET", e.app.URL+"/auth/callback?"+q.Encode())
	if got := resp.Header.Get("Location"); resp.StatusCode != 302 || got != "/connect?result=failed" {
		t.Fatalf("在提供者按了取消：應回連結頁，實際 %d %q", resp.StatusCode, got)
	}
	// 沒有登入用的 cookie（別人把回呼網址傳過來）：不導頁、不連結。
	q = e.idp.Approve(t, e.confirmLink(t, c, auth.Viewer{Subject: "u-alice"}, ticket(t, e, discordA)), alice())
	if resp := do(t, e.browser(t), "GET", e.app.URL+"/auth/callback?"+q.Encode()); resp.StatusCode != 400 {
		t.Fatalf("別的瀏覽器完成不了，實際 %d", resp.StatusCode)
	}
	e.acting(t, discordA, auth.ErrNotLinked)
}

func TestLinkTickets(t *testing.T) {
	e := newEnv(t, nil)
	good := ticket(t, e, discordA)
	if tk, err := e.svc.OpenTicket(good); err != nil || tk.Account != discordA || tk.Handle != "handle-1" {
		t.Fatalf("對照組：%+v %v", tk, err)
	}
	// 登入用的 cookie 用同一把金鑰加密，但用途不同，不能當票用。
	e2 := newEnv(t, func(c *auth.Config) { c.LoginStateKey = strings.Repeat("k", 32) })
	c := e2.browser(t)
	e2.startLogin(t, c, "")
	u, _ := url.Parse(e2.app.URL)
	loginCookie := c.Jar.Cookies(u)[0].Value
	if _, err := e2.svc.OpenTicket(ticket(t, e2, discordA)); err != nil {
		t.Fatal(err)
	}
	for name, try := range map[string]func() error{
		"空的":          func() error { _, err := e.svc.OpenTicket(""); return err },
		"改過一個字":       func() error { _, err := e.svc.OpenTicket(flip(good)); return err },
		"別的伺服器的金鑰":    func() error { _, err := e2.svc.OpenTicket(good); return err },
		"登入用的 cookie": func() error { _, err := e2.svc.OpenTicket(loginCookie); return err },
		"按確認時已經過期": func() error {
			e.clock.Advance(10 * time.Minute)
			_, err := e.svc.StartLink(httptest.NewRecorder(), auth.Viewer{Subject: "u-alice"}, good, "/connect")
			return err
		},
	} {
		if err := try(); !errors.Is(err, auth.ErrTicket) {
			t.Errorf("%s：want ErrTicket，got %v", name, err)
		}
	}
}

func flip(s string) string {
	b := []byte(s)
	i := len(b) / 2
	if b[i] == 'A' {
		b[i] = 'B'
	} else {
		b[i] = 'A'
	}
	return string(b)
}

// 外部帳號的 ID 是公開的：拿它（或票）當工作階段的 cookie，不能變成那個人。
func TestLinkedAccountIDIsNotASession(t *testing.T) {
	e := newEnv(t, nil)
	c := e.linkAlice(t, discordA)
	for _, value := range []string{discordA, ticket(t, e, discordA)} {
		forged := withCookieValue(t, e, c, "guildhall_session", func(string) string { return value })
		if v, status := e.whoami(t, forged); status != http.StatusUnauthorized {
			t.Fatalf("cookie 填 %q：應是 401，實際 %d %+v", value, status, v)
		}
	}
}

func TestRevokeSubjectRemovesLinksToo(t *testing.T) {
	e := newEnv(t, nil)
	e.linkAlice(t, discordA)
	b, _ := e.loginAs(t, bob())
	e.link(t, b, auth.Viewer{Subject: "u-bob"}, discordB, bob())
	sessions, links, err := e.svc.RevokeSubject(linkCtx, "u-alice")
	if sessions != 1 || links != 1 || err != nil {
		t.Fatalf("應刪 1 個工作階段、1 個連結，實際 %d、%d、%v", sessions, links, err)
	}
	e.acting(t, discordA, auth.ErrNotLinked)
	e.acting(t, discordB, nil)
}

func TestLinkExpiresNinetyDaysAfterTheLastUse(t *testing.T) {
	const day = 24 * time.Hour
	e := newEnv(t, nil)
	e.linkAlice(t, discordA)
	e.clock.Advance(80 * day)
	e.acting(t, discordA, nil) // 用過：從這天起再 90 天
	e.clock.Advance(80 * day)
	e.acting(t, discordA, nil)
	// 之後沒人用，只有每天的確認：提供者那邊保持有效，但不延長 90 天。
	calls := e.idp.RefreshCalls()
	for range 89 {
		e.clock.Advance(day + time.Minute)
		e.svc.ConfirmIdleLinks(linkCtx)
		e.svc.ConfirmIdleLinks(linkCtx) // 同一天再跑一輪不會重問
	}
	if n := e.idp.RefreshCalls() - calls; n != 89 {
		t.Fatalf("每天應確認一次，89 天實際 %d 次", n)
	}
	e.clock.Advance(day)
	e.acting(t, discordA, auth.ErrNotLinked)
}

func TestIdleConfirmationDropsPeopleWhoLeft(t *testing.T) {
	e := newEnv(t, nil)
	e.linkAlice(t, discordA)
	b, _ := e.loginAs(t, bob())
	e.link(t, b, auth.Viewer{Subject: "u-bob"}, discordB, bob())
	e.idp.Disable("u-alice")
	e.clock.Advance(25 * time.Hour)
	// 提供者暫時故障的那一輪：誰的連結都不動，也不逐一去敲。
	calls := e.idp.RefreshCalls()
	e.idp.FailRefreshes(2, http.StatusBadGateway)
	e.svc.ConfirmIdleLinks(linkCtx)
	if n := e.idp.RefreshCalls() - calls; n != 1 {
		t.Fatalf("第一個就問不到時應停下，實際問了 %d 次", n)
	}
	for _, who := range []string{"u-alice", "u-bob"} {
		if l, _ := e.svc.Links(linkCtx, who); len(l) != 1 {
			t.Fatalf("故障時 %s 的連結不該消失", who)
		}
	}
	e.idp.FailRefreshes(0, 0)
	e.svc.ConfirmIdleLinks(linkCtx)
	if l, _ := e.svc.Links(linkCtx, "u-alice"); len(l) != 0 {
		t.Fatal("停權的人的連結應在每天的確認時消失")
	}
	if l, _ := e.svc.Links(linkCtx, "u-bob"); len(l) != 1 || l[0].Account != discordB || l[0].Handle != "handle-2" {
		t.Fatalf("bob 的連結應還在：%+v", l)
	}
}

// 兩台伺服器同時代表同一個人：只問提供者一次，兩邊都成功（不會有一台拿作廢的 refresh token 去問而把連結弄丟）。
func TestTwoServersActForTheSamePersonAtOnce(t *testing.T) {
	e := newEnv(t, nil)
	o := e.another(t)
	e.linkAlice(t, discordA)
	e.clock.Advance(time.Minute)
	calls := e.idp.RefreshCalls()
	var wg sync.WaitGroup
	for i := range 8 {
		svc := e.svc
		if i%2 == 1 {
			svc = o.svc
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := svc.Acting(linkCtx, discordA); err != nil || v.Subject != "u-alice" {
				t.Errorf("第 %d 個：%+v %v", i, v, err)
			}
		}()
	}
	wg.Wait()
	if n := e.idp.RefreshCalls() - calls; n != 1 {
		t.Fatalf("應只問一次，實際 %d 次", n)
	}
}
