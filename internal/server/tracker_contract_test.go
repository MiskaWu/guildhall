package server

import (
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/routers/legacy"

	"guildhall/internal/store"
	"guildhall/internal/tracker"
)

// 工單接口的契約符合性測試：和 contract_test.go 同一個夾在中間的檢查器，對象是 api/tracker.yaml。

func trackerContract(t *testing.T) contract {
	t.Helper()
	doc := loadTrackerContract(t)
	doc.Servers = nil
	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	return contract{doc, router}
}

// TestTrackerContractConformance 走過每一個操作的每一個回應，並要求每種原因都出現過。
// 路由與契約雙向一致在 TestTrackerRoutesMatchContract。
func TestTrackerContractConformance(t *testing.T) {
	c := trackerContract(t)
	f, fake := withFake(t)
	ct := newContractTransport(t, c)
	client := f.loginClient(t, trackerMember, nil)
	client.Transport = ct // 登入的那幾個請求不在這份契約裡
	requests := trackerRequests(t)

	// 成功：請求本身也要合契約。
	for _, r := range requests {
		if resp, body := f.do(t, client, r); resp.StatusCode >= 300 {
			t.Errorf("%s %s：%d %s", r.method, r.path, resp.StatusCode, body)
		}
	}
	for _, path := range []string{"/api/tracker/tickets/8", "/api/tracker/daily?before=2026-03-01", "/api/tracker/daily/team?day=2026-03-02", "/api/tracker/tickets?q=x&kind=task&category=todo&state=s&rank=V&assignee=a&holder=h&reporter=r&milestone=m&scope=severe&sort=-priority&after=c"} {
		f.get(t, client, "GET", path)
	}
	f.withHeader(t, client, "GET", "/api/tracker/files/"+fakeFileID+"/raw", map[string]string{"Range": "bytes=1-2"}) // 206
	const js = "application/json"
	for _, body := range []trackerRequest{
		{"POST", "/api/tracker/tickets", js, `{"kind":"bug","fields":{"title":"t","body":"b","steps":"s","actual":"a","expected":"e","rank":"S","priority":"low","project":"p","milestone":"m","foundVersion":"1","due":"2026-01-02","assignee":"a","reviewer":null},"key":"Kq3_-9"}`},
		{"POST", "/api/tracker/tickets/7/actions/submit", js, `{"rev":3,"fields":{"fixedVersion":"1.1","due":null},"note":"ok @b","mentions":[{"at":3,"length":2,"person":"u-b"}]}`},
		{"POST", "/api/tracker/tickets/7/comments", js, `{"text":"@b","mentions":[{"at":0,"length":2,"person":"u-b"}]}`},
	} {
		f.do(t, client, body)
	}

	// 拒絕：請求是刻意送錯或被假服務拒絕的，只驗回應。
	ct.strict = false
	reasons := map[string]bool{}
	for _, err := range []error{
		tracker.ErrNotFound, tracker.ErrInactive, tracker.ErrConflict, tracker.ErrUnavailable, tracker.ErrForbidden,
		&tracker.InvalidError{Fields: tracker.Fields()}, &tracker.InvalidError{}, tracker.ErrSelfReview,
		&tracker.MissingError{Needs: tracker.Needs()}, &tracker.MissingError{},
		tracker.ErrFileTooLarge, tracker.ErrFileType, tracker.ErrTooManyFiles, tracker.ErrTooManyLinks, store.ErrTimeout,
		tracker.ErrNotToday, &tracker.DailyError{Err: tracker.ErrMissing, Fields: tracker.DailyFields()},
	} {
		fake.failWith(err)
		for _, r := range requests {
			resp, body := f.do(t, client, r)
			if p := problemOf(t, resp, body); p.Reason != "" {
				reasons[p.Reason] = true
			}
		}
	}
	fake.failWith(nil)
	f.withHeader(t, client, "GET", "/api/tracker/files/"+fakeFileID+"/raw", map[string]string{"Range": "bytes=99-"})
	anonymous := anon()
	anonymous.Transport = ct
	outsider := f.loginClient(t, map[string]any{"sub": "u-o", "name": "O", "groups": []string{"planning"}}, nil)
	outsider.Transport = ct
	for _, r := range requests {
		f.do(t, anonymous, r)
		f.do(t, outsider, r)
		if r.method != "GET" {
			f.rawSend(t, client, r.method, r.path, nil)
		}
	}
	ct.strict = true

	var want []string
	for _, v := range c.doc.Components.Schemas["Problem"].Value.Properties["reason"].Value.Enum {
		want = append(want, v.(string))
		if !reasons[v.(string)] {
			t.Errorf("原因 %s 沒有出現過", v)
		}
	}
	for reason := range reasons {
		if !slices.Contains(want, reason) {
			t.Errorf("回了契約沒有的原因 %s", reason)
		}
	}

	// 每個操作：契約列的每個狀態碼都要走到；有 default 的，至少要有一次拒絕走到它。
	var missing []string
	for path, item := range c.doc.Paths.Map() {
		for method, op := range item.Operations() {
			for code := range op.Responses.Map() {
				if _, ok := ct.seen[op.OperationID+" "+code]; code != "default" && !ok {
					missing = append(missing, method+" "+path+" → "+code)
				}
			}
			refused := false
			for _, o := range ct.seen {
				refused = refused || o.operation == op.OperationID && o.status >= 400
			}
			if op.Responses.Default() != nil && !refused {
				missing = append(missing, method+" "+path+" → default")
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("契約裡這些回應沒有被測到:\n  %s", strings.Join(missing, "\n  "))
	}
	var statuses []string
	for _, o := range ct.seen {
		statuses = append(statuses, strconv.Itoa(o.status))
	}
	slices.Sort(statuses)
	for _, s := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusRequestedRangeNotSatisfiable} {
		if !slices.Contains(statuses, strconv.Itoa(s)) {
			t.Errorf("沒有走到 %d", s)
		}
	}
}
