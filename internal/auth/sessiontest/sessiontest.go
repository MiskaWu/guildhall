// Package sessiontest 是 auth.SessionStore 的行為規格：記憶體版與資料庫版都必須通過同一套測試。
//
// 由負責人持有，和 knowledgetest 一樣與實作分開寫，避免兩邊一起接受同一個錯誤。實作的人覺得規格錯了就回報，
// 不要自己改這個套件。只能放進測試程式引用，正式程式不要依賴它。
//
// 這裡只驗從介面看得到的行為。資料庫版另外有「靜態保存」的要求（工作階段 ID 只存雜湊、refresh token 加密），
// 從介面看不出來，由實作那邊直接讀資料表驗。
package sessiontest

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"guildhall/internal/auth"
)

// Open 回傳「同一份儲存」的兩個獨立入口，模擬兩台伺服器共用一個資料庫。記憶體版回傳同一個物件兩次。
// 每次呼叫都必須是空的儲存，彼此不互相影響。
type Open func(t *testing.T) (a, b auth.SessionStore)

// timeSlack 是時間欄位存回來允許的誤差：資料庫只存到微秒，這裡放寬到一毫秒。
const timeSlack = time.Millisecond

// Run 跑完整的行為規格。
func Run(t *testing.T, open Open) {
	ctx := context.Background()

	t.Run("存進去的內容原樣讀得回來", func(t *testing.T) {
		a, _ := open(t)
		cases := []auth.Session{
			session("alice", []string{"dev-org/everyone", "dev-org/planning"}, time.Hour),
			{ID: newID(t), Viewer: auth.Viewer{Subject: "bob", Name: "", Groups: nil}, ExpiresAt: soon(time.Hour), ClaimsAt: soon(0)},
			{ID: newID(t), Viewer: auth.Viewer{Subject: "名字-😀", Name: "小芳（企劃）", Groups: []string{"z", "a", "m"}}, ExpiresAt: soon(8 * time.Hour), RefreshToken: strings.Repeat("r", 4096), ClaimsAt: soon(-time.Minute)},
			{ID: newID(t), Viewer: auth.Viewer{Subject: "many", Name: "很多群組", Groups: manyGroups(200)}, ExpiresAt: soon(time.Hour), RefreshToken: "rt", ClaimsAt: soon(0)},
		}
		for _, s := range cases {
			mustCreate(t, a, s)
		}
		for _, want := range cases {
			got := mustGet(t, a, want.ID)
			same(t, "讀回", got, want)
		}
	})

	t.Run("找不到時不是錯誤", func(t *testing.T) {
		a, _ := open(t)
		if _, ok, err := a.Get(ctx, newID(t)); ok || err != nil {
			t.Fatalf("Get 不存在的 ID：want ok=false err=nil，got ok=%v err=%v", ok, err)
		}
		if err := a.Delete(ctx, newID(t)); err != nil {
			t.Fatalf("Delete 不存在的 ID：want nil，got %v", err)
		}
		if ok, err := a.Update(ctx, session("nobody", nil, time.Hour)); ok || err != nil {
			t.Fatalf("Update 不存在的工作階段：want ok=false err=nil，got ok=%v err=%v", ok, err)
		}
		if n, err := a.DeleteBySubject(ctx, "nobody"); n != 0 || err != nil {
			t.Fatalf("DeleteBySubject 沒有工作階段的人：want 0, nil，got %d, %v", n, err)
		}
	})

	t.Run("過期的讀不到", func(t *testing.T) {
		a, _ := open(t)
		old := session("alice", nil, -time.Minute)
		live := session("alice", nil, time.Hour)
		mustCreate(t, a, old)
		mustCreate(t, a, live)
		if _, ok, err := a.Get(ctx, old.ID); ok || err != nil {
			t.Fatalf("過期的工作階段：want ok=false err=nil，got ok=%v err=%v", ok, err)
		}
		mustGet(t, a, live.ID)
	})

	t.Run("Update 取代整筆內容", func(t *testing.T) {
		a, _ := open(t)
		s := session("alice", []string{"dev-org/planning"}, time.Hour)
		mustCreate(t, a, s)
		s.Viewer.Groups = []string{"dev-org/art"}
		s.Viewer.Name = "Alice（改名）"
		s.RefreshToken = "rotated"
		s.ClaimsAt = soon(time.Second)
		if ok, err := a.Update(ctx, s); !ok || err != nil {
			t.Fatalf("Update 存在的工作階段：want ok=true err=nil，got ok=%v err=%v", ok, err)
		}
		same(t, "Update 之後", mustGet(t, a, s.ID), s)
	})

	t.Run("Update 不能把一筆換成別人的", func(t *testing.T) {
		a, b := open(t)
		s := session("alice", []string{"dev-org/planning"}, time.Hour)
		mustCreate(t, a, s)
		other := session("bob", []string{"dev-org/art"}, 2*time.Hour)
		other.ID = s.ID
		if ok, err := b.Update(ctx, other); ok || err != nil {
			t.Fatalf("用 bob 的內容 Update alice 的：want ok=false err=nil，got ok=%v err=%v", ok, err)
		}
		same(t, "被拒絕的 Update 之後", mustGet(t, a, s.ID), s)
	})

	t.Run("刪掉的不會因為 Update 復活", func(t *testing.T) {
		a, _ := open(t)
		s := session("alice", nil, time.Hour)
		mustCreate(t, a, s)
		if err := a.Delete(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
		s.RefreshToken = "late"
		if ok, err := a.Update(ctx, s); ok || err != nil {
			t.Fatalf("Update 已刪除的工作階段：want ok=false err=nil，got ok=%v err=%v", ok, err)
		}
		if _, ok, err := a.Get(ctx, s.ID); ok || err != nil {
			t.Fatalf("已刪除又被 Update 的工作階段：want 讀不到，got ok=%v err=%v", ok, err)
		}
	})

	t.Run("DeleteBySubject 只刪那個人的", func(t *testing.T) {
		a, _ := open(t)
		var alice, bob []auth.Session
		for range 3 {
			s := session("alice", nil, time.Hour)
			mustCreate(t, a, s)
			alice = append(alice, s)
		}
		for range 2 {
			s := session("bob", nil, time.Hour)
			mustCreate(t, a, s)
			bob = append(bob, s)
		}
		n, err := a.DeleteBySubject(ctx, "alice")
		if err != nil || n != len(alice) {
			t.Fatalf("DeleteBySubject(alice)：want %d, nil，got %d, %v", len(alice), n, err)
		}
		for _, s := range alice {
			if _, ok, err := a.Get(ctx, s.ID); ok || err != nil {
				t.Fatalf("alice 的工作階段應該已刪除，got ok=%v err=%v", ok, err)
			}
		}
		for _, s := range bob {
			mustGet(t, a, s.ID)
		}
		if n, err := a.DeleteBySubject(ctx, "alice"); n != 0 || err != nil {
			t.Fatalf("再刪一次：want 0, nil，got %d, %v", n, err)
		}
	})

	t.Run("兩台伺服器看到同一份", func(t *testing.T) {
		a, b := open(t)
		s := session("alice", []string{"dev-org/planning"}, time.Hour)
		mustCreate(t, a, s)
		same(t, "另一台讀回", mustGet(t, b, s.ID), s)
		s.RefreshToken = "from-b"
		if ok, err := b.Update(ctx, s); !ok || err != nil {
			t.Fatalf("另一台 Update：want ok=true，got ok=%v err=%v", ok, err)
		}
		same(t, "另一台更新後", mustGet(t, a, s.ID), s)
		if err := b.Delete(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := a.Get(ctx, s.ID); ok || err != nil {
			t.Fatalf("另一台登出後這台還讀得到：ok=%v err=%v", ok, err)
		}
		other := session("bob", nil, time.Hour)
		mustCreate(t, b, other)
		if n, err := a.DeleteBySubject(ctx, "bob"); n != 1 || err != nil {
			t.Fatalf("這台強制登出另一台建立的工作階段：want 1, nil，got %d, %v", n, err)
		}
		if _, ok, _ := b.Get(ctx, other.ID); ok {
			t.Fatal("強制登出後另一台還讀得到")
		}
	})

	t.Run("Claim 同時只給一台", func(t *testing.T) {
		a, b := open(t)
		s := session("alice", nil, time.Hour)
		mustCreate(t, a, s)
		var wg sync.WaitGroup
		var mu sync.Mutex
		won := 0
		errs := make(chan error, 16)
		for i := range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				store := a
				if i%2 == 1 {
					store = b
				}
				ok, err := store.Claim(ctx, s.ID, soon(time.Minute))
				if err != nil {
					errs <- err
					return
				}
				if ok {
					mu.Lock()
					won++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("Claim：%v", err)
		}
		if won != 1 {
			t.Fatalf("兩台同時 Claim 同一個工作階段：want 恰好 1 個拿到，got %d 個", won)
		}
	})

	t.Run("持有到期後別人拿得到", func(t *testing.T) {
		a, b := open(t)
		s := session("alice", nil, time.Hour)
		mustCreate(t, a, s)
		mustClaim(t, a, s.ID, soon(300*time.Millisecond), true, "第一次")
		mustClaim(t, b, s.ID, soon(time.Minute), false, "持有期間另一台")
		time.Sleep(400 * time.Millisecond)
		mustClaim(t, b, s.ID, soon(time.Minute), true, "持有到期後另一台")
		mustClaim(t, a, s.ID, soon(time.Minute), false, "被另一台接手後")
	})

	t.Run("Update 與刪除結束持有，持有不擋讀取與寫入", func(t *testing.T) {
		a, b := open(t)
		s := session("alice", []string{"dev-org/planning"}, time.Hour)
		mustCreate(t, a, s)
		mustClaim(t, a, s.ID, soon(time.Minute), true, "第一次")
		same(t, "持有期間另一台讀回", mustGet(t, b, s.ID), s)
		s.RefreshToken = "rotated"
		s.ClaimsAt = soon(time.Second)
		if ok, err := a.Update(ctx, s); !ok || err != nil {
			t.Fatalf("持有者 Update：want ok=true，got ok=%v err=%v", ok, err)
		}
		same(t, "Update 之後另一台讀回", mustGet(t, b, s.ID), s)
		mustClaim(t, b, s.ID, soon(time.Minute), true, "Update 之後另一台")
		if ok, err := a.Update(ctx, s); !ok || err != nil {
			t.Fatalf("非持有者 Update：want ok=true（持有不擋寫入），got ok=%v err=%v", ok, err)
		}
		mustClaim(t, a, s.ID, soon(time.Minute), true, "又一次 Update 之後")
		if err := b.Delete(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
		mustClaim(t, a, s.ID, soon(time.Minute), false, "刪除之後")

		other := session("bob", nil, time.Hour)
		mustCreate(t, a, other)
		mustClaim(t, a, other.ID, soon(time.Minute), true, "bob 第一次")
		if _, err := b.DeleteBySubject(ctx, "bob"); err != nil {
			t.Fatal(err)
		}
		mustClaim(t, a, other.ID, soon(time.Minute), false, "強制登出之後")
	})

	t.Run("不存在或已過期的拿不到", func(t *testing.T) {
		a, _ := open(t)
		mustClaim(t, a, newID(t), soon(time.Minute), false, "不存在的 ID")
		old := session("alice", nil, -time.Minute)
		mustCreate(t, a, old)
		mustClaim(t, a, old.ID, soon(time.Minute), false, "已過期的工作階段")
	})

	t.Run("同時更新與讀取不出錯，最後是其中一次寫入", func(t *testing.T) {
		a, b := open(t)
		s := session("alice", nil, time.Hour)
		mustCreate(t, a, s)
		var wg sync.WaitGroup
		errs := make(chan error, 64)
		for i := range 16 {
			wg.Add(2)
			go func() {
				defer wg.Done()
				w := s
				w.RefreshToken = fmt.Sprintf("rt-%02d", i)
				store := a
				if i%2 == 1 {
					store = b
				}
				if ok, err := store.Update(ctx, w); err != nil || !ok {
					errs <- fmt.Errorf("Update %d：ok=%v err=%v", i, ok, err)
				}
			}()
			go func() {
				defer wg.Done()
				if _, ok, err := a.Get(ctx, s.ID); err != nil || !ok {
					errs <- fmt.Errorf("Get：ok=%v err=%v", ok, err)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		got := mustGet(t, b, s.ID)
		if !strings.HasPrefix(got.RefreshToken, "rt-") {
			t.Fatalf("最後的 refresh token 應該是某一次寫入的值，got %q", got.RefreshToken)
		}
	})
}

func session(subject string, groups []string, ttl time.Duration) auth.Session {
	return auth.Session{
		ID:           randomID(),
		Viewer:       auth.Viewer{Subject: subject, Name: subject + " 的名字", Groups: groups},
		ExpiresAt:    soon(ttl),
		RefreshToken: "refresh-" + subject,
		ClaimsAt:     soon(0),
	}
}

func soon(d time.Duration) time.Time { return time.Now().Add(d) }

func manyGroups(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("dev-org/群組-%03d-%s", i, strings.Repeat("x", 80))
	}
	return out
}

func randomID() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func newID(t *testing.T) string {
	t.Helper()
	return randomID()
}

func mustCreate(t *testing.T, s auth.SessionStore, v auth.Session) {
	t.Helper()
	if err := s.Create(context.Background(), v); err != nil {
		t.Fatalf("Create %s：%v", v.Viewer.Subject, err)
	}
}

func mustClaim(t *testing.T, s auth.SessionStore, id string, until time.Time, want bool, what string) {
	t.Helper()
	ok, err := s.Claim(context.Background(), id, until)
	if err != nil || ok != want {
		t.Fatalf("Claim（%s）：want ok=%v err=nil，got ok=%v err=%v", what, want, ok, err)
	}
}

func mustGet(t *testing.T, s auth.SessionStore, id string) auth.Session {
	t.Helper()
	got, ok, err := s.Get(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("Get：want 讀得到，got ok=%v err=%v", ok, err)
	}
	return got
}

// same 比對兩筆工作階段：字串與群組（含順序）完全相同，時間在 timeSlack 內。nil 與空的群組視為相同。
func same(t *testing.T, what string, got, want auth.Session) {
	t.Helper()
	var diffs []string
	if got.ID != want.ID {
		diffs = append(diffs, fmt.Sprintf("ID %q≠%q", got.ID, want.ID))
	}
	if got.Viewer.Subject != want.Viewer.Subject || got.Viewer.Name != want.Viewer.Name {
		diffs = append(diffs, fmt.Sprintf("Viewer %q/%q≠%q/%q", got.Viewer.Subject, got.Viewer.Name, want.Viewer.Subject, want.Viewer.Name))
	}
	if strings.Join(got.Viewer.Groups, "\x00") != strings.Join(want.Viewer.Groups, "\x00") || len(got.Viewer.Groups) != len(want.Viewer.Groups) {
		diffs = append(diffs, fmt.Sprintf("Groups %d 個≠%d 個或順序不同", len(got.Viewer.Groups), len(want.Viewer.Groups)))
	}
	if got.RefreshToken != want.RefreshToken {
		diffs = append(diffs, fmt.Sprintf("RefreshToken 長 %d≠%d 或內容不同", len(got.RefreshToken), len(want.RefreshToken)))
	}
	for _, p := range []struct {
		name      string
		got, want time.Time
	}{{"ExpiresAt", got.ExpiresAt, want.ExpiresAt}, {"ClaimsAt", got.ClaimsAt, want.ClaimsAt}} {
		if d := p.got.Sub(p.want); d > timeSlack || d < -timeSlack {
			diffs = append(diffs, fmt.Sprintf("%s 差 %v", p.name, d))
		}
	}
	if len(diffs) > 0 {
		t.Fatalf("%s不一致：%s", what, strings.Join(diffs, "；"))
	}
}
