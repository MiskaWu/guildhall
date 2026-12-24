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

func (w *watched) Update(ctx context.Context, t Ticket, e Event, to []Recipient) error {
	if w.fail != nil {
		return w.fail
	}
	return w.Memory.Update(ctx, t, e, to)
}

func (w *watched) StatesInUse(ctx context.Context) ([]StateRef, error) {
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
	d := ok[Detail](t)(s.Create(ctx, reporter, Bug, Changes{Title: "少一個步驟"}))
	ok[Me](t)(s.Me(ctx, boss))
	id := d.Ticket.ID
	d = ok[Detail](t)(s.Act(ctx, boss, id, d.Ticket.Rev, "ask", nil, "哪一版？"))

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
	ok[Detail](t)(s.Act(ctx, reporter, id, d.Ticket.Rev, "supply", nil, "v1.2"))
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
	d := ok[Detail](t)(s.Create(ctx, reporter, Task, Changes{Title: "時鐘"}))
	now = now.Add(time.Hour)
	late := now
	ok[EventView](t)(s.Comment(ctx, reporter, d.Ticket.ID, "晚一點"))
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
	d := ok[Detail](t)(s.Create(ctx, reporter, Task, Changes{Title: "存不進去"}))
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

// Caller and Repository share no memory, also through the Service.
func TestMemoryKeepsItsOwn(t *testing.T) {
	ctx, repo, at := t.Context(), NewMemory(), time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	id := ok[int64](t)(repo.Create(ctx, Ticket{Kind: Task, State: "todo", Reporter: "rep", Created: at, Updated: at}, Event{At: at, Kind: Created}, nil))
	changes := map[Field][2]string{Title: {"", "a"}}
	if err := repo.Update(ctx, Ticket{ID: id, Rev: 1, Kind: Bug, Reporter: "x", State: "todo", Updated: at}, Event{At: at, Kind: Edited, Changes: changes}, nil); err != nil {
		t.Fatal(err)
	}
	changes[Title] = [2]string{"", "b"}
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
