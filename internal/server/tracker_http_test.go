package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"guildhall/internal/store"
	"guildhall/internal/tracker"
)

var trackerMember = map[string]any{"sub": "u-m", "name": "Mei", "groups": []string{"everyone"}}

// trackerRequest 是一條路由的一個合法請求。
type trackerRequest struct {
	method, path, contentType, body string
}

func attachment(t *testing.T, filename, content string) (string, string) {
	t.Helper()
	body, ct := multipartBody(t, nil, filename, content)
	return body.String(), ct
}

// trackerRequests 每條路由一個合法請求，鍵是路由樣式。
func trackerRequests(t *testing.T) map[string]trackerRequest {
	t.Helper()
	upload, uploadType := attachment(t, "a.png", "PNG bytes")
	const js = "application/json"
	return map[string]trackerRequest{
		"GET /api/tracker/me":           {"GET", "/api/tracker/me", "", ""},
		"GET /api/tracker/flow":         {"GET", "/api/tracker/flow", "", ""},
		"GET /api/tracker/people":       {"GET", "/api/tracker/people", "", ""},
		"PUT /api/tracker/people":       {"PUT", "/api/tracker/people", js, `{"rev":5,"subject":"u-bob","role":"qa","displayName":"","active":false}`},
		"GET /api/tracker/home":         {"GET", "/api/tracker/home", "", ""},
		"GET /api/tracker/tickets":      {"GET", "/api/tracker/tickets", "", ""},
		"POST /api/tracker/tickets":     {"POST", "/api/tracker/tickets", js, `{"kind":"bug","fields":{"title":"t"}}`},
		"GET /api/tracker/tickets/{id}": {"GET", "/api/tracker/tickets/7", "", ""},
		"PATCH /api/tracker/tickets/{id}": {"PATCH", "/api/tracker/tickets/7", js,
			`{"rev":3,"fields":{"title":"t"},"note":"why"}`},
		"POST /api/tracker/tickets/{id}/actions/{action}": {"POST", "/api/tracker/tickets/7/actions/submit", js, `{"rev":3}`},
		"POST /api/tracker/tickets/{id}/comments":         {"POST", "/api/tracker/tickets/7/comments", js, `{"text":"hi"}`},
		"GET /api/tracker/counts":                         {"GET", "/api/tracker/counts", "", ""},
		"POST /api/tracker/tickets/{id}/read":             {"POST", "/api/tracker/tickets/7/read", js, `{"upTo":11}`},
		"PUT /api/tracker/tickets/{id}/links/{other}":     {"PUT", "/api/tracker/tickets/7/links/8", "", ""},
		"DELETE /api/tracker/tickets/{id}/links/{other}":  {"DELETE", "/api/tracker/tickets/7/links/8", "", ""},
		"POST /api/tracker/tickets/{id}/files":            {"POST", "/api/tracker/tickets/7/files", uploadType, upload},
		"DELETE /api/tracker/files/{file}":                {"DELETE", "/api/tracker/files/" + fakeFileID, "", ""},
		"GET /api/tracker/files/{file}/raw":               {"GET", "/api/tracker/files/" + fakeFileID + "/raw", "", ""},
		"GET /api/tracker/notices":                        {"GET", "/api/tracker/notices", "", ""},
		"GET /api/tracker/daily":                          {"GET", "/api/tracker/daily", "", ""},
		"PUT /api/tracker/daily":                          {"PUT", "/api/tracker/daily", js, dailyBody},
		"GET /api/tracker/daily/team":                     {"GET", "/api/tracker/daily/team", "", ""},
		"POST /api/tracker/notices/read":                  {"POST", "/api/tracker/notices/read", js, `{"upTo":21}`},
		"GET /api/tracker/overview/people":                {"GET", "/api/tracker/overview/people", "", ""},
		"GET /api/tracker/overview/quality":               {"GET", "/api/tracker/overview/quality", "", ""},
	}
}

func (f *fixture) do(t *testing.T, c *http.Client, r trackerRequest) (*http.Response, string) {
	t.Helper()
	var body io.Reader
	if r.body != "" {
		body = strings.NewReader(r.body)
	}
	return f.send(t, c, r.method, r.path, r.contentType, body)
}

// 上面那張表和實際註冊的路由要一致，不然「每一條路由」的測試會漏。
func TestTrackerRequestTableCoversEveryRoute(t *testing.T) {
	f, _ := withFake(t)
	var table []string
	for pattern := range trackerRequests(t) {
		table = append(table, pattern)
	}
	routes := trackerRoutes(f)
	slices.Sort(table)
	slices.Sort(routes)
	if !slices.Equal(table, routes) {
		t.Errorf("測試表 %v\n路由 %v", table, routes)
	}
}

type problemResp struct {
	Status  int
	Reason  string
	Detail  string
	Missing []string
	Invalid []string
}

func problemOf(t *testing.T, resp *http.Response, body string) problemResp {
	t.Helper()
	if ct := resp.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("拒絕要是 problem+json，實際 %q %s", ct, body)
	}
	var p problemResp
	decode(t, body, &p)
	if p.Status != resp.StatusCode {
		t.Errorf("本文的 status %d 和回應的 %d 不同", p.Status, resp.StatusCode)
	}
	return p
}

// portErrors 讀出 port.go 宣告的每一個錯誤的名字。
func portErrors(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../tracker/port.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok {
			for _, name := range v.Names {
				if strings.HasPrefix(name.Name, "Err") {
					out = append(out, name.Name)
				}
			}
		}
		return true
	})
	return out
}

// 每一種 Service 錯誤在每一條路由都回契約寫的狀態碼與原因。port.go 多一個錯誤而這裡沒表態就紅。
func TestTrackerErrors(t *testing.T) {
	table := map[string]struct {
		err  error
		want problemResp
	}{
		"ErrNotFound":     {tracker.ErrNotFound, problemResp{Status: 404}},
		"ErrInactive":     {tracker.ErrInactive, problemResp{Status: 403, Reason: "inactive"}},
		"ErrConflict":     {tracker.ErrConflict, problemResp{Status: 409, Reason: "conflict"}},
		"ErrUnavailable":  {tracker.ErrUnavailable, problemResp{Status: 409, Reason: "unavailable_action"}},
		"ErrForbidden":    {tracker.ErrForbidden, problemResp{Status: 403, Reason: "forbidden"}},
		"ErrInvalid":      {tracker.ErrInvalid, problemResp{Status: 422, Reason: "invalid"}},
		"ErrSelfReview":   {tracker.ErrSelfReview, problemResp{Status: 422, Reason: "self_review"}},
		"ErrMissing":      {tracker.ErrMissing, problemResp{Status: 422, Reason: "missing"}},
		"ErrFileTooLarge": {tracker.ErrFileTooLarge, problemResp{Status: 413}},
		"ErrFileType":     {tracker.ErrFileType, problemResp{Status: 415}},
		"ErrTooManyFiles": {tracker.ErrTooManyFiles, problemResp{Status: 409}},
		"ErrTooManyLinks": {tracker.ErrTooManyLinks, problemResp{Status: 409}},
	}
	var named []string
	for name := range table {
		named = append(named, name)
	}
	declared := portErrors(t)
	slices.Sort(named)
	slices.Sort(declared)
	if !slices.Equal(named, declared) {
		t.Fatalf("port.go 的錯誤 %v\n這裡表態的 %v", declared, named)
	}
	// 不在 port.go 的三種：兩種帶清單的錯誤型別、儲存層逾時、認不得的錯誤。
	type c = struct {
		err  error
		want problemResp
	}
	table["帶欄位的 InvalidError"] = c{&tracker.InvalidError{Fields: []tracker.Field{tracker.Title, tracker.Due}},
		problemResp{Status: 422, Reason: "invalid", Invalid: []string{"title", "due"}}}
	table["帶清單的 MissingError"] = c{&tracker.MissingError{Needs: []tracker.Need{"assignee", tracker.Note}},
		problemResp{Status: 422, Reason: "missing", Missing: []string{"assignee", "note"}}}
	table["包過一層的逾時"] = c{fmt.Errorf("load: %w", store.ErrTimeout), problemResp{Status: 503, Detail: "busy; try again shortly"}}
	table["認不得的錯誤"] = c{errors.New("pq: secret table detail"), problemResp{Status: 500}}

	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	requests := trackerRequests(t)
	for name, tc := range table {
		fake.failWith(tc.err)
		for pattern, r := range requests {
			resp, body := f.do(t, client, r)
			if got := problemOf(t, resp, body); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s 回 %s：%+v，應為 %+v", pattern, name, got, tc.want)
			}
			if retry := resp.Header.Get("Retry-After"); (retry == "1") != (tc.want.Status == 503) {
				t.Errorf("%s 回 %s：Retry-After %q", pattern, name, retry)
			}
			if strings.Contains(body, "secret") {
				t.Errorf("%s：內部錯誤漏到回應了：%s", pattern, body)
			}
		}
	}
	if !strings.Contains(f.logbuf.String(), "secret table detail") {
		t.Error("500 的原始錯誤要進紀錄")
	}
}

// 用戶端自己取消不是伺服器的錯。
func TestTrackerCancelledIsNotAFailure(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	fake.failWith(context.Canceled)
	if resp, _ := f.get(t, client, "GET", "/api/tracker/home"); resp.StatusCode != statusClientClosed {
		t.Errorf("取消回 %d", resp.StatusCode)
	}
	if strings.Contains(f.logbuf.String(), "請求失敗") {
		t.Errorf("取消不該記成錯誤：%s", f.logbuf)
	}
}

// 每條路由把什麼交給 Service：身分來自登入，其餘照請求原樣。
func TestTrackerArguments(t *testing.T) {
	f, fake := withFake(t)
	admin := map[string]any{"sub": "u-a", "name": "Ann", "groups": []string{"admins"}}
	m, a := tracker.Visitor{Subject: "u-m", Account: "Mei"}, tracker.Visitor{Subject: "u-a", Account: "Ann", Admin: true}
	member, boss := f.loggedIn(t, trackerMember), f.loggedIn(t, admin)
	const js = "application/json"
	noMentions := []tracker.Mention(nil)
	for _, tc := range []struct {
		name   string
		who    *http.Client
		req    trackerRequest
		status int
		want   trackerCall
	}{
		{"誰在問：成員", member, trackerRequest{"GET", "/api/tracker/me", "", ""}, 200, trackerCall{"Me", []any{m}}},
		{"誰在問：管理者", boss, trackerRequest{"GET", "/api/tracker/me", "", ""}, 200, trackerCall{"Me", []any{a}}},
		{"流程", member, trackerRequest{"GET", "/api/tracker/flow", "", ""}, 200, trackerCall{"Flow", []any{m}}},
		{"人員", member, trackerRequest{"GET", "/api/tracker/people", "", ""}, 200, trackerCall{"People", []any{m}}},
		{"改人員", member, trackerRequest{"PUT", "/api/tracker/people", js, `{"rev":5,"subject":"u-bob","role":"qa","displayName":"小波","active":false}`}, 200,
			trackerCall{"SetPerson", []any{m, tracker.PersonChange{Rev: 5, Subject: "u-bob", Role: tracker.QA, DisplayName: "小波"}}}},
		{"首頁", member, trackerRequest{"GET", "/api/tracker/home", "", ""}, 200, trackerCall{"Home", []any{m}}},
		{"沒有篩選", member, trackerRequest{"GET", "/api/tracker/tickets", "", ""}, 200, trackerCall{"Tickets", []any{m, tracker.Query{}}}},
		{"全部篩選", member, trackerRequest{"GET", "/api/tracker/tickets?q=%E5%8D%A1+%237&kind=bug&category=doing&state=fixing&rank=S&assignee=a1&holder=h1&reporter=r1&milestone=m1&scope=late&sort=due&after=c1", "", ""}, 200,
			trackerCall{"Tickets", []any{m, tracker.Query{Text: "卡 #7", Kind: tracker.Bug, Category: tracker.Doing, State: "fixing",
				Rank: "S", Assignee: "a1", Holder: "h1", Reporter: "r1", Milestone: "m1", Scope: tracker.ScopeLate, Sort: tracker.SortDue, After: "c1"}}}},
		{"反過來排", member, trackerRequest{"GET", "/api/tracker/tickets?sort=-number", "", ""}, 200,
			trackerCall{"Tickets", []any{m, tracker.Query{Sort: tracker.SortNumber, Desc: true}}}},
		{"只有減號由 Service 拒絕", member, trackerRequest{"GET", "/api/tracker/tickets?sort=-", "", ""}, 200,
			trackerCall{"Tickets", []any{m, tracker.Query{Desc: true}}}},
		{"四個數字", member, trackerRequest{"GET", "/api/tracker/counts", "", ""}, 200, trackerCall{"Counts", []any{m}}},
		{"讀過一張單", member, trackerRequest{"POST", "/api/tracker/tickets/7/read", js, `{"upTo":11}`}, 204, trackerCall{"ReadTicket", []any{m, int64(7), int64(11)}}},
		{"看一張", member, trackerRequest{"GET", "/api/tracker/tickets/7", "", ""}, 200, trackerCall{"Ticket", []any{m, int64(7)}}},
		{"開單", member, trackerRequest{"POST", "/api/tracker/tickets", js, `{"kind":"improvement","fields":{"title":"t","body":"b\n2","due":null,"assignee":null,"reviewer":"u-c","priority":""}}`}, 201,
			trackerCall{"Create", []any{m, tracker.Improvement, tracker.Changes{"title": "t", "body": "b\n2", "due": "", "assignee": "", "reviewer": "u-c", "priority": ""}, ""}}},
		{"開單帶 key", member, trackerRequest{"POST", "/api/tracker/tickets", js, `{"kind":"bug","fields":{"title":"t"},"key":"a-_9"}`}, 201,
			trackerCall{"Create", []any{m, tracker.Bug, tracker.Changes{"title": "t"}, "a-_9"}}},
		{"修改", member, trackerRequest{"PATCH", "/api/tracker/tickets/7", js, `{"rev":3,"fields":{"due":"2026-05-06"},"note":"延期"}`}, 200,
			trackerCall{"Edit", []any{m, int64(7), int64(3), tracker.Changes{"due": "2026-05-06"}, "延期"}}},
		{"沒寫理由由 Service 說缺", member, trackerRequest{"PATCH", "/api/tracker/tickets/7", js, `{"rev":3,"fields":{},"note":""}`}, 200,
			trackerCall{"Edit", []any{m, int64(7), int64(3), tracker.Changes{}, ""}}},
		{"動作只帶 rev", member, trackerRequest{"POST", "/api/tracker/tickets/7/actions/submit", js, `{"rev":4}`}, 200,
			trackerCall{"Act", []any{m, int64(7), int64(4), "submit", tracker.Changes{}, "", noMentions}}},
		{"動作帶欄位與說明", member, trackerRequest{"POST", "/api/tracker/tickets/7/actions/send_back", js, `{"rev":4,"fields":{"rank":"A"},"note":"還有問題"}`}, 200,
			trackerCall{"Act", []any{m, int64(7), int64(4), "send_back", tracker.Changes{"rank": "A"}, "還有問題", noMentions}}},
		{"動作的說明標註人", member, trackerRequest{"POST", "/api/tracker/tickets/7/actions/send_back", js, `{"rev":4,"note":"@Bob 看","mentions":[{"at":0,"length":4,"person":"u-bob"}]}`}, 200,
			trackerCall{"Act", []any{m, int64(7), int64(4), "send_back", tracker.Changes{}, "@Bob 看", []tracker.Mention{{At: 0, Len: 4, Person: "u-bob"}}}}},
		{"留言", member, trackerRequest{"POST", "/api/tracker/tickets/7/comments", js, `{"text":"第一行\n第二行"}`}, 201,
			trackerCall{"Comment", []any{m, int64(7), "第一行\n第二行", noMentions}}},
		{"留言標註兩個人", member, trackerRequest{"POST", "/api/tracker/tickets/7/comments", js, `{"text":"@Bob @Al","mentions":[{"at":0,"length":4,"person":"u-bob"},{"person":"u-al","length":3,"at":5}]}`}, 201,
			trackerCall{"Comment", []any{m, int64(7), "@Bob @Al", []tracker.Mention{{At: 0, Len: 4, Person: "u-bob"}, {At: 5, Len: 3, Person: "u-al"}}}}},
		{"加關聯", member, trackerRequest{"PUT", "/api/tracker/tickets/7/links/8", "", ""}, 200, trackerCall{"Link", []any{m, int64(7), int64(8)}}},
		{"移除關聯", member, trackerRequest{"DELETE", "/api/tracker/tickets/7/links/8", "", ""}, 200, trackerCall{"Unlink", []any{m, int64(7), int64(8)}}},
		{"移除附件", member, trackerRequest{"DELETE", "/api/tracker/files/" + fakeFileID, "", ""}, 204, trackerCall{"RemoveFile", []any{m, fakeFileID}}},
		{"下載附件", member, trackerRequest{"GET", "/api/tracker/files/" + fakeFileID + "/raw", "", ""}, 200, trackerCall{"OpenFile", []any{m, fakeFileID}}},
		{"通知", member, trackerRequest{"GET", "/api/tracker/notices", "", ""}, 200, trackerCall{"Notices", []any{m}}},
		{"讀到某一則為止", member, trackerRequest{"POST", "/api/tracker/notices/read", js, `{"upTo":21}`}, 204, trackerCall{"ReadNotices", []any{m, int64(1), int64(21)}}},
		{"只讀一則", member, trackerRequest{"POST", "/api/tracker/notices/read", js, `{"from":21,"upTo":21}`}, 204, trackerCall{"ReadNotices", []any{m, int64(21), int64(21)}}},
	} {
		fake.take()
		resp, body := f.do(t, tc.who, tc.req)
		if resp.StatusCode != tc.status {
			t.Errorf("%s：%d %s", tc.name, resp.StatusCode, body)
			continue
		}
		if got := fake.take(); !reflect.DeepEqual(got, []trackerCall{tc.want}) {
			t.Errorf("%s：Service 收到 %#v\n應為 %#v", tc.name, got, tc.want)
		}
	}
}

// 寫出去的 JSON 逐字比對：欄位接錯、null 與 [] 混掉，契約檢查不一定抓得到。
func TestTrackerResponses(t *testing.T) {
	f, _ := withFake(t)
	client := f.loggedIn(t, trackerMember)
	const (
		at, later = `"2026-03-04T05:06:07.000008Z"`, `"2026-03-04T06:06:07.000008Z"`
		alice     = `{"subject":"u-alice","name":"Alice"}`
		bob       = `{"subject":"u-bob","name":"Bob"}`
		carol     = `{"subject":"u-carol","name":"Carol"}`
		doing     = `{"key":"fixing","name":"修正中","category":"doing"}`
		done      = `{"key":"done","name":"完成","category":"closed"}`
		erin      = `{"subject":"u-erin","name":"Erin"}`
		person    = `{"rev":5,"subject":"u-bob","name":"小波","account":"bob","role":"pm","active":true,"lastSeen":` + later + `}`
		rowFields = `"id":7,"kind":"bug","state":` + doing + `,"turn":{"seat":"assignee","who":` + bob + `,"mine":true},"title":"標題","rank":"S","priority":"high","project":"專案","milestone":"里程碑","due":"2026-04-05","reporter":` + alice + `,"assignee":` + bob + `,"reviewer":` + carol + `,"updated":` + later
		row       = `{` + rowFields + `}`
		bareRow   = `{"id":8,"kind":"task","state":` + done + `,"turn":null,"title":"空的","rank":"","priority":"","project":"","milestone":"","due":null,"reporter":` + alice + `,"assignee":null,"reviewer":null,"updated":` + at + `}`
		event     = `{"id":11,"at":` + at + `,"actor":` + bob + `,"kind":"moved","note":"理由","action":"開始修正","from":"待修正","to":"修正中","changes":[{"field":"title","before":"舊","after":"新"},{"field":"rank","before":"A","after":"S"},{"field":"assignee","before":"","after":"Bob"}],"mentions":[{"at":3,"length":6,"person":` + carol + `},{"at":12,"length":5,"person":` + erin + `}],"link":8}`
		file      = `{"id":"` + fakeFileID + `","name":"a.png","type":"image/png","size":10,"addedBy":` + alice + `,"added":` + at + `,"removable":true}`
		ticket    = `{` + rowFields + `,"rev":3,"body":"內文","steps":"步驟","actual":"實際","expected":"預期","acceptance":"條件","foundVersion":"1.0","fixedVersion":"1.1","created":` + at + `,"closed":null,"sender":` + erin + `,"editable":["title","due"],"actions":[{"key":"submit","name":"送驗","to":{"key":"review","name":"待驗收","category":"review"},"needs":["fixedVersion","note"]},{"key":"stop","name":"暫停","to":{"key":"todo","name":"待處理","category":"todo"},"needs":[]}],"files":[` + file + `],"events":[` + event + `],"links":[{"id":8,"kind":"task","title":"空的","state":` + done + `}]}`
		bare      = `{"id":8,"kind":"task","state":` + done + `,"turn":null,"title":"空的","rank":"","priority":"","project":"","milestone":"","due":null,"reporter":` + alice + `,"assignee":null,"reviewer":null,"updated":` + at + `,"rev":1,"body":"","steps":"","actual":"","expected":"","acceptance":"","foundVersion":"","fixedVersion":"","created":` + at + `,"closed":` + later + `,"sender":null,"editable":[],"actions":[],"files":[],"events":[],"links":[]}`
	)
	requests := trackerRequests(t)
	for pattern, want := range map[string]string{
		"GET /api/tracker/me":                             `{"person":` + person + `,"manager":true,"canManagePeople":false,"unread":4}`,
		"GET /api/tracker/flow":                           `{"kinds":[{"kind":"bug","name":"Bug","reviewerRoles":["qa"],"createFields":["title","steps"],"createNeeds":["rank"],"states":[` + doing + `,` + done + `]},{"kind":"task","name":"工作任務","reviewerRoles":[],"createFields":[],"createNeeds":[],"states":[]}]}`,
		"GET /api/tracker/people":                         `{"people":[` + person + `,{"rev":1,"subject":"u-dan","name":"dan","account":"dan","role":"member","active":false,"lastSeen":` + at + `}]}`,
		"PUT /api/tracker/people":                         person,
		"GET /api/tracker/home":                           `{"mine":[{` + rowFields + `,"handoff":"還會發生","unread":true}],"review":[` + strings.TrimSuffix(bareRow, "}") + `,"handoff":"","unread":false}],"waiting":[]}`,
		"GET /api/tracker/counts":                         `{"open":31,"review":12,"late":3,"severe":4}`,
		"GET /api/tracker/tickets":                        `{"tickets":[` + row + `,` + bareRow + `],"next":"游標"}`,
		"POST /api/tracker/tickets":                       ticket,
		"GET /api/tracker/tickets/{id}":                   ticket,
		"PATCH /api/tracker/tickets/{id}":                 ticket,
		"POST /api/tracker/tickets/{id}/actions/{action}": ticket,
		"POST /api/tracker/tickets/{id}/comments":         event,
		"PUT /api/tracker/tickets/{id}/links/{other}":     ticket,
		"DELETE /api/tracker/tickets/{id}/links/{other}":  ticket,
		"POST /api/tracker/tickets/{id}/files":            file,
		"GET /api/tracker/notices":                        `{"unread":9,"notices":[{"id":21,"reason":"turn","read":true,"ticket":7,"title":"標題","event":` + event + `,"daily":null}]}`,
	} {
		resp, body := f.do(t, client, requests[pattern])
		var got, exp any
		if err := json.Unmarshal([]byte(want), &exp); err != nil {
			t.Fatalf("%s 的期望值寫錯：%v", pattern, err)
		}
		if decode(t, body, &got); !reflect.DeepEqual(got, exp) {
			t.Errorf("%s：\n實際 %s\n應為 %s", pattern, body, want)
		}
		if resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s：Cache-Control %q", pattern, resp.Header.Get("Cache-Control"))
		}
	}
	for path, want := range map[string]string{"/api/tracker/tickets/8": bare, "/api/tracker/tickets?after=x": `{"tickets":[` + row + `,` + bareRow + `],"next":null}`} {
		_, body := f.get(t, client, "GET", path)
		var got, exp any
		decode(t, want, &exp)
		if decode(t, body, &got); !reflect.DeepEqual(got, exp) {
			t.Errorf("%s：\n實際 %s\n應為 %s", path, body, want)
		}
	}
	resp, _ := f.do(t, client, requests["POST /api/tracker/tickets"])
	if loc := resp.Header.Get("Location"); loc != "/api/tracker/tickets/7" {
		t.Errorf("開單的 Location %q", loc)
	}
}

// 形狀不對的本文在進 Service 之前就擋掉。
func TestTrackerRefusesBadBodies(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	const (
		people   = "PUT /api/tracker/people"
		create   = "POST /api/tracker/tickets"
		edit     = "PATCH /api/tracker/tickets/{id}"
		act      = "POST /api/tracker/tickets/{id}/actions/{action}"
		comments = "POST /api/tracker/tickets/{id}/comments"
		read     = "POST /api/tracker/notices/read"
		opened   = "POST /api/tracker/tickets/{id}/read"
	)
	requests := trackerRequests(t)
	person := `{"rev":5,"subject":"u","role":"qa","displayName":"","active":true`
	for _, tc := range []struct {
		route, body string
		invalid     []string // 指得出哪些欄位時
	}{
		{people, ``, nil}, {people, `null`, nil}, {people, `[]`, nil}, {people, `"x"`, nil}, {people, `{`, nil},
		{people, person + `}}`, nil}, {people, person + `}{}`, nil}, {people, person + `,"admin":true}`, nil},
		{people, `{"rev":5,"subject":"u","role":"qa","displayName":""}`, nil},
		{people, `{"rev":5,"subject":"u","role":"qa","displayName":"","active":null}`, nil},
		{people, `{"rev":5,"subject":"u","role":"qa","displayName":"","active":"yes"}`, nil},
		{people, `{"rev":5,"Subject":"u","role":"qa","displayName":"","active":true}`, nil},
		{people, `{"subject":"u","role":"qa","displayName":"","active":true}`, nil},
		{people, `{"rev":0,"subject":"u","role":"qa","displayName":"","active":true}`, nil},
		{people, `{"rev":null,"subject":"u","role":"qa","displayName":"","active":true}`, nil},
		{create, `{"kind":"bug"}`, nil}, {create, `{"fields":{}}`, nil}, {create, `{"kind":1,"fields":{}}`, nil},
		{create, `{"kind":"bug","fields":null}`, nil}, {create, `{"kind":"bug","fields":[]}`, nil},
		{create, `{"kind":"bug","fields":{},"reporter":"u-x"}`, nil},
		{create, `{"kind":"bug","fields":{},"key":7}`, nil}, {create, `{"kind":"bug","fields":{},"key":null}`, nil},
		{create, `{"kind":"bug","fields":{"state":"done"}}`, nil},
		{create, `{"kind":"bug","fields":{"Title":"t"}}`, nil},
		{create, `{"kind":"bug","fields":{"title":null}}`, []string{"title"}},
		{create, `{"kind":"bug","fields":{"due":20260101,"title":1,"body":"ok","rank":{}}}`, []string{"title", "rank", "due"}},
		{edit, `{"fields":{},"note":"n"}`, nil}, {edit, `{"rev":3,"note":"n"}`, nil}, {edit, `{"rev":3,"fields":{}}`, nil},
		{edit, `{"rev":0,"fields":{},"note":"n"}`, nil}, {edit, `{"rev":-1,"fields":{},"note":"n"}`, nil},
		{edit, `{"rev":1.5,"fields":{},"note":"n"}`, nil}, {edit, `{"rev":"3","fields":{},"note":"n"}`, nil},
		{edit, `{"REV":3,"fields":{},"note":"n"}`, nil},
		{act, `{}`, nil}, {act, `{"rev":0}`, nil}, {act, `{"rev":1,"note":null}`, nil}, {act, `{"rev":1,"fields":null}`, nil},
		{act, `{"rev":1,"to":"done"}`, nil},
		{comments, `{}`, nil}, {comments, `{"text":null}`, nil}, {comments, `{"text":["a"]}`, nil}, {comments, `{"text":"a","actor":"u-x"}`, nil},
		{comments, `{"text":"@a","mentions":null}`, nil}, {comments, `{"text":"@a","mentions":{}}`, nil}, {comments, `{"text":"@a","mentions":["u-a"]}`, nil},
		{comments, `{"text":"@a","mentions":[{"at":0,"length":2}]}`, nil}, {comments, `{"text":"@a","mentions":[{"at":0,"length":2,"person":null}]}`, nil},
		{comments, `{"text":"@a","mentions":[{"at":0,"length":2,"person":"u-a","name":"a"}]}`, nil},
		{comments, `{"text":"@a","mentions":[{"at":0,"Length":2,"person":"u-a"}]}`, nil},
		{comments, `{"text":"@a","mentions":[{"at":0.5,"length":2,"person":"u-a"}]}`, nil},
		{comments, `{"text":"@a","mentions":[{"at":99999999999999999999,"length":2,"person":"u-a"}]}`, nil},
		{act, `{"rev":1,"note":"@a","mentions":[null]}`, nil}, {edit, `{"rev":3,"fields":{},"note":"@a","mentions":[]}`, nil},
		{read, `{}`, nil}, {read, `{"upTo":0}`, nil}, {read, `{"upTo":"9"}`, nil}, {read, `{"upTo":1,"all":true}`, nil},
		{read, `{"from":0,"upTo":1}`, nil}, {read, `{"from":null,"upTo":1}`, nil}, {read, `{"from":1}`, nil},
		{opened, `{}`, nil}, {opened, `{"upTo":0}`, nil}, {opened, `{"upTo":null}`, nil}, {opened, `{"upTo":"9"}`, nil}, {opened, `{"from":1,"upTo":1}`, nil},
	} {
		r := requests[tc.route]
		r.body = tc.body
		fake.take()
		resp, body := f.send(t, client, r.method, r.path, r.contentType, strings.NewReader(r.body))
		if got, want := problemOf(t, resp, body), (problemResp{Status: 422, Reason: "invalid", Invalid: tc.invalid}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s：%+v", tc.route, tc.body, got)
		}
		if calls := fake.take(); len(calls) != 0 {
			t.Errorf("%s %s：不該叫到 Service：%+v", tc.route, tc.body, calls)
		}
	}
	// 太大的本文。
	for _, route := range []string{people, create, edit, act, comments, read, opened} {
		r := requests[route]
		r.body = `{"x":"` + strings.Repeat("a", maxTrackerBody) + `"}`
		resp, body := f.do(t, client, r)
		if got := problemOf(t, resp, body); got.Status != 413 || got.Reason != "" {
			t.Errorf("%s 太大：%+v", route, got)
		}
		if calls := fake.take(); len(calls) != 0 {
			t.Errorf("%s 太大：不該叫到 Service", route)
		}
	}
}

// 欄位全部填到上限、每個字都寫成跳脫序列，仍在本文上限內。
func TestTrackerLongestTicketFits(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	var fields []string
	for _, field := range tracker.Fields() {
		fields = append(fields, `"`+string(field)+`":"`+strings.Repeat(`\ud842\udfb7`, field.MaxLen())+`"`)
	}
	body := `{"rev":1,"fields":{` + strings.Join(fields, ",") + `},"note":"` + strings.Repeat(`\ud842\udfb7`, tracker.MaxNote) + `"}`
	resp, got := f.send(t, client, "PATCH", "/api/tracker/tickets/7", "application/json", strings.NewReader(body))
	if resp.StatusCode != 200 || len(fake.take()) != 1 {
		t.Errorf("%d 位元組：%d %s", len(body), resp.StatusCode, got)
	}
}

// 查詢參數的長度上限照契約的 maxLength：契約改了、這裡沒跟就紅。
func TestTrackerQueryLimits(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	checked := 0
	for _, p := range loadTrackerContract(t).Paths.Value("/api/tracker/tickets").Get.Parameters {
		max := p.Value.Schema.Value.MaxLength
		if max == nil {
			continue
		}
		checked++
		for length, want := range map[int]int{int(*max): 200, int(*max) + 1: 422} {
			fake.take()
			resp, body := f.get(t, client, "GET", "/api/tracker/tickets?"+p.Value.Name+"="+strings.Repeat("%E5%AD%97", length))
			if resp.StatusCode != want {
				t.Errorf("%s 長 %d：%d %s", p.Value.Name, length, resp.StatusCode, body)
			}
			if calls := len(fake.take()); (calls == 1) != (want == 200) {
				t.Errorf("%s 長 %d：Service 被叫 %d 次", p.Value.Name, length, calls)
			}
		}
	}
	if checked == 0 {
		t.Fatal("契約沒有任何帶 maxLength 的查詢參數")
	}
}

// 路徑上寫法不對的編號、動作、附件代號，就是不存在的東西。
func TestTrackerRefusesBadPaths(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	const js = "application/json"
	var requests []trackerRequest
	for _, id := range []string{"0", "01", "+1", "-1", "1.0", "x", "99999999999999999999", "%201"} {
		base := "/api/tracker/tickets/" + id
		requests = append(requests,
			trackerRequest{"GET", base, "", ""},
			trackerRequest{"PATCH", base, js, `{"rev":1,"fields":{},"note":"n"}`},
			trackerRequest{"POST", base + "/actions/submit", js, `{"rev":1}`},
			trackerRequest{"POST", base + "/comments", js, `{"text":"x"}`},
			trackerRequest{"POST", base + "/read", js, `{"upTo":1}`},
			trackerRequest{"POST", base + "/files", js, ``},
			trackerRequest{"PUT", base + "/links/7", "", ""},
			trackerRequest{"DELETE", "/api/tracker/tickets/7/links/" + id, "", ""})
	}
	for _, action := range []string{"Submit", "1st", "_x", "a-b", strings.Repeat("a", 41)} {
		requests = append(requests, trackerRequest{"POST", "/api/tracker/tickets/7/actions/" + action, js, `{"rev":1}`})
	}
	for _, file := range []string{"x", fakeFileID[1:], fakeFileID + "a", fakeFileID[1:] + ".", "%2e%2e" + fakeFileID[6:]} {
		requests = append(requests,
			trackerRequest{"DELETE", "/api/tracker/files/" + file, "", ""},
			trackerRequest{"GET", "/api/tracker/files/" + file + "/raw", "", ""})
	}
	for _, r := range requests {
		resp, body := f.do(t, client, r)
		if got := problemOf(t, resp, body); got.Status != 404 || got.Reason != "" || got.Detail != "" {
			t.Errorf("%s %s：%+v", r.method, r.path, got)
		}
		if calls := fake.take(); len(calls) != 0 {
			t.Errorf("%s %s：不該叫到 Service：%+v", r.method, r.path, calls)
		}
	}
}

// 別的網站發出的寫入一律 403、讀取一律像不存在，都到不了 Service。
func TestTrackerRefusesOtherSites(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	str := func(s string) *string { return &s }
	writes := 0
	for pattern, r := range trackerRequests(t) {
		if r.method != "GET" {
			writes++
			for name, origin := range map[string]*string{"缺 Origin": nil, "別的網站": str("https://evil.example"), "null": str("null")} {
				if resp := f.rawSend(t, client, r.method, r.path, origin); resp.StatusCode != http.StatusForbidden {
					t.Errorf("%s %s：%d", pattern, name, resp.StatusCode)
				}
			}
			if resp, _ := f.withHeader(t, client, r.method, r.path, map[string]string{"Sec-Fetch-Site": "cross-site"}); resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s cross-site：%d", pattern, resp.StatusCode)
			}
			continue
		}
		for _, site := range []string{"cross-site", "same-site"} {
			if resp, _ := f.withHeader(t, client, "GET", r.path, map[string]string{"Sec-Fetch-Site": site}); resp.StatusCode != http.StatusNotFound {
				t.Errorf("%s %s：%d", pattern, site, resp.StatusCode)
			}
		}
	}
	if writes == 0 {
		t.Fatal("沒有任何寫入路由")
	}
	if calls := fake.take(); len(calls) != 0 {
		t.Errorf("別的網站的請求到了 Service：%+v", calls)
	}
}

func TestTrackerUpload(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	const path = "/api/tracker/tickets/7/files"
	post := func(body *bytes.Buffer, contentType string) (int, problemResp, []trackerCall) {
		t.Helper()
		fake.take()
		resp, got := f.send(t, client, "POST", path, contentType, body)
		var p problemResp
		if resp.StatusCode != http.StatusCreated {
			p = problemOf(t, resp, got)
		}
		return resp.StatusCode, p, fake.take()
	}
	// 剛好到上限：整份原樣交給 Service。
	full := strings.Repeat("a", tracker.MaxFileBytes)
	status, _, calls := post(multipartBody(t, nil, "大.png", full))
	if status != 201 || len(calls) != 1 || calls[0].Args[2] != "大.png" || !bytes.Equal(calls[0].Args[3].([]byte), []byte(full)) {
		t.Errorf("剛好 8 MiB：%d，%d 次呼叫", status, len(calls))
	}
	for name, size := range map[string]int{"多一個位元組": tracker.MaxFileBytes + 1, "超過整個請求的上限": tracker.MaxFileBytes + 2*formOverhead} {
		status, p, calls := post(multipartBody(t, nil, "a.png", strings.Repeat("a", size)))
		if status != 413 || p.Reason != "" || len(calls) != 0 {
			t.Errorf("%s：%d %+v，%d 次呼叫", name, status, p, len(calls))
		}
	}
	// 上傳時自稱的名字與類型不決定是什麼檔案：內容原樣交給 Service，由它看內容（這裡的假服務照劇本拒絕）。
	fake.failWith(tracker.ErrFileType)
	status, p, calls := post(multipartBody(t, nil, "innocent.png", "<html><script>alert(1)</script>"))
	if status != 415 || p.Reason != "" || len(calls) != 1 || string(calls[0].Args[3].([]byte)) != "<html><script>alert(1)</script>" {
		t.Errorf("假冒副檔名：%d %+v %+v", status, p, calls)
	}
	fake.failWith(nil)
	// 檔名帶路徑：只留最後一段。
	if _, _, calls := post(multipartBody(t, nil, "../../etc/a.png", "x")); len(calls) != 1 || calls[0].Args[2] != "a.png" {
		t.Errorf("帶路徑的檔名：%+v", calls)
	}

	two, twoType := multipartBody(t, nil, "a.png", "x")
	boundary := strings.TrimPrefix(twoType, "multipart/form-data; boundary=")
	part, _, _ := strings.Cut(two.String(), "\r\n--"+boundary+"--")
	doubled := bytes.NewBufferString(part + "\r\n" + two.String())
	noFile, noFileType := multipartBody(t, nil, "", "")
	extra, extraType := multipartBody(t, []formField{{"type", "image/png"}}, "a.png", "x")
	cut, cutType := multipartBody(t, nil, "a.png", "x")
	cut.Truncate(cut.Len() - 20)
	for name, tc := range map[string]struct {
		body *bytes.Buffer
		ct   string
	}{
		"兩個檔案":        {doubled, twoType},
		"沒有檔案":        {noFile, noFileType},
		"多一個欄位":       {extra, extraType},
		"表單被截斷":       {cut, cutType},
		"不是表單":        {bytes.NewBufferString(`{"file":"x"}`), "application/json"},
		"mixed 不是表單":  {bytes.NewBufferString("x"), "multipart/mixed; boundary=b"},
		"沒有 boundary": {bytes.NewBufferString("x"), "multipart/form-data"},
	} {
		status, p, calls := post(tc.body, tc.ct)
		if status != 422 || p.Reason != "invalid" || len(calls) != 0 {
			t.Errorf("%s：%d %+v %+v", name, status, p, calls)
		}
	}
}

func TestTrackerDownload(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	const path = "/api/tracker/files/" + fakeFileID + "/raw"
	// 類型照 Service 說的，不照檔名猜。
	fake.fileName, fake.fileType = "看起來像網頁.html", "video/mp4"
	resp, body := f.get(t, client, "GET", path)
	if resp.StatusCode != 200 || body != "0123456789" {
		t.Fatalf("整份：%d %q", resp.StatusCode, body)
	}
	for header, want := range map[string]string{
		"Content-Type":            "video/mp4",
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "sandbox",
		"Cache-Control":           "private, no-store",
		"Accept-Ranges":           "bytes",
		"Content-Disposition":     "inline; filename*=UTF-8''" + encodeFilename("看起來像網頁.html"),
	} {
		if got := resp.Header.Get(header); got != want {
			t.Errorf("%s 是 %q，應為 %q", header, got, want)
		}
	}
	for name, tc := range map[string]struct {
		headers      map[string]string
		status       int
		body, ranges string
	}{
		"一段":   {map[string]string{"Range": "bytes=2-4"}, 206, "234", "bytes 2-4/10"},
		"到結尾":  {map[string]string{"Range": "bytes=7-"}, 206, "789", "bytes 7-9/10"},
		"最後幾個": {map[string]string{"Range": "bytes=-3"}, 206, "789", "bytes 7-9/10"},
		"很多段":  {map[string]string{"Range": "bytes=0-1,3-4"}, 200, "0123456789", ""},
		// 不做條件請求：帶了也照常回。
		"If-None-Match": {map[string]string{"If-None-Match": "*"}, 200, "0123456789", ""},
		"If-Match":      {map[string]string{"If-Match": `"x"`}, 200, "0123456789", ""},
		"If-Range":      {map[string]string{"Range": "bytes=2-4", "If-Range": `"x"`}, 206, "234", "bytes 2-4/10"},
	} {
		resp, body := f.withHeader(t, client, "GET", path, tc.headers)
		if resp.StatusCode != tc.status || body != tc.body || resp.Header.Get("Content-Range") != tc.ranges {
			t.Errorf("%s：%d %q %q", name, resp.StatusCode, body, resp.Header.Get("Content-Range"))
		}
		if resp.Header.Get("Content-Type") != "video/mp4" || resp.Header.Get("Content-Security-Policy") != "sandbox" || resp.Header.Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s 的標頭：%v", name, resp.Header)
		}
	}
	for _, bad := range []string{"bytes=10-", "bytes=abc"} {
		resp, body := f.withHeader(t, client, "GET", path, map[string]string{"Range": bad})
		if got := problemOf(t, resp, body); got.Status != 416 || strings.Contains(body, "invalid range") {
			t.Errorf("%s：%+v %s", bad, got, body)
		}
		if resp.Header.Get("Content-Disposition") != "" {
			t.Errorf("%s：拒絕不該帶檔名", bad)
		}
	}
}
