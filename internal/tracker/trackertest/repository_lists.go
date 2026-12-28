package trackertest

import (
	"cmp"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"

	"guildhall/internal/tracker"
)

// randomOrder is an order of the tickets random stores; not every value they
// have is always in it.
func randomOrder(r *rand.Rand) *tracker.Order {
	values := map[tracker.Sort][]string{
		tracker.SortKind:     {"bug", "improvement", "task"},
		tracker.SortState:    {"bug/triage", "bug/done", "task/todo", "task/done", "improvement/todo"},
		tracker.SortAssignee: {"alice", "bob", "carol"},
		tracker.SortReviewer: {"bob", "dave"},
		tracker.SortPriority: {"high", "normal", "low"},
	}
	o := &tracker.Order{By: repoPick(r, tracker.Sorts()...)}
	if o.Values = values[o.By]; o.Values == nil {
		o.Desc = r.Intn(2) == 0
		return o
	}
	r.Shuffle(len(o.Values), func(i, j int) { o.Values[i], o.Values[j] = o.Values[j], o.Values[i] })
	if r.Intn(3) == 0 {
		o.Values = o.Values[1:]
	}
	return o
}

func orderValue(t tracker.Ticket, by tracker.Sort) string {
	switch by {
	case tracker.SortKind:
		return string(t.Kind)
	case tracker.SortState:
		return string(t.Kind) + "/" + t.State
	case tracker.SortAssignee:
		return t.Assignee
	case tracker.SortReviewer:
		return t.Reviewer
	case tracker.SortPriority:
		return t.Priority
	case tracker.SortDue:
		return t.Due
	}
	return ""
}

// inOrder is all, which is in the usual order, in the order o.
func inOrder(all []tracker.Ticket, o *tracker.Order) []tracker.Ticket {
	if o == nil {
		return all
	}
	all = slices.Clone(all)
	slices.SortStableFunc(all, func(a, b tracker.Ticket) int {
		x, y, way := orderValue(a, o.By), orderValue(b, o.By), 1
		if o.Desc {
			way = -1
		}
		switch o.By {
		case tracker.SortNumber:
			return way * cmp.Compare(a.ID, b.ID)
		case tracker.SortDue:
			if x == "" || y == "" {
				return strings.Compare(y, x) // the one that has a date is first
			}
			return way * strings.Compare(x, y)
		}
		place := func(v string) uint { return uint(slices.Index(o.Values, v)) } // none is the highest
		return cmp.Compare(place(x), place(y))
	})
	return all
}

// counts compares Counts with what List finds, several filters at a time.
func (s *repoSuite) counts() {
	r := rand.New(rand.NewSource(3))
	s.random(r, 80)
	seen := map[int]bool{}
	for range 100 {
		var filters []tracker.Filter
		want := []int{}
		for range 1 + r.Intn(4) {
			f := randomFilter(r, 1+r.Int63n(80))
			f.Limit = 100
			want = append(want, len(s.list(f)))
			seen[want[len(want)-1]] = true
			// What does not matter to a count.
			f.Limit = r.Intn(2)
			f.Order = randomOrder(r)
			f.After = &tracker.Cursor{Updated: repoAt(1), ID: 1}
			filters = append(filters, f)
		}
		s.equal(fmt.Sprintf("Counts %+v", filters), repoMust[[]int](s, "Counts")(s.r.Counts(s.ctx, filters)), want)
	}
	if len(seen) < 10 {
		s.Errorf("only %d different counts", len(seen))
	}
	s.equal("Counts of nothing", len(repoMust[[]int](s, "Counts")(s.r.Counts(s.ctx, nil))), 0)
}

func (s *repoSuite) lastMoves() {
	var ids []int64
	var want []tracker.Event
	for i := range 4 {
		t := repoTicket(repoAt(i))
		t.ID, t.Rev = s.open(t), 1
		ids = append(ids, t.ID)
		for j := range i { // the first one never moves
			t.State, t.Updated = fmt.Sprint("state", j), repoAt(10+j)
			s.ok("Update", s.store(t, tracker.Event{Ticket: t.ID, At: t.Updated, Actor: "bob", Kind: tracker.Moved, Action: "go", From: "x", To: t.State, Note: fmt.Sprint(i, j)}, nil))
			t.Rev++
			s.ok("Update", s.store(t, tracker.Event{Ticket: t.ID, At: t.Updated, Actor: "bob", Kind: tracker.Edited, Note: "not a move"}, nil))
			t.Rev++
		}
		if i > 0 {
			events := s.load(t.ID).Events
			want = append(want, events[len(events)-2])
		}
	}
	moves := func(of ...int64) []tracker.Event {
		s.Helper()
		got := repoMust[[]tracker.Event](s, "LastMoves")(s.r.LastMoves(s.ctx, of))
		slices.SortFunc(got, func(a, b tracker.Event) int { return cmp.Compare(a.Ticket, b.Ticket) })
		return got
	}
	s.equal("the last moves", moves(ids[3], ids[0], ids[2], ids[1], 1<<40), want)
	s.equal("of one", moves(ids[2]), want[1:2])
	s.equal("of one that never moved", len(moves(ids[0])), 0)
	s.equal("of none", len(moves()), 0)
}

func (s *repoSuite) readTicket() {
	var ids []int64
	for i := range 3 {
		ids = append(ids, s.open(repoTicket(repoAt(i)), repoTurn("bob"), repoTurn("carol")))
	}
	for i := range 4 {
		repoMust[tracker.Event](s, "Comment")(s.r.Comment(s.ctx, tracker.Event{Ticket: ids[i%2], At: repoAt(i + 5), Actor: "alice", Kind: tracker.Commented, Note: "x"},
			[]tracker.Recipient{{Person: "bob", Reason: tracker.ReasonComment}}))
	}
	expect := func(what, person string, unread int, want ...int64) {
		s.Helper()
		got := repoMust[[]int64](s, "UnreadTickets")(s.r.UnreadTickets(s.ctx, person, append([]int64{1 << 40}, ids...)))
		slices.Sort(got)
		if !slices.Equal(got, want) || s.unread(person) != unread {
			s.Errorf("%s: %s has %d unread, of %v; want %d, of %v", what, person, s.unread(person), got, unread, want)
		}
	}
	expect("at first", "bob", 7, ids...)
	expect("at first", "carol", 3, ids...)
	expect("at first", "alice", 0)
	s.equal("only those asked for", repoMust[[]int64](s, "UnreadTickets")(s.r.UnreadTickets(s.ctx, "bob", ids[1:2])), ids[1:2])
	s.equal("none asked for", len(repoMust[[]int64](s, "UnreadTickets")(s.r.UnreadTickets(s.ctx, "bob", nil))), 0)

	events := s.load(ids[0]).Events // opened, and two comments
	read := func(person string, ticket, upTo int64) {
		s.Helper()
		s.ok("ReadTicket", s.r.ReadTicket(s.ctx, person, ticket, upTo, repoAt(20)))
	}
	read("bob", ids[0], events[1].ID)
	expect("a later one stays unread", "bob", 5, ids...)
	read("bob", ids[0], 0)
	read("alice", ids[0], math.MaxInt64)
	read("bob", 1<<40, math.MaxInt64)
	expect("nothing to read", "bob", 5, ids...)
	read("bob", ids[0], events[2].ID)
	expect("one ticket is read", "bob", 4, ids[1], ids[2])
	read("bob", ids[0], events[2].ID)
	read("bob", ids[1], math.MaxInt64)
	expect("another", "bob", 1, ids[2])
	expect("somebody else's stay", "carol", 3, ids...)
}
