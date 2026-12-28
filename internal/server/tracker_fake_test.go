package server

import (
	"context"
	"sync"
	"testing"
	"time"

	"guildhall/internal/tracker"
)

// fakeTracker 是照劇本回答的 tracker.Service：記下每次被叫到時收到什麼，回固定的資料；err 不是 nil 就只回 err。
// 它不實作任何規則。HTTP 層只做轉換，所以要驗的只有「傳進來的對不對、寫出去的對不對」。
type fakeTracker struct {
	mu    sync.Mutex
	err   error
	calls []trackerCall

	fileType string // OpenFile 說這個檔案是什麼類型
	fileName string
	file     []byte
}

type trackerCall struct {
	Method string
	Args   []any
}

var _ tracker.Service = (*fakeTracker)(nil)

func newFakeTracker() *fakeTracker {
	return &fakeTracker{fileType: "image/png", fileName: "畫面 1.png", file: []byte("0123456789")}
}

func (f *fakeTracker) failWith(err error) { f.mu.Lock(); f.err = err; f.mu.Unlock() }

// take 回上次取走之後的呼叫。
func (f *fakeTracker) take() []trackerCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

func (f *fakeTracker) called(method string, args ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, trackerCall{method, args})
	return f.err
}

// withFake 是開了 Team Tracker、背後是假服務的伺服器；everyone 的成員能用。
func withFake(t *testing.T) (*fixture, *fakeTracker) {
	t.Helper()
	f := newFixtureWith(t, func(c *Config) {
		c.Tracker = &Tracker{Groups: []string{"everyone"}}
	})
	fake := newFakeTracker()
	f.srv.UseTracker(fake)
	f.srv.UseOverview(fake)
	f.srv.UseDaily(fake)
	return f, fake
}

var (
	fakeAt    = time.Date(2026, 3, 4, 5, 6, 7, 8000, time.UTC)
	fakeLater = fakeAt.Add(time.Hour)
	fakeAlice = tracker.Who{Subject: "u-alice", Name: "Alice"}
	fakeBob   = tracker.Who{Subject: "u-bob", Name: "Bob"}
	fakeCarol = tracker.Who{Subject: "u-carol", Name: "Carol"}
	fakeErin  = tracker.Who{Subject: "u-erin", Name: "Erin"}
	fakeDoing = tracker.State{Key: "fixing", Name: "修正中", Category: tracker.Doing}
	fakeDone  = tracker.State{Key: "done", Name: "完成", Category: tracker.Closed}
)

const fakeFileID = "AbCdEfGhIjKlMnOpQrStUv"

func fakePerson() tracker.Person {
	return tracker.Person{Rev: 5, Subject: "u-bob", Account: "bob", DisplayName: "小波", Role: tracker.PM, Active: true,
		FirstSeen: fakeAt, LastSeen: fakeLater}
}

// fakeRow 每個欄位的值都不一樣：寫出去時接錯欄位看得出來。
func fakeRow() tracker.Row {
	return tracker.Row{
		Ticket: tracker.Ticket{ID: 7, Rev: 3, Kind: tracker.Bug, State: "fixing", Reporter: "u-alice", Created: fakeAt, Updated: fakeLater,
			Values: tracker.Values{Title: "標題", Body: "內文", Steps: "步驟", Actual: "實際", Expected: "預期", Acceptance: "條件",
				Rank: "S", Priority: "high", Project: "專案", Milestone: "里程碑", FoundVersion: "1.0", FixedVersion: "1.1",
				Due: "2026-04-05", Assignee: "u-bob", Reviewer: "u-carol"}},
		State: fakeDoing, Turn: &tracker.Turn{Seat: tracker.SeatAssignee, Who: fakeBob, Mine: true},
		Reporter: fakeAlice, Assignee: fakeBob, Reviewer: fakeCarol,
	}
}

// fakeBareRow 是什麼都沒填、已經結束的單：可以是 null 的全部是 null。
func fakeBareRow() tracker.Row {
	return tracker.Row{
		Ticket: tracker.Ticket{ID: 8, Rev: 1, Kind: tracker.Task, State: "done", Reporter: "u-alice", Created: fakeAt, Updated: fakeAt,
			Closed: fakeLater, Values: tracker.Values{Title: "空的"}},
		State: fakeDone, Reporter: fakeAlice,
	}
}

func fakeEvent() tracker.EventView {
	return tracker.EventView{
		Event: tracker.Event{ID: 11, Ticket: 7, At: fakeAt, Actor: "u-bob", Kind: tracker.Moved, Note: "理由",
			Action: "開始修正", From: "待修正", To: "修正中",
			// 故意不照欄位順序寫：寫出去要照 tracker.Fields()。
			Changes:  map[tracker.Field][2]string{tracker.Assignee: {"", "Bob"}, tracker.Title: {"舊", "新"}, tracker.Rank: {"A", "S"}},
			Mentions: []tracker.Mention{{At: 3, Len: 6, Person: "u-carol"}, {At: 12, Len: 5, Person: "u-erin"}}, Link: 8},
		By: fakeBob, Mentioned: []tracker.Who{fakeCarol, fakeErin},
	}
}

func fakeFile() tracker.FileView {
	return tracker.FileView{File: tracker.File{ID: fakeFileID, Ticket: 7, Name: "a.png", Type: "image/png", Size: 10, AddedBy: "u-alice", Added: fakeAt},
		By: fakeAlice, Removable: true}
}

func fakeDetail(row tracker.Row) tracker.Detail {
	d := tracker.Detail{Row: row}
	if row.Ticket.ID == 7 {
		d.Sender = fakeErin
		d.Editable = []tracker.Field{tracker.Title, tracker.Due}
		d.Actions = []tracker.Action{
			{Key: "submit", Name: "送驗", To: tracker.State{Key: "review", Name: "待驗收", Category: tracker.Review}, Needs: []tracker.Need{"fixedVersion", tracker.Note}},
			{Key: "stop", Name: "暫停", To: tracker.State{Key: "todo", Name: "待處理", Category: tracker.Todo}},
		}
		d.Files = []tracker.FileView{fakeFile()}
		d.Events = []tracker.EventView{fakeEvent()}
		d.Links = []tracker.Link{{ID: 8, Kind: tracker.Task, Title: "空的", State: fakeDone}}
	}
	return d
}

func (f *fakeTracker) Me(_ context.Context, v tracker.Visitor) (tracker.Me, error) {
	return tracker.Me{Person: fakePerson(), CanManagePeople: false, Unread: 4}, f.called("Me", v)
}

func (f *fakeTracker) Flow(_ context.Context, v tracker.Visitor) ([]tracker.KindInfo, error) {
	return []tracker.KindInfo{
		{Kind: tracker.Bug, Name: "Bug", States: []tracker.State{fakeDoing, fakeDone}, ReviewerRoles: []tracker.Role{tracker.QA},
			CreateFields: []tracker.Field{tracker.Title, tracker.Steps}, CreateNeeds: []tracker.Need{"rank"}},
		{Kind: tracker.Task, Name: "工作任務"},
	}, f.called("Flow", v)
}

func (f *fakeTracker) People(_ context.Context, v tracker.Visitor) ([]tracker.Person, error) {
	p := fakePerson()
	p.Rev, p.Subject, p.Account, p.DisplayName, p.Role, p.Active, p.LastSeen = 1, "u-dan", "dan", "", tracker.Member, false, fakeAt
	return []tracker.Person{fakePerson(), p}, f.called("People", v)
}

func (f *fakeTracker) SetPerson(_ context.Context, v tracker.Visitor, c tracker.PersonChange) (tracker.Person, error) {
	return fakePerson(), f.called("SetPerson", v, c)
}

func (f *fakeTracker) Home(_ context.Context, v tracker.Visitor) (tracker.Home, error) {
	return tracker.Home{Mine: []tracker.HomeRow{{Row: fakeRow(), Handoff: "還會發生", Unread: true}}, Review: []tracker.HomeRow{{Row: fakeBareRow()}}}, f.called("Home", v)
}

func (f *fakeTracker) Counts(_ context.Context, v tracker.Visitor) (tracker.Counts, error) {
	return tracker.Counts{Open: 31, Review: 12, Late: 3, Severe: 4}, f.called("Counts", v)
}

func (f *fakeTracker) ReadTicket(_ context.Context, v tracker.Visitor, id, upTo int64) error {
	return f.called("ReadTicket", v, id, upTo)
}

func (f *fakeTracker) Tickets(_ context.Context, v tracker.Visitor, q tracker.Query) (tracker.TicketPage, error) {
	next := "游標"
	if q.After != "" {
		next = ""
	}
	return tracker.TicketPage{Tickets: []tracker.Row{fakeRow(), fakeBareRow()}, Next: next}, f.called("Tickets", v, q)
}

func (f *fakeTracker) Ticket(_ context.Context, v tracker.Visitor, id int64) (tracker.Detail, error) {
	row := fakeRow()
	if id == 8 {
		row = fakeBareRow()
	}
	return fakeDetail(row), f.called("Ticket", v, id)
}

func (f *fakeTracker) Create(_ context.Context, v tracker.Visitor, k tracker.Kind, c tracker.Changes, key string) (tracker.Detail, error) {
	return fakeDetail(fakeRow()), f.called("Create", v, k, c, key)
}

func (f *fakeTracker) Edit(_ context.Context, v tracker.Visitor, id, rev int64, c tracker.Changes, note string) (tracker.Detail, error) {
	return fakeDetail(fakeRow()), f.called("Edit", v, id, rev, c, note)
}

func (f *fakeTracker) Act(_ context.Context, v tracker.Visitor, id, rev int64, action string, c tracker.Changes, note string, mentions []tracker.Mention) (tracker.Detail, error) {
	return fakeDetail(fakeRow()), f.called("Act", v, id, rev, action, c, note, mentions)
}

func (f *fakeTracker) Comment(_ context.Context, v tracker.Visitor, id int64, text string, mentions []tracker.Mention) (tracker.EventView, error) {
	return fakeEvent(), f.called("Comment", v, id, text, mentions)
}

func (f *fakeTracker) Link(_ context.Context, v tracker.Visitor, id, other int64) (tracker.Detail, error) {
	return fakeDetail(fakeRow()), f.called("Link", v, id, other)
}

func (f *fakeTracker) Unlink(_ context.Context, v tracker.Visitor, id, other int64) (tracker.Detail, error) {
	return fakeDetail(fakeRow()), f.called("Unlink", v, id, other)
}

func (f *fakeTracker) AddFile(_ context.Context, v tracker.Visitor, id int64, name string, raw []byte) (tracker.FileView, error) {
	return fakeFile(), f.called("AddFile", v, id, name, raw)
}

func (f *fakeTracker) RemoveFile(_ context.Context, v tracker.Visitor, file string) error {
	return f.called("RemoveFile", v, file)
}

func (f *fakeTracker) OpenFile(_ context.Context, v tracker.Visitor, file string) (tracker.File, []byte, error) {
	err := f.called("OpenFile", v, file)
	f.mu.Lock()
	defer f.mu.Unlock()
	return tracker.File{ID: file, Name: f.fileName, Type: f.fileType, Size: len(f.file)}, f.file, err
}

func (f *fakeTracker) Notices(_ context.Context, v tracker.Visitor) (tracker.NoticeList, error) {
	return tracker.NoticeList{Unread: 9, Notices: []tracker.Notice{{ID: 21, Reason: tracker.ReasonTurn, Read: true, Title: "標題", Event: fakeEvent()}}},
		f.called("Notices", v)
}

func (f *fakeTracker) ReadNotices(_ context.Context, v tracker.Visitor, from, upTo int64) error {
	return f.called("ReadNotices", v, from, upTo)
}
