package tracker

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// This file holds rules 30 to 33: what Home says besides the ticket, what is
// unread, the scopes and their counts, and the orders of a list.

// homeRows adds to rows the handoff and whether I have an unread notice.
func (s *service) homeRows(ctx context.Context, sc *scene, rows []Row) ([]HomeRow, error) {
	var ids, handed []int64
	for _, r := range rows {
		ids = append(ids, r.Ticket.ID)
		if r.State.Category == Review || r.State.Category == Returned {
			handed = append(handed, r.Ticket.ID)
		}
	}
	moves, err := s.repo.LastMoves(ctx, handed)
	if err != nil {
		return nil, err
	}
	unread, err := s.repo.UnreadTickets(ctx, sc.me.Subject, ids)
	if err != nil {
		return nil, err
	}
	last := make(map[int64]Event, len(moves))
	for _, e := range moves {
		last[e.Ticket] = e
	}
	out := make([]HomeRow, len(rows))
	for i, r := range rows {
		out[i] = HomeRow{Row: r, Unread: slices.Contains(unread, r.Ticket.ID)}
		// It may have moved on since rows were read; then the note is not about
		// the state shown.
		if e := last[r.Ticket.ID]; e.To == r.Ticket.State {
			out[i].Handoff = brief(e.Note, MaxHandoff)
		}
	}
	return out, nil
}

// brief is text on one line, cut to limit characters.
func brief(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if all := []rune(text); len(all) > limit {
		return string(all[:limit-1]) + "…"
	}
	return text
}

func (s *service) ReadTicket(ctx context.Context, v Visitor, id, upTo int64) error {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return err
	}
	if _, err := s.repo.Ticket(ctx, id); err != nil {
		return err
	}
	return s.repo.ReadTicket(ctx, v.Subject, id, upTo, sc.now)
}

// narrow puts a scope into f (rule 32); false if there is no such scope.
func (sc *scene) narrow(f *Filter, scope Scope) bool {
	switch scope {
	case "":
		return true
	case ScopeOpen:
	case ScopeLate:
		f.DueBefore = DayOf(sc.now)
	case ScopeSevere:
		f.Ranks = []string{"V", "S"}
	case ScopeSoon:
		f.DueFrom, f.DueBefore = DayOf(sc.now), DayOf(sc.now.AddDate(0, 0, SoonDays+1))
	default:
		return false
	}
	f.Open = true
	return true
}

func (s *service) Counts(ctx context.Context, v Visitor) (Counts, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return Counts{}, err
	}
	// The same filters as the lists these numbers lead to.
	var filters []Filter
	for _, q := range []Query{{Scope: ScopeOpen}, {Category: Review}, {Scope: ScopeLate}, {Scope: ScopeSevere}} {
		f, _ := s.filter(sc, q)
		filters = append(filters, f)
	}
	n, err := s.repo.Counts(ctx, filters)
	if err != nil {
		return Counts{}, err
	}
	return Counts{Open: n[0], Review: n[1], Late: n[2], Severe: n[3]}, nil
}

// order translates q's Sort (rule 33); false if there is no such sort.
func (sc *scene) order(q Query) (*Order, bool) {
	if q.Sort == "" {
		return nil, !q.Desc
	}
	o := &Order{By: q.Sort}
	switch q.Sort {
	case SortNumber, SortDue:
		o.Desc = q.Desc
		return o, true
	case SortKind:
		for _, k := range Kinds() {
			o.Values = append(o.Values, string(k))
		}
	case SortState:
		for _, c := range Categories() {
			sc.flow.each(func(ref StateRef, st stateFlow) {
				if st.Category == c {
					o.Values = append(o.Values, ref.String())
				}
			})
		}
	case SortAssignee, SortReviewer:
		for _, p := range sc.byName() {
			o.Values = append(o.Values, p.Subject)
		}
	case SortPriority:
		o.Values = Priorities()
	default:
		return nil, false
	}
	if q.Desc {
		slices.Reverse(o.Values)
	}
	return o, true
}

// byName is everybody in the order of People.
func (sc *scene) byName() []Person {
	out := make([]Person, 0, len(sc.people))
	for _, p := range sc.people {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Person) int {
		return cmp.Or(cmp.Compare(a.Name(), b.Name()), cmp.Compare(a.Subject, b.Subject))
	})
	return out
}

// valueOf is what t has for s, as in Order.Values and Cursor.Value.
func (t Ticket) valueOf(s Sort) string {
	switch s {
	case SortKind:
		return string(t.Kind)
	case SortState:
		return StateRef{t.Kind, t.State}.String()
	case SortAssignee:
		return t.Assignee
	case SortReviewer:
		return t.Reviewer
	case SortPriority:
		return t.Priority
	case SortDue:
		return t.Due
	}
	return ""
}

// cursorAt is the place of t in the order o.
func cursorAt(t Ticket, o *Order) Cursor {
	c := Cursor{Updated: t.Updated, ID: t.ID}
	if o != nil {
		c.Value = t.valueOf(o.By)
	}
	return c
}

func (c Cursor) String() string {
	s := fmt.Sprintf("%d.%d", c.Updated.UnixMicro(), c.ID)
	if c.Value != "" {
		s += "." + c.Value
	}
	return s
}

// parseCursor reads a cursor of a list in the order o.
func parseCursor(s string, o *Order) (Cursor, bool) {
	at, rest, _ := strings.Cut(s, ".")
	id, value, _ := strings.Cut(rest, ".")
	micro, err := strconv.ParseInt(at, 10, 64)
	n, err2 := strconv.ParseInt(id, 10, 64)
	c := Cursor{time.UnixMicro(micro).UTC(), n, value}
	switch {
	case o == nil || o.By == SortNumber:
		if value != "" {
			return c, false
		}
	case o.By == SortDue:
		if day, err := time.Parse(time.DateOnly, value); value != "" && (err != nil || day.Year() == 0) {
			return c, false
		}
	case !plain(value, len(value)):
		return c, false
	}
	// One this program gave out reads back the same, and is a time the database knows.
	return c, err == nil && err2 == nil && micro >= 0 && c.Updated.Year() < 10000 && n > 0 && c.String() == s
}
