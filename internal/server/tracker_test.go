package server

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"guildhall/internal/tracker"
)

func trackerRoutes(f *fixture) []string {
	var out []string
	for _, r := range f.srv.Routes() {
		if strings.Contains(r.Pattern, "/api/tracker/") {
			out = append(out, r.Pattern)
		}
	}
	return out
}

func trackerProbe(pattern string) (method, path string) {
	method, path, _ = strings.Cut(pattern, " ")
	return method, strings.NewReplacer("{id}", "1", "{other}", "2", "{action}", "pass", "{file}", strings.Repeat("f", 22)).Replace(path)
}

// 誰能用：群組的成員與網站管理者。其他人、以及沒開這個功能的網站，每一條路由都和不存在的路徑回得一模一樣。
func TestTrackerIsNotThereForOthers(t *testing.T) {
	member := map[string]any{"sub": "m", "name": "M", "groups": []string{"everyone"}}
	outsider := map[string]any{"sub": "o", "name": "O", "groups": []string{"planning"}}
	admin := map[string]any{"sub": "a", "name": "A", "groups": []string{"admins"}}
	on, fake := withFake(t)
	off := newFixture(t)
	routes := trackerRoutes(on)
	if len(routes) == 0 || len(trackerRoutes(off)) != 0 {
		t.Fatalf("開的時候要有路由（%d 條），沒開的時候不能有（%v）", len(routes), trackerRoutes(off))
	}
	for name, tc := range map[string]struct {
		f      *fixture
		claims map[string]any
		can    bool
	}{
		"成員": {on, member, true}, "網站管理者": {on, admin, true}, "別組的人": {on, outsider, false},
		"沒開，成員": {off, member, false}, "沒開，網站管理者": {off, admin, false},
	} {
		c := tc.f.loggedIn(t, tc.claims)
		if _, me := tc.f.get(t, c, "GET", "/api/me"); strings.Contains(me, `"tracker":true`) != tc.can || strings.Contains(me, `"tracker":false`) == tc.can {
			t.Errorf("%s：/api/me 是 %s", name, me)
		}
		fake.take()
		for _, r := range routes {
			method, path := trackerProbe(r)
			resp, body := tc.f.get(t, c, method, path)
			nope, want := tc.f.get(t, c, method, "/api/nope")
			if hidden := resp.StatusCode == nope.StatusCode && body == want; hidden == tc.can {
				t.Errorf("%s：%s 回 %d %s", name, r, resp.StatusCode, body)
			}
			if resp, _ := tc.f.get(t, anon(), method, path); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s：%s 沒登入回 %d", name, r, resp.StatusCode)
			}
		}
		if calls := fake.take(); !tc.can && len(calls) != 0 {
			t.Errorf("%s：不能用的人到了 Service：%+v", name, calls)
		}
	}
}

// 設定裡群組寫錯，讀設定時就拒絕；流程檔要到開服務時才讀，因為同一份設定也給用不到工單的指令。
func TestTrackerConfigRules(t *testing.T) {
	dir := t.TempDir()
	flow, err := os.ReadFile(filepath.Join("..", "tracker", "default_flow.json"))
	if err != nil {
		t.Fatal(err)
	}
	good, bad := filepath.Join(dir, "flow.json"), filepath.Join(dir, "bad.json")
	write(t, good, string(flow))
	write(t, bad, strings.Replace(string(flow), `"kinds"`, `"kind"`, 1))
	f := newSecretFixture(t)
	yaml := func(block string) []byte {
		return []byte(f.yaml("http://localhost:8080", "memory", "", "") + block)
	}
	for name, block := range map[string]string{
		"內建流程":   "tracker: {groups: [x/everyone]}\n",
		"自己的流程檔": "tracker: {groups: [x/everyone, x/qa], flow_file: '" + good + "'}\n",
	} {
		c, err := ParseConfig(yaml(block))
		if err != nil || c.Tracker == nil || c.Tracker.Groups[0] != "x/everyone" {
			t.Errorf("「%s」應通過：%+v %v", name, c.Tracker, err)
			continue
		}
		if s, err := OpenStorage(t.Context(), c, slog.New(slog.DiscardHandler)); err != nil || s.Tracker == nil {
			t.Errorf("「%s」要開得起來：%v", name, err)
		}
	}
	if c, err := ParseConfig(yaml("")); err != nil || c.Tracker != nil {
		t.Errorf("沒寫 tracker 就是沒開：%+v %v", c.Tracker, err)
	}
	for name, tc := range map[string]struct{ block, want string }{
		"沒寫群組":   {"tracker: {flow_file: '" + good + "'}\n", "tracker.groups"},
		"群組是空字串": {"tracker: {groups: ['']}\n", "tracker.groups[0]"},
		"群組重複":   {"tracker: {groups: [a, a]}\n", "重複"},
		"鍵打錯字":   {"tracker: {group: [a]}\n", "group"},
	} {
		if _, err := ParseConfig(yaml(tc.block)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("「%s」要拒絕啟動，而且提到 %q：%v", name, tc.want, err)
		}
	}
	for name, tc := range map[string]struct{ file, want string }{
		"流程檔不存在": {"/nonexistent/flow.json", "tracker.flow_file"},
		"流程檔寫錯":  {bad, "bad.json"},
	} {
		c, err := ParseConfig(yaml("tracker: {groups: [a], flow_file: '" + tc.file + "'}\n"))
		if err != nil {
			t.Errorf("「%s」不能擋住讀設定：%v", name, err)
			continue
		}
		// 連不上的資料庫：先說流程檔的錯，代表檢查在連線與遷移之前。
		onDatabase := c
		onDatabase.Storage, onDatabase.Database.URL = StoragePostgres, "postgres://nobody@127.0.0.1:1/none?sslmode=disable"
		onDatabase.Auth.SessionKey = strings.Repeat("k", 64)
		for storage, c := range map[string]Config{"memory": c, "postgres": onDatabase} {
			if _, err := OpenStorage(t.Context(), c, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("「%s」（%s）要拒絕啟動，而且提到 %q：%v", name, storage, tc.want, err)
			}
		}
	}
}

// 部署範本裡註解掉的 tracker，照說明拿掉「# 」之後伺服器要收；部署文件要寫怎麼開。
func TestDeployExampleTrackerBlock(t *testing.T) {
	raw, err := os.ReadFile(deployPath("config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?m)^# tracker:\n(?:#   .*\n)+`).FindString(string(raw))
	if block == "" {
		t.Fatal("範本要示範 tracker 這一段")
	}
	dir := t.TempDir()
	for name, content := range goodSecrets {
		write(t, filepath.Join(dir, name), content+"\n")
	}
	opened := strings.Replace(string(raw), block, regexp.MustCompile(`(?m)^# `).ReplaceAllString(block, ""), 1)
	cfg, err := ParseConfig([]byte(strings.ReplaceAll(opened, "/run/secrets/", dir+"/")))
	if err != nil || cfg.Tracker == nil {
		t.Fatalf("開啟之後要通過：%+v %v", cfg.Tracker, err)
	}
	readme, err := os.ReadFile(deployPath("README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Team Tracker", "tracker.groups", "flow_file"} {
		if !strings.Contains(string(readme), want) {
			t.Errorf("deploy/README.md 沒有提到 %q", want)
		}
	}
}

func loadTrackerContract(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/tracker.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("契約本身不合法: %v", err)
	}
	return doc
}

func TestTrackerRoutesMatchContract(t *testing.T) {
	var spec []string
	for path, item := range loadTrackerContract(t).Paths.Map() {
		for method := range item.Operations() {
			spec = append(spec, method+" "+path)
		}
	}
	f, _ := withFake(t)
	got := trackerRoutes(f)
	slices.Sort(spec)
	slices.Sort(got)
	if !slices.Equal(spec, got) {
		t.Errorf("契約 %v\n伺服器 %v", spec, got)
	}
}

func strs[T ~string](list []T) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = string(v)
	}
	return out
}

func itemsMax(s *openapi3.Schema) int {
	if s.MaxItems == nil {
		return -1
	}
	return int(*s.MaxItems)
}

// 契約與 internal/tracker/port.go 各寫一份的清單與上限必須相同：只改其中一邊，這裡就紅。
func TestTrackerListsMatchContract(t *testing.T) {
	schemas := loadTrackerContract(t).Components.Schemas
	property := func(schema, name string) *openapi3.Schema {
		p := schemas[schema].Value.Properties[name]
		if p == nil {
			t.Fatalf("契約沒有 %s.%s", schema, name)
		}
		return p.Value
	}
	enum := func(s *openapi3.Schema) []string {
		var out []string
		for _, v := range s.Enum {
			if v != "" {
				out = append(out, v.(string))
			}
		}
		return out
	}
	reasons := []error{tracker.ErrConflict, tracker.ErrUnavailable, tracker.ErrMissing, tracker.ErrInvalid, tracker.ErrSelfReview, tracker.ErrForbidden, tracker.ErrInactive, tracker.ErrNotToday}
	if n := len(property("Problem", "reason").Enum); n != len(reasons) {
		t.Errorf("契約有 %d 種原因，port.go 有 %d 種錯誤", n, len(reasons))
	}
	sorts := []string{}
	for _, s := range tracker.Sorts() {
		sorts = append(sorts, string(s), "-"+string(s))
	}
	for name, pair := range map[string][2][]string{
		"Scope":      {enum(schemas["Scope"].Value), strs(tracker.Scopes())},
		"Sort":       {enum(schemas["Sort"].Value), sorts},
		"Kind":       {enum(schemas["Kind"].Value), strs(tracker.Kinds())},
		"Category":   {enum(schemas["Category"].Value), strs(tracker.Categories())},
		"Role":       {enum(schemas["Role"].Value), strs(tracker.Roles())},
		"Rank":       {enum(schemas["Rank"].Value), tracker.Ranks()},
		"Field":      {enum(schemas["Field"].Value), strs(tracker.Fields())},
		"Need":       {enum(schemas["Need"].Value), strs(tracker.Needs())},
		"Turn.seat":  {enum(property("Turn", "seat")), strs(tracker.Seats())},
		"priority":   {enum(property("Fields", "priority")), tracker.Priorities()},
		"rank":       {enum(property("Fields", "rank")), tracker.Ranks()},
		"File.type":  {enum(property("File", "type")), tracker.FileTypes()},
		"Event.kind": {enum(property("Event", "kind")), strs(tracker.EventKinds())},
		"Attendance": {enum(schemas["Attendance"].Value), strs(tracker.Attendances())},
		"Health":     {enum(schemas["Health"].Value), strs(tracker.Healths())},
		"DailyField": {enum(schemas["DailyField"].Value), strs(tracker.DailyFields())},
		"Notice":     {enum(property("Notice", "reason")), strs(tracker.Reasons())},
	} {
		if !slices.Equal(pair[0], pair[1]) {
			t.Errorf("%s：契約 %v，port.go %v", name, pair[0], pair[1])
		}
	}
	for _, f := range tracker.Fields() {
		max := 0
		if m := property("Fields", string(f)).MaxLength; m != nil {
			max = int(*m)
		}
		if max != f.MaxLen() {
			t.Errorf("%s 的長度上限：契約 %d，port.go %d", f, max, f.MaxLen())
		}
	}
	for _, f := range []string{"yesterday", "plan", "blockers"} {
		if m := property("DailySave", f).MaxLength; m == nil || *m != tracker.MaxDailyText {
			t.Errorf("日報的 %s 長度上限和 daily_port.go 不同", f)
		}
	}
	if m := property("DailySave", "tickets").MaxItems; m == nil || *m != tracker.MaxDailyTickets {
		t.Error("日報能連結幾張單，契約和 daily_port.go 不同")
	}
	for name, pair := range map[string][2]int{
		"Mentions":     {itemsMax(schemas["Mentions"].Value), tracker.MaxMentions},
		"Ticket.links": {itemsMax(schemas["Ticket"].Value.AllOf[1].Value.Properties["links"].Value), tracker.MaxLinks},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s 最多幾個：契約 %d，port.go %d", name, pair[0], pair[1])
		}
	}
	if n := len(schemas["Fields"].Value.Properties); n != len(tracker.Fields()) {
		t.Errorf("契約的 Fields 有 %d 個欄位，port.go 有 %d 個", n, len(tracker.Fields()))
	}
}
