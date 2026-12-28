package tracker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// These are the parts of the rules the model in trackertest cannot see:
// other flows than the built-in one, and what reaches the Repository.

// watched is a Repository that counts, and fails when told to.
type watched struct {
	*Memory
	seen int
	fail error
}

func (w *watched) SeePerson(ctx context.Context, p Person) (Person, error) {
	w.seen++
	return w.Memory.SeePerson(ctx, p)
}

func (w *watched) Update(ctx context.Context, t Ticket, e Event, to []Recipient) (Record, error) {
	if w.fail != nil {
		return Record{}, w.fail
	}
	return w.Memory.Update(ctx, t, e, to)
}

func (w *watched) StatesInUse(ctx context.Context) ([]StateUse, error) {
	if w.fail != nil {
		return nil, w.fail
	}
	return w.Memory.StatesInUse(ctx)
}

func newTestService(t *testing.T, repo Repository, flow *Flow, now *time.Time) Service {
	t.Helper()
	s, err := NewService(t.Context(), repo, flow, WithClock(func() time.Time { return *now }))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func ok[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

var (
	boss     = Visitor{Subject: "boss", Account: "boss", Admin: true}
	reporter = Visitor{Subject: "rep", Account: "rep"}
)

// Rule 18: a state tickets are in stays in the flow file, at least retired.
func TestFlowStateInUse(t *testing.T) {
	ctx, now, repo := t.Context(), time.Now(), NewMemory()
	s := newTestService(t, repo, DefaultFlow(), &now)
	d := ok[Detail](t)(s.Create(ctx, reporter, Bug, Changes{Title: "少一個步驟"}, ""))
	ok[Me](t)(s.Me(ctx, boss))
	id := d.Ticket.ID
	d = ok[Detail](t)(s.Act(ctx, boss, id, d.Ticket.Rev, "ask", nil, "哪一版？", nil))

	without := ok[*Flow](t)(ParseFlow(changed(t, needInfo, "", ask, "", supply, "")))
	if _, err := NewService(ctx, repo, without); err == nil || !strings.Contains(err.Error(), `bug "need_info"`) || !strings.Contains(err.Error(), "rule 18") {
		t.Fatalf("a flow without a state in use: %v", err)
	}
	s = newTestService(t, repo, ok[*Flow](t)(ParseFlow(changed(t, needInfo, retired, ask, ""))), &now)
	for _, k := range ok[[]KindInfo](t)(s.Flow(ctx, reporter)) {
		if slices.ContainsFunc(k.States, func(s State) bool { return s.Key == "need_info" }) {
			t.Errorf("a retired state is offered for %s", k.Kind)
		}
	}
	// The ticket shows its state, is found and is somebody's turn, and can leave.
	d = ok[Detail](t)(s.Ticket(ctx, reporter, id))
	if d.State.Name != "待補充" || d.Turn == nil || !d.Turn.Mine || len(d.Actions) != 1 {
		t.Errorf("in a retired state: %+v", d.Row)
	}
	if e := d.Events[1]; e.To != "待補充" || e.Action != "ask" {
		t.Errorf("an action the flow no longer has is shown as %q to %q", e.Action, e.To)
	}
	if h := ok[Home](t)(s.Home(ctx, reporter)); len(h.Mine) != 1 {
		t.Errorf("Home %+v", h)
	}
	for _, q := range []Query{{}, {State: "need_info"}, {Category: Todo}} {
		if p := ok[TicketPage](t)(s.Tickets(ctx, reporter, q)); len(p.Tickets) != 1 {
			t.Errorf("%+v finds %d", q, len(p.Tickets))
		}
	}
	ok[Detail](t)(s.Act(ctx, reporter, id, d.Ticket.Rev, "supply", nil, "v1.2", nil))
	// Now that it is empty, the state can go; an event that names it shows the key.
	s = newTestService(t, repo, without, &now)
	if e := ok[Detail](t)(s.Ticket(ctx, reporter, id)).Events; e[1].To != "need_info" || e[2].From != "need_info" || e[2].To != "待 QA 認證" {
		t.Errorf("events %+v", e)
	}
}

// Rule 2: reading does not write each time.
func TestSeenIsWrittenOnceAnHour(t *testing.T) {
	now, repo := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC), &watched{Memory: NewMemory()}
	s := newTestService(t, repo, DefaultFlow(), &now)
	for i, want := range []int{1, 1, 1, 1, 2, 2, 2, 2, 3} { // every 15 minutes
		ok[Home](t)(s.Home(t.Context(), reporter))
		if repo.seen != want {
			t.Errorf("after request %d: written %d times, want %d", i, repo.seen, want)
		}
		now = now.Add(15 * time.Minute)
	}
	ok[Home](t)(s.Home(t.Context(), Visitor{Subject: "rep", Account: "new"}))
	if p := ok[Person](t)(repo.Person(t.Context(), "rep")); p.Account != "new" || repo.seen != 4 {
		t.Errorf("%+v, written %d times", p, repo.seen)
	}
}

// Rule 29: a clock that goes back does not make Updated go back.
func TestUpdatedNeverGoesBack(t *testing.T) {
	ctx, now := t.Context(), time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	s := newTestService(t, NewMemory(), DefaultFlow(), &now)
	d := ok[Detail](t)(s.Create(ctx, reporter, Task, Changes{Title: "時鐘"}, ""))
	now = now.Add(time.Hour)
	late := now
	ok[EventView](t)(s.Comment(ctx, reporter, d.Ticket.ID, "晚一點", nil))
	now = now.Add(-30 * time.Minute)
	d = ok[Detail](t)(s.Edit(ctx, reporter, d.Ticket.ID, d.Ticket.Rev, Changes{Body: "x"}, "補充"))
	if !d.Ticket.Updated.Equal(late) || d.Ticket.Rev != 2 {
		t.Errorf("updated %s, rev %d", d.Ticket.Updated, d.Ticket.Rev)
	}
}

// What the Repository reports comes through as it is.
func TestRepositoryErrorsComeThrough(t *testing.T) {
	ctx, now, repo, down := t.Context(), time.Now(), &watched{Memory: NewMemory()}, errors.New("database down")
	s := newTestService(t, repo, DefaultFlow(), &now)
	d := ok[Detail](t)(s.Create(ctx, reporter, Task, Changes{Title: "存不進去"}, ""))
	for _, err := range []error{down, ErrConflict} { // the second: somebody was faster
		repo.fail = err
		if _, got := s.Edit(ctx, reporter, d.Ticket.ID, 1, Changes{Body: "x"}, "補充"); !errors.Is(got, err) {
			t.Errorf("%v came through as %v", err, got)
		}
	}
	if _, err := NewService(ctx, repo, DefaultFlow()); !errors.Is(err, ErrConflict) {
		t.Errorf("NewService: %v", err)
	}
	if _, err := s.Me(ctx, Visitor{Account: "x"}); err == nil {
		t.Error("a visitor without a subject was let in")
	}
}

// Rule 17: a new flow file neither finishes work that is under way nor opens
// what is closed. (Named TestFlow… for tools/checks/tracker.mjs.)
func TestFlowMovesNoTickets(t *testing.T) {
	ctx, now, repo := t.Context(), time.Now(), NewMemory()
	s := newTestService(t, repo, DefaultFlow(), &now)
	ok[Me](t)(s.Me(ctx, boss))
	doing := ok[Detail](t)(s.Create(ctx, boss, Task, Changes{Title: "做到一半", Assignee: "boss"}, ""))
	ok[Detail](t)(s.Act(ctx, boss, doing.Ticket.ID, 1, "start", nil, "", nil))
	dropped := ok[Detail](t)(s.Create(ctx, boss, Improvement, Changes{Title: "算了"}, ""))
	ok[Detail](t)(s.Act(ctx, boss, dropped.Ticket.ID, 1, "drop", nil, "不需要", nil))
	for name, tc := range map[string]struct{ change, says []string }{
		"work under way is done": {[]string{
			`{"key": "doing", "name": "處理中", "category": "doing", "turn": "assignee"}`,
			`{"key": "doing", "name": "處理中", "category": "closed", "outcome": "done", "retired": true}`,
			`{"key": "start", "name": "開始處理", "from": ["todo", "returned"], "to": "doing", "who": ["assignee", "manager"], "needs": ["assignee"]},`, "",
			`"from": ["todo", "doing", "returned"], "to": "review"`, `"from": ["todo", "returned"], "to": "review"`,
			`"from": ["todo", "doing", "returned"], "to": "dropped"`, `"from": ["todo", "returned"], "to": "dropped"`},
			[]string{`task "doing" (open tickets)`, "rule 17"}},
		"what was dropped is open": {[]string{
			`{"key": "dropped", "name": "不做了", "category": "closed", "outcome": "dropped"}`,
			`{"key": "dropped", "name": "不做了", "category": "todo", "turn": "assignee"}`,
			`"from": ["done", "dropped"], "to": "returned", "who": ["reviewer", "manager"]`,
			`"from": ["done", "dropped"], "to": "returned", "who": ["reviewer", "assignee", "manager"]`},
			[]string{`improvement "dropped" (closed tickets)`, "rule 17"}},
	} {
		flow, err := ParseFlow(changed(t, tc.change...))
		if err != nil {
			t.Errorf("%s: the file is refused by itself: %v", name, err)
			continue
		}
		_, err = NewService(ctx, repo, flow)
		for _, part := range tc.says {
			if err == nil || !strings.Contains(err.Error(), part) {
				t.Errorf("%s: %v does not mention %q", name, err, part)
			}
		}
		if _, err := NewService(ctx, NewMemory(), flow); err != nil {
			t.Errorf("%s, with no tickets: %v", name, err)
		}
	}
}

// meanwhile is a Repository that lets something else happen right before the
// Service stores.
type meanwhile struct {
	*Memory
	then func()
}

func (m *meanwhile) first() {
	if then := m.then; then != nil {
		m.then = nil
		then()
	}
}

func (m *meanwhile) SetPerson(ctx context.Context, c PersonChange, by Person) (Person, error) {
	m.first()
	return m.Memory.SetPerson(ctx, c, by)
}

func (m *meanwhile) AddFile(ctx context.Context, f File, raw []byte, max int, e Event) error {
	m.first()
	return m.Memory.AddFile(ctx, f, raw, max, e)
}

func (m *meanwhile) RemoveFile(ctx context.Context, id string, e Event) error {
	m.first()
	return m.Memory.RemoveFile(ctx, id, e)
}

// Rule 2: an administrator changes the person they have seen, and is still one
// when it is stored. So there is always somebody who can manage people.
func TestPeopleChangedMeanwhile(t *testing.T) {
	ctx, now, repo := t.Context(), time.Now(), &meanwhile{Memory: NewMemory()}
	s := newTestService(t, repo, DefaultFlow(), &now)
	second := Visitor{Subject: "second", Account: "second"}
	for _, v := range []Visitor{boss, second, reporter} {
		ok[Me](t)(s.Me(ctx, v))
	}
	admin := ok[Person](t)(s.SetPerson(ctx, boss, PersonChange{Rev: 1, Subject: "second", Role: Admin, Active: true}))
	repo.then = func() { ok[Person](t)(s.SetPerson(ctx, second, PersonChange{Rev: 1, Subject: "boss", Role: Admin})) }
	if _, err := s.SetPerson(ctx, boss, PersonChange{Rev: admin.Rev, Subject: "second", Role: Admin}); !errors.Is(err, ErrConflict) {
		t.Errorf("somebody deactivated in between deactivates the other one: %v", err)
	}
	if !ok[Me](t)(s.Me(ctx, second)).CanManagePeople {
		t.Error("nobody can manage people any more")
	}

	// Somebody else set the same person, since the page was opened or just now.
	gone := ok[Person](t)(s.SetPerson(ctx, second, PersonChange{Rev: 1, Subject: "rep", Role: Member}))
	rename := PersonChange{Rev: 1, Subject: "rep", Role: Member, DisplayName: "小乙", Active: true}
	if _, err := s.SetPerson(ctx, second, rename); !errors.Is(err, ErrConflict) {
		t.Errorf("based on an old page: %v", err)
	}
	rename.Rev = gone.Rev
	repo.then = func() { ok[Person](t)(s.SetPerson(ctx, second, PersonChange{Rev: gone.Rev, Subject: "rep", Role: QA})) }
	if _, err := s.SetPerson(ctx, second, rename); !errors.Is(err, ErrConflict) {
		t.Errorf("at the same moment: %v", err)
	}
	if p := ok[Person](t)(repo.Person(ctx, "rep")); p.Active || p.Role != QA || p.Rev != gone.Rev+1 {
		t.Errorf("%+v", p)
	}
}

// Rule 13: a ticket's files stay as they were when it was closed, also when
// that happens at the same moment.
func TestFilesOfATicketJustClosed(t *testing.T) {
	ctx, now, repo := t.Context(), time.Now(), &meanwhile{Memory: NewMemory()}
	s := newTestService(t, repo, DefaultFlow(), &now)
	ok[Me](t)(s.Me(ctx, boss))
	png := []byte("\x89PNG\r\n\x1a\n0123456789")
	d := ok[Detail](t)(s.Create(ctx, reporter, Task, Changes{Title: "附件"}, ""))
	id := d.Ticket.ID
	f := ok[FileView](t)(s.AddFile(ctx, reporter, id, "a.png", png))
	for what, call := range map[string]func() error{
		"add":    func() error { _, err := s.AddFile(ctx, reporter, id, "b.png", png); return err },
		"remove": func() error { return s.RemoveFile(ctx, reporter, f.ID) },
	} {
		repo.then = func() { d = ok[Detail](t)(s.Act(ctx, boss, id, d.Ticket.Rev, "drop", nil, "不做了", nil)) }
		if err := call(); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: %v", what, err)
		}
		d = ok[Detail](t)(s.Ticket(ctx, reporter, id))
		if last := d.Events[len(d.Events)-1]; last.Kind != Moved || len(d.Files) != 1 {
			t.Errorf("%s: the last event is %s, with %d files", what, last.Kind, len(d.Files))
		}
		d = ok[Detail](t)(s.Act(ctx, boss, id, d.Ticket.Rev, "reopen", nil, "再看看", nil))
	}
}

// unreadable is a Repository that stores but cannot be read any more.
type unreadable struct {
	*Memory
	broken bool
}

func (u *unreadable) Load(ctx context.Context, id int64) (Record, error) {
	if u.broken {
		return Record{}, errors.New("statement timed out")
	}
	return u.Memory.Load(ctx, id)
}

// Rule 24: an error means that nothing was stored. What was stored is not
// reported as failed because reading it back would fail.
func TestStoredIsNotReportedAsFailed(t *testing.T) {
	ctx, now, repo := t.Context(), time.Now(), &unreadable{Memory: NewMemory()}
	s := newTestService(t, repo, DefaultFlow(), &now)
	ok[Me](t)(s.Me(ctx, reporter))
	repo.broken = true
	d := ok[Detail](t)(s.Create(ctx, reporter, Task, Changes{Title: "開單"}, "k"))
	if d.Ticket.Title != "開單" || len(d.Events) != 1 {
		t.Errorf("%+v", d)
	}
	if again := ok[Detail](t)(s.Create(ctx, reporter, Task, Changes{Title: "開單"}, "k")); again.Ticket.ID != d.Ticket.ID {
		t.Errorf("sent again: ticket %d, then %d", d.Ticket.ID, again.Ticket.ID)
	}
}

// Caller and Repository share no memory, also through the Service.
func TestMemoryKeepsItsOwn(t *testing.T) {
	ctx, repo, at := t.Context(), NewMemory(), time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	id := ok[Record](t)(repo.Create(ctx, Ticket{Kind: Task, State: "todo", Reporter: "rep", Created: at, Updated: at}, "", Event{At: at, Kind: Created}, nil)).Ticket.ID
	changes := map[Field][2]string{Title: {"", "a"}}
	back := ok[Record](t)(repo.Update(ctx, Ticket{ID: id, Rev: 1, Kind: Bug, Reporter: "x", State: "todo", Updated: at}, Event{At: at, Kind: Edited, Changes: changes}, nil))
	changes[Title] = [2]string{"", "b"}
	back.Events[1].Changes[Title] = [2]string{"", "d"}
	r := ok[Record](t)(repo.Load(ctx, id))
	if r.Ticket.Kind != Task || r.Ticket.Reporter != "rep" || r.Ticket.Rev != 2 {
		t.Errorf("%+v", r.Ticket)
	}
	r.Events[1].Changes[Title] = [2]string{"", "c"}
	if got := ok[Record](t)(repo.Load(ctx, id)).Events[1].Changes[Title][1]; got != "a" {
		t.Errorf("the stored event became %q", got)
	}
	raw := []byte("abc")
	if err := repo.AddFile(ctx, File{ID: "f", Ticket: id}, raw, 1, Event{At: at}); err != nil {
		t.Fatal(err)
	}
	raw[0] = 'x'
	ok[[]byte](t)(repo.FileBytes(ctx, "f"))[1] = 'x'
	if got := ok[[]byte](t)(repo.FileBytes(ctx, "f")); string(got) != "abc" {
		t.Errorf("the stored bytes became %q", got)
	}
}
