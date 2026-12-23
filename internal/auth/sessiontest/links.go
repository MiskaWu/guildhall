package sessiontest

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"guildhall/internal/auth"
)

// OpenLinks 同 Open，給帳號連結的儲存。
type OpenLinks func(t *testing.T) (a, b auth.LinkStore)

// asSessions 讓連結的儲存跑工作階段那一套規格：兩者共有的方法語意相同，建立換成 Connect。
type asSessions struct{ auth.LinkStore }

func (s asSessions) Create(ctx context.Context, v auth.Session) error {
	ok, err := s.Connect(ctx, v, "handle")
	if err == nil && !ok {
		panic("sessiontest: 新的帳號卻說已經連到別人")
	}
	return err
}

// RunLinks 跑帳號連結的行為規格：先跑和工作階段共有的部分，再跑連結自己的。
func RunLinks(t *testing.T, open OpenLinks) {
	ctx := context.Background()
	t.Run("和工作階段相同的部分", func(t *testing.T) {
		Run(t, func(t *testing.T) (auth.SessionStore, auth.SessionStore) {
			a, b := open(t)
			return asSessions{a}, asSessions{b}
		})
	})

	connect := func(t *testing.T, s auth.LinkStore, v auth.Session, handle string, want bool) {
		t.Helper()
		if ok, err := s.Connect(ctx, v, handle); ok != want || err != nil {
			t.Fatalf("Connect %s → %s：want ok=%v err=nil，got ok=%v err=%v", v.ID, v.Viewer.Subject, want, ok, err)
		}
	}
	accounts := func(t *testing.T, s auth.LinkStore, subject string) map[string]string {
		t.Helper()
		links, err := s.Linked(ctx, subject)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, l := range links {
			if d := time.Since(l.LinkedAt); d < -time.Second || d > time.Minute {
				t.Errorf("LinkedAt %v 不是剛才", l.LinkedAt)
			}
			out[l.Account] = l.Handle
		}
		return out
	}
	is := func(t *testing.T, what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s：want %v，got %v", what, want, got)
		}
	}
	of := func(subject, account string, ttl time.Duration) auth.Session {
		s := session(subject, []string{"g-" + subject}, ttl)
		s.ID, s.RefreshToken = account, "refresh-"+subject+"-"+account
		return s
	}

	t.Run("已經連到別人的搶不走，取消之後才可以", func(t *testing.T) {
		a, b := open(t)
		alice, bob := of("alice", "100", time.Hour), of("bob", "100", time.Hour)
		connect(t, a, alice, "alice_dc", true)
		connect(t, b, bob, "bob_dc", false)
		same(t, "搶不走之後", mustGet(t, asSessions{a}, "100"), alice)
		is(t, "alice 的連結", accounts(t, b, "alice"), map[string]string{"100": "alice_dc"})
		is(t, "bob 的連結", accounts(t, b, "bob"), map[string]string{})
		if n, err := a.DeleteBySubject(ctx, "alice"); n != 1 || err != nil {
			t.Fatalf("alice 取消：want 1，got %d, %v", n, err)
		}
		connect(t, b, bob, "bob_dc", true)
		same(t, "換人之後", mustGet(t, asSessions{a}, "100"), bob)
		is(t, "alice 不再有連結", accounts(t, a, "alice"), map[string]string{})
	})

	t.Run("過期的可以換人", func(t *testing.T) {
		a, b := open(t)
		connect(t, a, of("alice", "100", -time.Minute), "old", true)
		is(t, "過期的不列出", accounts(t, a, "alice"), map[string]string{})
		bob := of("bob", "100", time.Hour)
		connect(t, b, bob, "bob_dc", true)
		same(t, "換人之後", mustGet(t, asSessions{a}, "100"), bob)
	})

	t.Run("同一個人再連一次就換成新的授權，原本的持有結束", func(t *testing.T) {
		a, b := open(t)
		connect(t, a, of("alice", "100", time.Hour), "old_name", true)
		mustClaim(t, asSessions{a}, "100", soon(time.Minute), true, "第一次")
		again := of("alice", "100", 2*time.Hour)
		again.RefreshToken = "second"
		connect(t, b, again, "new_name", true)
		same(t, "再連之後", mustGet(t, asSessions{a}, "100"), again)
		is(t, "alice 的連結", accounts(t, a, "alice"), map[string]string{"100": "new_name"})
		mustClaim(t, asSessions{a}, "100", soon(time.Minute), true, "再連之後")
	})

	t.Run("一個人可以有好幾個，先連的在前", func(t *testing.T) {
		a, _ := open(t)
		for _, id := range []string{"300", "100", "200"} {
			connect(t, a, of("alice", id, time.Hour), "h"+id, true)
			time.Sleep(2 * time.Millisecond)
		}
		connect(t, a, of("bob", "400", time.Hour), "h400", true)
		links, err := a.Linked(ctx, "alice")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range links {
			got = append(got, l.Account)
		}
		is(t, "順序", got, []string{"300", "100", "200"})
	})

	t.Run("兩個人同時連同一個帳號，只有一個連上", func(t *testing.T) {
		a, b := open(t)
		for round := range 8 {
			account := string(rune('a'+round)) + "-1"
			var wg sync.WaitGroup
			won := make([]bool, 2)
			for i, who := range []string{"alice", "bob"} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					s := a
					if i == 1 {
						s = b
					}
					ok, err := s.Connect(ctx, of(who, account, time.Hour), who)
					if err != nil {
						t.Errorf("Connect：%v", err)
					}
					won[i] = ok
				}()
			}
			wg.Wait()
			if won[0] == won[1] {
				t.Fatalf("第 %d 輪：want 恰好一個連上，got %v", round, won)
			}
			want := map[bool]string{true: "alice", false: "bob"}[won[0]]
			is(t, "連上的人", mustGet(t, asSessions{a}, account).Viewer.Subject, want)
		}
	})

	t.Run("Stale 列出太久沒確認的，最久的在前，過期的不列", func(t *testing.T) {
		a, b := open(t)
		for id, age := range map[string]time.Duration{"100": 25 * time.Hour, "200": time.Hour, "300": 48 * time.Hour} {
			s := of("alice", id, time.Hour)
			s.ClaimsAt = soon(-age)
			connect(t, a, s, "h", true)
		}
		gone := of("alice", "400", -time.Minute)
		gone.ClaimsAt = soon(-72 * time.Hour)
		connect(t, a, gone, "h", true)
		got, err := b.Stale(ctx, soon(-24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		is(t, "Stale", got, []string{"300", "100"})
	})
}
