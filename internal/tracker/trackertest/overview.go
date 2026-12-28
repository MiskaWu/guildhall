package trackertest

// The team overview (rules 50 to 54) against a model of its own. The tickets
// are written straight into the Repository, so any state, date and history can
// be had; what the overview should say is worked out from the notes this file
// keeps of what it wrote. It calls nothing of the code under test to do so:
// the states and their categories, the days and the weeks are written here.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"guildhall/internal/tracker"
)

// OverviewStore is a Repository that can also sum what it keeps.
type OverviewStore interface {
	tracker.Repository
	tracker.OverviewRepository
}

// The categories of the states of the default flow, by hand.
var overviewStates = map[tracker.Kind]map[string]string{
	tracker.Bug: {"triage": "todo", "need_info": "todo", "ready": "todo", "fixing": "doing", "verify": "review",
		"failed": "returned", "done": "closed", "invalid": "closed"},
	tracker.Task: {"todo": "todo", "doing": "doing", "review": "review", "returned": "returned", "done": "closed", "dropped": "closed"},
}

func init() { overviewStates[tracker.Improvement] = overviewStates[tracker.Task] }

var openCategories = []string{"todo", "doing", "review", "returned"}

// Taipei has had no summer time since 1979.
var overviewZone = time.FixedZone("Taipei", 8*3600)

func at(month time.Month, day, hour, minute, second int) time.Time {
	year := 2026
	if month < time.June {
		year = 2027
	}
	return time.Date(year, month, day, hour, minute, second, 0, overviewZone).UTC()
}

func dayNumber(t time.Time) int64 { return (t.Unix() + 8*3600) / 86400 }

func dayOfDue(due string) int64 {
	d, err := time.Parse("2006-01-02", due)
	if err != nil {
		panic(err)
	}
	return d.Unix() / 86400
}

type noted struct {
	tracker.Ticket // as stored now
	entered        time.Time
	returns        int
}

type office struct {
	t       *testing.T
	ctx     context.Context
	store   OverviewStore
	people  map[string]*tracker.Person
	tickets []*noted
}

func newOffice(t *testing.T, store OverviewStore) *office {
	o := &office{t: t, ctx: context.Background(), store: store, people: map[string]*tracker.Person{}}
	o.hire("viewer", "看的人", true)
	return o
}

func (o *office) hire(subject, name string, active bool) {
	o.t.Helper()
	seen := at(time.December, 1, 9, 0, 0)
	p, err := o.store.SeePerson(o.ctx, tracker.Person{Subject: subject, Account: subject, DisplayName: name, Role: tracker.Member, Active: active, FirstSeen: seen, LastSeen: seen})
	if err != nil {
		o.t.Fatal(err)
	}
	o.people[subject] = &p
}

type draft struct {
	kind                                                  tracker.Kind
	state, title, rank, due, assignee, reviewer, reporter string
	at                                                    time.Time
}

func (o *office) open(d draft) *noted {
	o.t.Helper()
	k := tracker.Ticket{Kind: d.kind, State: d.state, Reporter: cmp.Or(d.reporter, "viewer"), Created: d.at, Updated: d.at,
		Values: tracker.Values{Title: cmp.Or(d.title, fmt.Sprintf("第 %d 張", len(o.tickets)+1)), Rank: d.rank, Due: d.due, Assignee: d.assignee, Reviewer: d.reviewer}}
	if overviewStates[d.kind][d.state] == "closed" {
		k.Closed = d.at
	}
	made, err := o.store.Create(o.ctx, k, "", tracker.Event{At: d.at, Actor: k.Reporter, Kind: tracker.Created, To: d.state}, nil)
	if err != nil {
		o.t.Fatal(err)
	}
	n := &noted{Ticket: made.Ticket, entered: d.at}
	o.tickets = append(o.tickets, n)
	return n
}

// move puts a ticket into a state, as an action would.
func (o *office) move(n *noted, state string, when time.Time) {
	o.t.Helper()
	from := n.State
	k := n.Ticket
	k.State, k.Updated, k.Closed = state, when, time.Time{}
	if overviewStates[n.Kind][state] == "closed" {
		k.Closed = when
	}
	made, err := o.store.Update(o.ctx, k, tracker.Event{Ticket: k.ID, At: when, Actor: "viewer", Kind: tracker.Moved, Action: "x", From: from, To: state}, nil)
	if err != nil {
		o.t.Fatal(err)
	}
	n.Ticket, n.entered = made.Ticket, when
	if overviewStates[n.Kind][state] == "returned" {
		n.returns++
	}
}

// touch adds what must not count as a change of state: a comment and an edit.
func (o *office) touch(n *noted, when time.Time) {
	o.t.Helper()
	if _, err := o.store.Comment(o.ctx, tracker.Event{Ticket: n.ID, At: when, Actor: "viewer", Kind: tracker.Commented, Note: "留言"}, nil); err != nil {
		o.t.Fatal(err)
	}
	k := n.Ticket
	k.Title, k.Updated = n.Title+"（改過）", when
	made, err := o.store.Update(o.ctx, k, tracker.Event{Ticket: k.ID, At: when, Actor: "viewer", Kind: tracker.Edited, Note: "改標題"}, nil)
	if err != nil {
		o.t.Fatal(err)
	}
	n.Ticket = made.Ticket
}

// ---- What should be said ----

type rowSeen struct {
	Subject, Name                 string
	Inactive                      bool
	Todo, Doing, Review, Returned int
	DueSoon, Overdue              int
	LongestID                     int64
	LongestTitle                  string
	LongestDays                   int
}

type progressSeen struct {
	Rows []rowSeen
	Idle []string
}

func (o *office) progress(now time.Time) progressSeen {
	rows := map[string]*rowSeen{}
	for _, n := range o.tickets {
		category := overviewStates[n.Kind][n.State]
		if category == "closed" {
			continue
		}
		holder := n.Assignee
		if category == "review" {
			holder = n.Reviewer
		}
		r := rows[holder]
		if r == nil {
			r = &rowSeen{Subject: holder, LongestDays: -1}
			if p := o.people[holder]; p != nil {
				r.Name, r.Inactive = p.Name(), !p.Active
			}
			rows[holder] = r
		}
		*map[string]*int{"todo": &r.Todo, "doing": &r.Doing, "review": &r.Review, "returned": &r.Returned}[category]++
		if n.Due != "" {
			switch left := dayOfDue(n.Due) - dayNumber(now); {
			case left < 0:
				r.Overdue++
			case left <= 3:
				r.DueSoon++
			}
		}
		days := int(dayNumber(now) - dayNumber(n.entered))
		if days > r.LongestDays || days == r.LongestDays && n.ID < r.LongestID {
			r.LongestID, r.LongestTitle, r.LongestDays = n.ID, n.Title, days
		}
	}
	var everybody []*tracker.Person
	for _, p := range o.people {
		everybody = append(everybody, p)
	}
	slices.SortFunc(everybody, func(a, b *tracker.Person) int {
		return cmp.Or(cmp.Compare(a.Name(), b.Name()), cmp.Compare(a.Subject, b.Subject))
	})
	var out progressSeen
	for _, p := range everybody {
		if r := rows[p.Subject]; r != nil {
			out.Rows = append(out.Rows, *r)
		} else if p.Active {
			out.Idle = append(out.Idle, p.Name())
		}
	}
	if r := rows[""]; r != nil {
		out.Rows = append(out.Rows, *r)
	}
	return out
}

type staySeen struct {
	Category             string
	Count, Median, Worst int
}

type weekSeen struct {
	Start          string
	Opened, Closed int
}

type backSeen struct {
	ID           int64
	Title, State string
	Times        int
}

type qualitySeen struct {
	Ranks    map[string]int
	Stays    []staySeen
	Weeks    []weekSeen
	SentBack []backSeen
}

func (o *office) quality(now time.Time) qualitySeen {
	out := qualitySeen{Ranks: map[string]int{"V": 0, "S": 0, "A": 0, "B": 0, "C": 0, "": 0}}
	// 1970-01-01 was a Thursday.
	monday := dayNumber(now) - (dayNumber(now)+3)%7
	for i := range 4 {
		start := monday - int64(3-i)*7
		w := weekSeen{Start: time.Unix(start*86400, 0).UTC().Format("2006-01-02")}
		for _, n := range o.tickets {
			within := func(t time.Time) bool { return !t.IsZero() && dayNumber(t) >= start && dayNumber(t) < start+7 }
			if n.Kind == tracker.Bug && within(n.Created) {
				w.Opened++
			}
			if n.Kind == tracker.Bug && within(n.Closed) {
				w.Closed++
			}
		}
		out.Weeks = append(out.Weeks, w)
	}
	for _, category := range openCategories {
		var days []int
		for _, n := range o.tickets {
			if n.Kind == tracker.Bug && overviewStates[n.Kind][n.State] == category {
				days = append(days, int(dayNumber(now)-dayNumber(n.entered)))
				out.Ranks[n.Rank]++
			}
		}
		stay := staySeen{Category: category, Count: len(days)}
		if len(days) > 0 {
			slices.Sort(days)
			// The lower middle: at least half are no longer than it.
			for _, d := range days {
				if 2*len(slices.DeleteFunc(slices.Clone(days), func(x int) bool { return x > d })) >= len(days) {
					stay.Median = d
					break
				}
			}
			stay.Worst = days[len(days)-1]
		}
		out.Stays = append(out.Stays, stay)
	}
	for _, n := range o.tickets {
		if n.Kind == tracker.Bug && n.returns > 0 {
			out.SentBack = append(out.SentBack, backSeen{n.ID, n.Title, n.State, n.returns})
		}
	}
	slices.SortFunc(out.SentBack, func(a, b backSeen) int { return cmp.Or(cmp.Compare(b.Times, a.Times), cmp.Compare(a.ID, b.ID)) })
	out.SentBack = out.SentBack[:min(len(out.SentBack), 10)]
	return out
}

// ---- What is said ----

func (o *office) overview(now time.Time) (tracker.Service, tracker.Overview) {
	o.t.Helper()
	flow, clock := tracker.DefaultFlow(), func() time.Time { return now }
	svc, err := tracker.NewService(o.ctx, o.store, flow, tracker.WithClock(clock))
	if err != nil {
		o.t.Fatal(err)
	}
	return svc, tracker.NewOverview(svc, o.store, o.store, flow, clock)
}

// check compares both tabs at now with the model.
func (o *office) check(what string, now time.Time) {
	o.t.Helper()
	svc, view := o.overview(now)
	visitor := tracker.Visitor{Subject: "viewer", Account: "viewer"}
	progress, err := view.Progress(o.ctx, visitor)
	if err != nil {
		o.t.Fatalf("%s: %v", what, err)
	}
	got := progressSeen{}
	for _, p := range progress.People {
		got.Rows = append(got.Rows, rowSeen{p.Who.Subject, p.Who.Name, p.Inactive, p.Todo, p.Doing, p.Review, p.Returned,
			p.DueSoon, p.Overdue, p.Longest.ID, p.Longest.Title, p.Longest.Days})
		if p.Subject != p.Who.Subject {
			o.t.Errorf("%s: a row of %q names %q", what, p.Subject, p.Who.Subject)
		}
	}
	for _, w := range progress.Idle {
		got.Idle = append(got.Idle, w.Name)
	}
	// Each number leads to a list of exactly as many tickets (rule 34).
	for _, p := range progress.People {
		holder := cmp.Or(p.Subject, tracker.Nobody)
		for q, n := range map[tracker.Query]int{
			{Holder: holder, Category: tracker.Todo}: p.Todo, {Holder: holder, Category: tracker.Doing}: p.Doing, {Holder: holder, Category: tracker.Review}: p.Review,
			{Holder: holder, Category: tracker.Returned}: p.Returned, {Holder: holder, Scope: tracker.ScopeSoon}: p.DueSoon, {Holder: holder, Scope: tracker.ScopeLate}: p.Overdue,
		} {
			listed := 0
			for asked := q; ; {
				page, err := svc.Tickets(o.ctx, visitor, asked)
				if err != nil {
					o.t.Fatalf("%s: %+v: %v", what, asked, err)
				}
				if listed += len(page.Tickets); page.Next == "" {
					break
				}
				asked.After = page.Next
			}
			if listed != n {
				o.t.Errorf("%s: the overview says %d, the list has %d: %+v", what, n, listed, q)
			}
		}
	}
	if want := o.progress(now); !reflect.DeepEqual(want, got) {
		o.t.Errorf("%s: progress\nwant %+v\ngot  %+v", what, want, got)
	}

	quality, err := view.Quality(o.ctx, visitor)
	if err != nil {
		o.t.Fatalf("%s: %v", what, err)
	}
	said := qualitySeen{Ranks: quality.Ranks}
	for _, s := range quality.Stays {
		said.Stays = append(said.Stays, staySeen{string(s.Category), s.Count, s.Median, s.Worst})
	}
	for _, w := range quality.Weeks {
		start := w.Start.In(overviewZone)
		if start.Hour() != 0 || start.Minute() != 0 {
			o.t.Errorf("%s: a week begins at %v", what, start)
		}
		said.Weeks = append(said.Weeks, weekSeen{start.Format("2006-01-02"), w.Opened, w.Closed})
	}
	for _, b := range quality.SentBack {
		said.SentBack = append(said.SentBack, backSeen{b.ID, b.Title, b.State.Key, b.Times})
	}
	if want := o.quality(now); !reflect.DeepEqual(want, said) {
		o.t.Errorf("%s: quality\nwant %+v\ngot  %+v", what, want, said)
	}
}

// RunOverview checks the overview of the store open returns, each time empty.
func RunOverview(t *testing.T, open func(t *testing.T) OverviewStore) {
	bug, task := tracker.Bug, tracker.Task
	// Monday, half past midnight in Taipei: still Sunday in UTC.
	monday := at(time.December, 28, 0, 30, 0)

	t.Run("no tickets", func(t *testing.T) {
		newOffice(t, open(t)).check("empty", monday)
	})

	t.Run("one ticket", func(t *testing.T) {
		o := newOffice(t, open(t))
		o.hire("amy", "Amy", true)
		o.open(draft{kind: bug, state: "ready", rank: "S", assignee: "amy", at: at(time.December, 25, 14, 0, 0)})
		o.check("one", monday)
	})

	t.Run("midnight", func(t *testing.T) {
		o := newOffice(t, open(t))
		for _, p := range []string{"a", "b", "c", "d", "e"} {
			o.hire(p, p, true)
		}
		// A second on either side of the midnight that began today.
		o.open(draft{kind: task, state: "todo", assignee: "a", at: at(time.December, 27, 23, 59, 59)})
		o.open(draft{kind: task, state: "todo", assignee: "b", at: at(time.December, 28, 0, 0, 0)})
		// Due yesterday, today, in three days, in four.
		for i, due := range []string{"2026-12-27", "2026-12-28", "2026-12-31", "2027-01-01"} {
			o.open(draft{kind: task, state: "doing", due: due, assignee: []string{"b", "c", "d", "e"}[i], at: monday})
		}
		// The same age twice: the lower number is the one shown.
		o.open(draft{kind: task, state: "todo", assignee: "c", at: at(time.December, 20, 1, 0, 0)})
		o.open(draft{kind: task, state: "todo", assignee: "c", at: at(time.December, 20, 23, 0, 0)})
		// Weeks: the last moment of last week, the first of this one, and the
		// first and the one before the first of the four.
		o.open(draft{kind: bug, state: "triage", at: at(time.December, 27, 23, 59, 59)})
		o.open(draft{kind: bug, state: "triage", at: at(time.December, 28, 0, 0, 0)})
		o.open(draft{kind: bug, state: "triage", at: at(time.December, 7, 0, 0, 0)})
		o.open(draft{kind: bug, state: "triage", at: at(time.December, 6, 23, 59, 59)})
		late := o.open(draft{kind: bug, state: "verify", at: at(time.November, 1, 0, 0, 0)})
		o.move(late, "done", at(time.December, 28, 0, 10, 0))
		o.check("just after midnight", monday)
		o.check("a week later", at(time.January, 4, 23, 59, 59))
	})

	t.Run("sent back", func(t *testing.T) {
		o := newOffice(t, open(t))
		o.hire("amy", "Amy", true)
		o.hire("ben", "Ben", true)
		when := at(time.December, 1, 9, 0, 0)
		later := func() time.Time { when = when.Add(7 * time.Hour); return when }
		var bugs []*noted
		// Twelve bugs sent back one to six times each, more than the list holds.
		for i := range 12 {
			n := o.open(draft{kind: bug, state: "ready", rank: []string{"V", "S", "A", "B", "C", ""}[i%6], assignee: "amy", reviewer: "ben", at: later()})
			bugs = append(bugs, n)
			for range i%6 + 1 {
				o.move(n, "verify", later())
				o.move(n, "failed", later())
			}
		}
		// Reopening is being sent back, and a reopened bug has not been closed.
		o.move(bugs[0], "verify", later())
		o.move(bugs[0], "done", later())
		o.move(bugs[0], "failed", later())
		// One closed for good, still in the list; a task sent back is no bug.
		o.move(bugs[5], "verify", later())
		o.move(bugs[5], "done", later())
		chore := o.open(draft{kind: task, state: "review", assignee: "amy", reviewer: "ben", at: later()})
		for range 9 {
			o.move(chore, "returned", later())
		}
		// Comments and edits leave the age of the state alone.
		o.touch(bugs[1], at(time.December, 27, 12, 0, 0))
		o.check("sent back", monday)
	})

	t.Run("deactivated and empty seats", func(t *testing.T) {
		o := newOffice(t, open(t))
		o.hire("gone", "走了但有單", false)
		o.hire("left", "走了沒單", false)
		o.hire("free", "手上沒事", true)
		o.hire("same2", "同名", true)
		o.hire("same1", "同名", true)
		when := at(time.December, 10, 9, 0, 0)
		o.open(draft{kind: task, state: "todo", assignee: "gone", at: when})
		o.open(draft{kind: task, state: "review", assignee: "gone", reviewer: "same1", at: when})
		o.open(draft{kind: task, state: "review", assignee: "same2", at: when})                   // nobody reviews it
		o.open(draft{kind: task, state: "doing", reviewer: "same2", at: when})                    // nobody does it
		o.open(draft{kind: task, state: "done", assignee: "left", due: "2026-01-01", at: when})   // closed
		o.open(draft{kind: bug, state: "invalid", assignee: "free", due: "2026-12-28", at: when}) // closed
		o.open(draft{kind: tracker.Improvement, state: "returned", assignee: "same2", at: when})
		o.check("seats", monday)

		_, view := o.overview(monday)
		for _, v := range []tracker.Visitor{{Subject: "gone", Account: "gone"}, {Subject: "left", Account: "left"}} {
			if _, err := view.Progress(o.ctx, v); !errors.Is(err, tracker.ErrInactive) {
				t.Errorf("progress for %s: %v", v.Subject, err)
			}
			if _, err := view.Quality(o.ctx, v); !errors.Is(err, tracker.ErrInactive) {
				t.Errorf("quality for %s: %v", v.Subject, err)
			}
		}
		// A first visit makes a record, and the newcomer is named as idle.
		newcomer := tracker.Visitor{Subject: "new", Account: "新人"}
		if _, err := view.Progress(o.ctx, newcomer); err != nil {
			t.Fatal(err)
		}
		if p, err := o.store.Person(o.ctx, "new"); err != nil || p.Account != "新人" {
			t.Errorf("the newcomer is stored as %+v, %v", p, err)
		}
	})

	t.Run("fifty people", func(t *testing.T) {
		o := newOffice(t, open(t))
		r := rand.New(rand.NewPCG(1, 2))
		subjects := []string{""}
		for i := range 50 {
			subject := fmt.Sprintf("p%02d", i)
			subjects = append(subjects, subject)
			o.hire(subject, fmt.Sprintf("成員 %02d", (i*17)%50), i%11 != 0)
		}
		start := at(time.November, 20, 0, 0, 0)
		moment := func(after time.Time) time.Time {
			span := monday.Sub(after)
			return after.Add(time.Duration(r.Int64N(int64(span)/int64(time.Second)+1)) * time.Second)
		}
		pick := func(list []string) string { return list[r.IntN(len(list))] }
		for i := range 300 {
			kind := []tracker.Kind{tracker.Bug, tracker.Bug, tracker.Task, tracker.Improvement}[r.IntN(4)]
			var states []string
			for s := range overviewStates[kind] {
				states = append(states, s)
			}
			slices.Sort(states)
			due := ""
			if r.IntN(2) == 0 {
				due = time.Date(2026, 12, 20+r.IntN(20), 0, 0, 0, 0, time.UTC).Format("2006-01-02")
			}
			n := o.open(draft{kind: kind, state: pick(states), rank: pick([]string{"", "V", "S", "A", "B", "C"}), due: due,
				assignee: pick(subjects), reviewer: pick(subjects), at: moment(start)})
			when := n.Created
			for range r.IntN(5) {
				when = moment(when)
				o.move(n, pick(states), when)
			}
			if i%9 == 0 {
				o.touch(n, moment(when))
			}
		}
		o.check("fifty", monday)
		o.check("fifty, on a Thursday", at(time.December, 31, 15, 0, 0))
	})
}
