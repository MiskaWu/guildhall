package server

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"guildhall/internal/tracker"
)

// 日報接口：假服務照劇本回答，驗「傳進去的對不對、寫出來的對不對」。每條路由的登入、群組、契約由工單共用的測試表一起驗。

const dailyBody = `{"day":"2026-03-02","rev":4,"submit":true,"attendance":"no_meeting","health":"risk","yesterday":"昨","plan":"今","blockers":"阻","helper":"u-bob","tickets":[7,8]}`

var _ tracker.DailyService = (*fakeTracker)(nil)

func fakeDaily() tracker.DailyView {
	return tracker.DailyView{
		Daily: tracker.Daily{ID: 99, Rev: 5, Author: "u-alice", Day: "2026-03-02", Submitted: fakeAt, Updated: fakeLater,
			DailyValues: tracker.DailyValues{Attendance: tracker.NoMeeting, Health: tracker.AtRisk, Yesterday: "昨", Plan: "今", Blockers: "阻", Helper: "u-bob", Tickets: []int64{7}}},
		Helping: fakeBob, Linked: []tracker.TicketRef{{ID: 7, Kind: tracker.Bug, Title: "標題", State: fakeDoing}},
	}
}

// fakeDraft 是什麼都還沒寫的草稿：可以是 null 的全部是 null。
func fakeDraft() tracker.DailyView {
	return tracker.DailyView{Daily: tracker.Daily{Rev: 1, Author: "u-alice", Day: "2026-03-01", Updated: fakeAt,
		DailyValues: tracker.DailyValues{Attendance: tracker.Present, Health: tracker.Normal}}}
}

func (f *fakeTracker) MyDaily(_ context.Context, v tracker.Visitor, before string) (tracker.MyDaily, error) {
	mine := fakeDaily()
	out := tracker.MyDaily{Today: "2026-03-02", Mine: &mine, Past: []tracker.DailyView{fakeDraft()}, Next: "2026-03-01"}
	if before != "" {
		out = tracker.MyDaily{Today: "2026-03-02"}
	}
	return out, f.called("MyDaily", v, before)
}

func (f *fakeTracker) SaveDaily(_ context.Context, v tracker.Visitor, s tracker.DailySave) (tracker.DailyView, error) {
	return fakeDaily(), f.called("SaveDaily", v, s)
}

func (f *fakeTracker) TeamDaily(_ context.Context, v tracker.Visitor, day string) (tracker.TeamDaily, error) {
	d := fakeDaily()
	return tracker.TeamDaily{Day: "2026-03-01", Today: "2026-03-02", People: []tracker.TeamDailyEntry{
		{Who: fakeAlice, Expected: true, Daily: &d}, {Who: fakeBob},
	}}, f.called("TeamDaily", v, day)
}

func TestDailyWire(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	me := tracker.Visitor{Subject: "u-m", Account: "Mei"}
	const report = `{"day":"2026-03-02","rev":5,"attendance":"no_meeting","health":"risk","yesterday":"昨","plan":"今","blockers":"阻",
		"helper":{"subject":"u-bob","name":"Bob"},"tickets":[{"id":7,"kind":"bug","title":"標題","state":{"key":"fixing","name":"修正中","category":"doing"}}],
		"submitted":"2026-03-04T05:06:07.000008Z","updated":"2026-03-04T06:06:07.000008Z"}`
	const draft = `{"day":"2026-03-01","rev":1,"attendance":"present","health":"normal","yesterday":"","plan":"","blockers":"","helper":null,"tickets":[],
		"submitted":null,"updated":"2026-03-04T05:06:07.000008Z"}`
	for _, tc := range []struct {
		method, path, body string
		call               trackerCall
		want               string
	}{
		{"GET", "/api/tracker/daily", "", trackerCall{"MyDaily", []any{me, ""}}, `{"today":"2026-03-02","mine":` + report + `,"past":[` + draft + `],"next":"2026-03-01"}`},
		{"GET", "/api/tracker/daily?before=2026-02-01", "", trackerCall{"MyDaily", []any{me, "2026-02-01"}}, `{"today":"2026-03-02","mine":null,"past":[],"next":null}`},
		{"GET", "/api/tracker/daily/team?day=2026-03-01", "", trackerCall{"TeamDaily", []any{me, "2026-03-01"}},
			`{"day":"2026-03-01","today":"2026-03-02","people":[{"who":{"subject":"u-alice","name":"Alice"},"expected":true,"daily":` + report + `},{"who":{"subject":"u-bob","name":"Bob"},"expected":false,"daily":null}]}`},
		{"PUT", "/api/tracker/daily", dailyBody, trackerCall{"SaveDaily", []any{me, tracker.DailySave{Day: "2026-03-02", Rev: 4, Submit: true,
			DailyValues: tracker.DailyValues{Attendance: tracker.NoMeeting, Health: tracker.AtRisk, Yesterday: "昨", Plan: "今", Blockers: "阻", Helper: "u-bob", Tickets: []int64{7, 8}}}}}, report},
	} {
		fake.take()
		resp, body := f.do(t, client, trackerRequest{tc.method, tc.path, "application/json", tc.body})
		if resp.StatusCode != 200 {
			t.Errorf("%s %s 回 %d %s", tc.method, tc.path, resp.StatusCode, body)
			continue
		}
		var got, want any
		if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
			t.Fatal(err)
		}
		decode(t, body, &got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s\n回 %s\n要 %s", tc.method, tc.path, body, tc.want)
		}
		if calls := fake.take(); len(calls) != 1 || !reflect.DeepEqual(calls[0], tc.call) {
			t.Errorf("%s %s 呼叫了 %+v，要 %+v", tc.method, tc.path, calls, tc.call)
		}
	}
}

// 缺一項、多一項、型別不對、rev 是負的：不到 Service 就拒絕。
func TestDailyRefusesOtherBodies(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	var whole map[string]any
	if err := json.Unmarshal([]byte(dailyBody), &whole); err != nil {
		t.Fatal(err)
	}
	bodies := []string{`{}`, `[]`, strings.Replace(dailyBody, `"rev":4`, `"rev":-1`, 1), strings.Replace(dailyBody, `"rev":4`, `"rev":4,"author":"u-bob"`, 1),
		strings.Replace(dailyBody, `true`, `"yes"`, 1), strings.Replace(dailyBody, `[7,8]`, `["7"]`, 1), strings.Replace(dailyBody, `[7,8]`, `null`, 1)}
	for name := range whole {
		less := map[string]any{}
		for k, v := range whole {
			if k != name {
				less[k] = v
			}
		}
		raw, _ := json.Marshal(less)
		bodies = append(bodies, string(raw))
	}
	for _, b := range bodies {
		resp, body := f.do(t, client, trackerRequest{"PUT", "/api/tracker/daily", "application/json", b})
		if p := problemOf(t, resp, body); p.Status != 422 || p.Reason != "invalid" {
			t.Errorf("%s 回 %d %s", b, resp.StatusCode, body)
		}
	}
	if calls := fake.take(); len(calls) != 0 {
		t.Errorf("到了 Service：%+v", calls)
	}
}

func TestDailyRefusals(t *testing.T) {
	f, fake := withFake(t)
	client := f.loggedIn(t, trackerMember)
	for _, tc := range []struct {
		err    error
		status int
		reason string
		daily  []string
	}{
		{tracker.ErrNotToday, 409, "not_today", nil},
		{&tracker.DailyError{Err: tracker.ErrMissing, Fields: []tracker.DailyField{tracker.DailyPlan, tracker.DailyBlockers}}, 422, "missing", []string{"plan", "blockers"}},
		{&tracker.DailyError{Err: tracker.ErrInvalid, Fields: []tracker.DailyField{tracker.DailyHelper}}, 422, "invalid", []string{"helper"}},
	} {
		fake.failWith(tc.err)
		for _, r := range []trackerRequest{{"PUT", "/api/tracker/daily", "application/json", dailyBody}, {"GET", "/api/tracker/daily", "", ""}, {"GET", "/api/tracker/daily/team", "", ""}} {
			resp, body := f.do(t, client, r)
			p := problemOf(t, resp, body)
			var got struct{ Daily []string }
			decode(t, body, &got)
			if p.Status != tc.status || p.Reason != tc.reason || !slices.Equal(got.Daily, tc.daily) {
				t.Errorf("%v：%s %s 回 %s", tc.err, r.method, r.path, body)
			}
		}
	}
}

// 日報的通知沒有工單：ticket 與 event 是 null，daily 說是誰的哪一天。
func TestDailyNoticeWire(t *testing.T) {
	n := tracker.Notice{ID: 3, Reason: tracker.ReasonHelp, Daily: &tracker.DailyNotice{Author: "u-alice", Day: "2026-03-02", At: fakeAt}, By: fakeAlice}
	raw, err := json.Marshal(toTrackerNotice(n))
	want := `{"id":3,"reason":"help","read":false,"ticket":null,"title":"","event":null,"daily":{"author":{"subject":"u-alice","name":"Alice"},"day":"2026-03-02","at":"2026-03-04T05:06:07.000008Z"}}`
	if err != nil || string(raw) != want {
		t.Errorf("寫成 %s\n要是 %s", raw, want)
	}
}
