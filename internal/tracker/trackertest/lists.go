package trackertest

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"guildhall/internal/tracker"
)

// Rules 30 to 33, in the model and as cases.

// handoff is rule 30.
func handoff(t *history) string {
	if c := stageOf(t.Kind, t.State).category; c != tracker.Review && c != tracker.Returned {
		return ""
	}
	why := ""
	for _, e := range t.events {
		if e.Kind == tracker.Moved {
			why = e.Note
		}
	}
	text := []rune(strings.Join(strings.FieldsFunc(why, unicode.IsSpace), " "))
	if len(text) <= 200 {
		return string(text)
	}
	return string(text[:199]) + "…"
}

// unread is rule 31.
func (w *world) unread(subject string, t *history) bool {
	return slices.ContainsFunc(w.notices[subject], func(n told) bool { return n.ticket == t.n && !n.read })
}

// inScope is rule 32; day is today in Taipei.
func inScope(t *history, scope tracker.Scope, day string) bool {
	open := stageOf(t.Kind, t.State).category != tracker.Closed
	switch scope {
	case "":
		return true
	case tracker.ScopeOpen:
		return open
	case tracker.ScopeLate:
		return open && t.Due != "" && t.Due < day
	case tracker.ScopeSevere:
		return open && (t.Rank == "V" || t.Rank == "S")
	case tracker.ScopeSoon:
		return open && t.Due != "" && dayOfDue(t.Due) >= dayOfDue(day) && dayOfDue(t.Due) <= dayOfDue(day)+3
	}
	panic("model: no scope " + string(scope))
}

// holds is rule 34: whether t is open and held by q's Holder.
func holds(t *history, holder string) bool {
	if holder == "" {
		return true
	}
	seat := t.Assignee
	if inReview(t.Kind, t.State) {
		seat = t.Reviewer
	}
	return stageOf(t.Kind, t.State).category != tracker.Closed && (seat == holder || seat == "" && holder == "-")
}

func (w *world) counts(day string) (c tracker.Counts) {
	for _, t := range w.tickets {
		for scope, n := range map[tracker.Scope]*int{tracker.ScopeOpen: &c.Open, tracker.ScopeLate: &c.Late, tracker.ScopeSevere: &c.Severe} {
			if inScope(t, scope, day) {
				*n++
			}
		}
		if inReview(t.Kind, t.State) {
			c.Review++
		}
	}
	return c
}

// compare is rule 33: a before b in the order q asks for.
func (w *world) compare(q tracker.Query, a, b tracker.Ticket) int {
	usual := cmp.Or(b.Updated.Compare(a.Updated), cmp.Compare(b.ID, a.ID))
	if q.Sort == "" {
		return usual
	}
	x, y := w.sortsBy(q.Sort, a), w.sortsBy(q.Sort, b)
	switch {
	case x == y:
		return usual
	case x == "":
		return 1
	case y == "":
		return -1
	case q.Desc:
		return strings.Compare(y, x)
	}
	return strings.Compare(x, y)
}

// sortsBy is a text that sorts as t does by s; empty when t has no such value.
func (w *world) sortsBy(s tracker.Sort, t tracker.Ticket) string {
	at := func(list []string, v string) string {
		if i := slices.Index(list, v); i >= 0 {
			return fmt.Sprintf("%04d", i)
		}
		return ""
	}
	people := func(subject string) string {
		if subject == "" {
			return ""
		}
		return w.name(subject) + "\x00" + subject
	}
	kind := at([]string{"bug", "improvement", "task"}, string(t.Kind))
	switch s {
	case tracker.SortKind:
		return kind
	case tracker.SortNumber:
		return fmt.Sprintf("%020d", t.ID)
	case tracker.SortState:
		stages := tableOf(t.Kind).stages
		i := slices.IndexFunc(stages, func(s stage) bool { return s.key == t.State })
		return at([]string{"todo", "doing", "review", "returned", "closed"}, string(stages[i].category)) + kind + fmt.Sprintf("%04d", i)
	case tracker.SortAssignee:
		return people(t.Assignee)
	case tracker.SortReviewer:
		return people(t.Reviewer)
	case tracker.SortPriority:
		return at([]string{"high", "normal", "low"}, t.Priority)
	case tracker.SortDue:
		return t.Due
	}
	panic("model: no sort " + string(s))
}

// day is today in Taipei.
func (p *play) day() string { return p.clock.In(taipei).Format("2006-01-02") }

func (p *play) counts(subject string) tracker.Counts {
	p.t.Helper()
	got, err := p.svc.Counts(p.t.Context(), p.visitor(subject))
	p.fine(err, subject, "Counts")
	want := p.now.counts(p.day())
	p.same("Counts", want, got)
	return want
}

// readTicket is subject opening a ticket when event i was its latest.
func (p *play) readTicket(subject string, ticket, i int) {
	p.t.Helper()
	upTo := p.now.tickets[ticket-1].events[i].fact
	p.trace = append(p.trace, fmt.Sprintf("%s reads #%d up to its event %d", subject, ticket, i))
	p.fine(p.svc.ReadTicket(p.t.Context(), p.visitor(subject), p.ids.ticket[ticket-1], p.ids.event[upTo]), subject, "ReadTicket")
	p.add(fact{what: read, subject: subject, ticket: ticket, upTo: upTo})
}

// sorted goes through q in every order.
func (p *play) sorted(subject string, q tracker.Query) (n int) {
	p.t.Helper()
	for _, q.Sort = range []tracker.Sort{tracker.SortKind, tracker.SortNumber, tracker.SortState, tracker.SortAssignee,
		tracker.SortReviewer, tracker.SortPriority, tracker.SortDue} {
		for _, q.Desc = range []bool{false, true} {
			n = p.list(subject, q)
		}
	}
	return n
}

// What Home says of a ticket on its way through review.
func handoffs(t *testing.T, open Open) {
	p := start(t, open)
	seats := seatings[0]
	n := p.build(tracker.Task, "review", seats)
	expect := func(what, want string) {
		t.Helper()
		if got := handoff(p.now.tickets[n-1]); got != want {
			p.fail("the case is wrong: %s, the handoff is %q", what, got)
		}
		p.look()
	}
	by := func(who, action, why string) {
		t.Helper()
		p.must(call{op: opAct, by: who, ticket: n, action: action, note: why})
	}
	reviewer, worker := p.now.tickets[n-1].Reviewer, p.now.tickets[n-1].Assignee
	by(reviewer, "fail", "  第二次進場\n\n仍會\t發生  ")
	expect("returned", "第二次進場 仍會 發生")
	p.must(call{op: opComment, by: worker, ticket: n, note: "留言不算退回的原因"})
	p.must(call{op: opEdit, by: worker, ticket: n, set: map[tracker.Field]string{tracker.Title: "改了標題"}, note: "修改原因也不算"})
	expect("a comment and an edit later", "第二次進場 仍會 發生")
	by(worker, "submit", strings.Repeat("說", 200))
	expect("just short enough", strings.Repeat("說", 200))
	by(reviewer, "fail", strings.Repeat("說明 ", 100))
	expect("a long one", strings.Repeat("說明 ", 66)+"說…")
	by(worker, "start", "這時不說明")
	expect("being worked on", "")
	by(worker, "submit", "做好了")
	expect("delivered", "做好了")
	by(reviewer, "pass", "可以")
	expect("closed", "")
	by("pm", "reopen", "又壞了")
	expect("reopened", "又壞了")
}

// Opening a ticket reads its notices, up to what the page showed.
func readTickets(t *testing.T, open Open) {
	p := start(t, open)
	var n [2]int
	for i := range n {
		p.must(call{op: opCreate, by: "rep", kind: tracker.Task, set: map[tracker.Field]string{tracker.Title: fmt.Sprint("單 ", i), tracker.Assignee: "dev", tracker.Reviewer: "qa1"}})
		n[i] = len(p.now.tickets)
	}
	for i := range 6 {
		p.must(call{op: opComment, by: "rep", ticket: n[i%2], note: fmt.Sprint("第 ", i, " 則")})
	}
	left := func(want ...int) {
		t.Helper()
		var got []int
		for _, one := range p.now.notices["dev"] {
			if !one.read {
				got = append(got, one.ticket)
			}
		}
		if !slices.Equal(got, want) {
			p.fail("the case is wrong: dev has unread notices of %v", got)
		}
		p.look()
	}
	a, b := n[0], n[1]
	left(a, b, a, b, a, b, a, b)
	p.readTicket("dev", b, 2) // the last comment came after the page was read
	left(a, a, a, a, b)
	p.readTicket("dev", a, 3)
	left(b)
	p.readTicket("dev", a, 3) // again
	p.readTicket("member", b, 3)
	left(b)
	p.must(call{op: opComment, by: "rep", ticket: a, note: "又一則"})
	left(b, a)
	ctx, v, id := t.Context(), p.visitor("dev"), p.ids.ticket[b-1]
	for _, upTo := range []int64{0, -1} {
		p.fine(p.svc.ReadTicket(ctx, v, id, upTo), "dev", "ReadTicket up to nothing")
	}
	left(b, a)
	for _, id := range []int64{0, -1, 1 << 40} {
		if err := p.svc.ReadTicket(ctx, v, id, 1<<40); !errors.Is(err, tracker.ErrNotFound) {
			p.fail("ReadTicket %d: %v", id, err)
		}
	}
	left(b, a)
	// An ID of later than everything reads all there is.
	p.fine(p.svc.ReadTicket(ctx, v, id, 1<<62), "dev", "ReadTicket")
	p.add(fact{what: read, subject: "dev", ticket: b, upTo: p.now.facts})
	left(a)
}

// A ticket is late once its due date is over in Taipei, not in UTC.
func lateness(t *testing.T, open Open) {
	p := start(t, open)
	for _, due := range []string{"2026-12-24", "2026-12-25", "", "2026-12-31", "2027-01-01"} {
		p.must(call{op: opCreate, by: "rep", kind: tracker.Bug, set: map[tracker.Field]string{tracker.Title: "期限 " + due, tracker.Due: due}})
	}
	p.must(call{op: opCreate, by: "rep", kind: tracker.Bug, set: map[tracker.Field]string{tracker.Title: "結案的", tracker.Due: "2026-01-01"}})
	closed := len(p.now.tickets)
	p.must(call{op: opAct, by: "qa1", ticket: closed, action: "dismiss", note: "重複"})
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, 12, day, hour, minute, 0, 0, taipei)
	}
	for _, c := range []struct {
		clock      time.Time
		late, soon int
	}{
		{at(20, 23, 59), 0, 0}, {at(21, 0, 0), 0, 1}, {at(24, 23, 59), 0, 2}, {at(25, 0, 0), 1, 1}, {at(25, 7, 59), 1, 1}, {at(25, 8, 0), 1, 1},
		{at(25, 23, 59), 1, 1}, {at(26, 0, 0), 2, 0}, {at(28, 0, 0), 2, 1}, {at(31, 23, 59), 2, 2}, {at(32, 0, 0), 3, 1}, {at(33, 0, 0), 4, 0},
	} {
		p.clock = c.clock
		if n := p.counts("dev").Late; n != c.late {
			p.fail("the case is wrong: %d are late at %s", n, c.clock)
		}
		if n := p.list("dev", tracker.Query{Scope: tracker.ScopeLate}); n != c.late {
			p.fail("the case is wrong: %d are listed as late at %s", n, c.clock)
		}
		if n := p.list("dev", tracker.Query{Scope: tracker.ScopeSoon}); n != c.soon {
			p.fail("the case is wrong: %d are listed as due soon at %s", n, c.clock)
		}
	}
	// A scope holds even for a ticket named by its number.
	number := fmt.Sprint("#", p.ids.ticket[closed-1])
	for scope, want := range map[tracker.Scope]int{"": 1, tracker.ScopeOpen: 0, tracker.ScopeLate: 0, tracker.ScopeSevere: 0, tracker.ScopeSoon: 0} {
		if n := p.list("dev", tracker.Query{Text: number, Scope: scope}); n != want {
			p.fail("the case is wrong: number %s is found %d times in scope %q", number, n, scope)
		}
	}
	p.look()
}
