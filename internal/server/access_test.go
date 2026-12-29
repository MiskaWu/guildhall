package server

import (
	"net/http"
	"strings"
	"testing"
)

// 文件頁只給管理者看到「撤下」，但擋的是伺服器：不是管理者直接打接口，撤下與恢復都是 403、什麼都不改，
// 而且看得到、看不到、已撤下、不存在的文件回的完全一樣，不能拿這條路由探文件存不存在。
func TestOnlyAdministratorsWithdrawAndRestore(t *testing.T) {
	f := newFixture(t)
	alice, bob, dave := f.loggedIn(t, aliceClaims), f.loggedIn(t, bobClaims), f.loggedIn(t, daveClaims)
	newDoc := func(name string) string {
		resp, body := f.upload(t, alice, validFields("planning"), name, "只給企劃組的內容 "+name)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("上傳 %d %s", resp.StatusCode, body)
		}
		var rec struct{ Doc string }
		decode(t, body, &rec)
		return rec.Doc
	}
	status := func(c *http.Client, doc string) int {
		resp, _ := f.get(t, c, "GET", "/api/docs/"+doc)
		return resp.StatusCode
	}
	access := func(c *http.Client, doc, allowed string) (int, string) {
		resp, body := f.send(t, c, "PUT", "/api/docs/"+doc+"/access", "application/json", strings.NewReader(`{"allowed":`+allowed+`}`))
		return resp.StatusCode, body
	}

	open, withdrawn := newDoc("a.md"), newDoc("b.md")
	// 管理者不在企劃組，也看得到還沒撤下的每一份：打得開，也搜得到。
	if n := len(f.search(t, dave, "q=企劃組").Results); n != 2 || status(dave, open) != 200 || status(dave, withdrawn) != 200 {
		t.Fatalf("管理者應看得到別組的兩份文件，搜到 %d 份", n)
	}
	if code, body := access(dave, withdrawn, "false"); code != 204 {
		t.Fatalf("管理者撤下 %d %s", code, body)
	}

	_, refused := access(alice, open, "false")
	for who, c := range map[string]*http.Client{"看得到的 alice": alice, "看不到的 bob": bob} {
		for what, doc := range map[string]string{"沒撤下的": open, "已撤下的": withdrawn, "不存在的": "doc-nonexistent", "編號不合格式的": "-x"} {
			for _, allowed := range []string{"false", "true"} {
				if code, body := access(c, doc, allowed); code != 403 || body != refused {
					t.Errorf("%s 對%s文件送 allowed=%s → %d %s；應是 403，而且每一種都一樣 %s", who, what, allowed, code, body, refused)
				}
			}
		}
	}
	if got := status(alice, open); got != 200 {
		t.Errorf("被拒絕的撤下不該生效，alice 開文件 %d", got)
	}
	for who, c := range map[string]*http.Client{"alice": alice, "bob": bob, "管理者": dave} {
		if got := status(c, withdrawn); got != 404 {
			t.Errorf("被拒絕的恢復不該生效，%s 開已撤下的文件 %d", who, got)
		}
	}

	if code, body := access(dave, withdrawn, "true"); code != 204 || status(alice, withdrawn) != 200 || status(bob, withdrawn) != 404 {
		t.Errorf("管理者恢復後應回到原本的可見範圍：%d %s", code, body)
	}
}
