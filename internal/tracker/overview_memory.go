package tracker

import (
	"cmp"
	"context"
	"slices"
)

var _ OverviewRepository = (*Memory)(nil)

// daysInState is how long t has been in its state, counted back from q.Now (rule
// 51). m.mu is held.
func (m *Memory) daysInState(t Ticket, q OverviewQuery) int {
	for _, e := range slices.Backward(m.events) {
		if e.Ticket == t.ID && (e.Kind == Created || e.Kind == Moved) {
			return DaysBetween(e.At, q.Now)
		}
	}
	return 0
}

func (q OverviewQuery) categories() map[StateRef]Category {
	out := make(map[StateRef]Category, len(q.States))
	for _, s := range q.States {
		out[s.StateRef] = s.Category
	}
	return out
}

func (m *Memory) Holdings(_ context.Context, q OverviewQuery) ([]Held, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	categories, today := q.categories(), Date(q.Now)
	held := map[string]*Held{}
	var order []string
	for _, t := range m.tickets { // by number, so that of equals the first stays
		category, ok := categories[StateRef{t.Kind, t.State}]
		if !ok || category == Closed || !t.Closed.IsZero() {
			continue
		}
		holder := t.Assignee
		if category == Review {
			holder = t.Reviewer
		}
		h := held[holder]
		first := h == nil
		if first {
			h = &Held{Subject: holder}
			held[holder] = h
			order = append(order, holder)
		}
		switch category {
		case Todo:
			h.Todo++
		case Doing:
			h.Doing++
		case Review:
			h.Review++
		case Returned:
			h.Returned++
		}
		if t.Due != "" {
			switch {
			case t.Due < today.Format("2006-01-02"):
				h.Overdue++
			case t.Due <= today.AddDate(0, 0, SoonDays).Format("2006-01-02"):
				h.DueSoon++
			}
		}
		if days := m.daysInState(t, q); first || days > h.Longest.Days {
			h.Longest.ID, h.Longest.Title, h.Longest.Days = t.ID, t.Title, days
		}
	}
	out := make([]Held, len(order))
	for i, s := range order {
		out[i] = *held[s]
	}
	return out, nil
}

func (m *Memory) BugStats(_ context.Context, q OverviewQuery) (BugStats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	categories := q.categories()
	out := BugStats{Ranks: map[string]int{}}
	starts := WeekStarts(q.Now)
	for _, s := range starts {
		out.Weeks = append(out.Weeks, Week{Start: s})
	}
	end := starts[Weeks-1].AddDate(0, 0, 7)
	days := map[Category][]int{}
	for _, t := range m.tickets {
		if t.Kind != Bug {
			continue
		}
		for i := range out.Weeks {
			from, to := starts[i], end
			if i+1 < Weeks {
				to = starts[i+1]
			}
			if !t.Created.Before(from) && t.Created.Before(to) {
				out.Weeks[i].Opened++
			}
			if !t.Closed.IsZero() && !t.Closed.Before(from) && t.Closed.Before(to) {
				out.Weeks[i].Closed++
			}
		}
		if category, ok := categories[StateRef{t.Kind, t.State}]; ok && category != Closed && t.Closed.IsZero() {
			out.Ranks[t.Rank]++
			days[category] = append(days[category], m.daysInState(t, q))
		}
		times := 0
		for _, e := range m.events {
			if e.Ticket == t.ID && e.Kind == Moved && categories[StateRef{t.Kind, e.To}] == Returned {
				times++
			}
		}
		if times > 0 {
			out.SentBack = append(out.SentBack, SentBack{ID: t.ID, Title: t.Title, State: t.State, Times: times})
		}
	}
	for category, list := range days {
		slices.Sort(list)
		out.Stays = append(out.Stays, Stay{Category: category, Count: len(list), Median: list[(len(list)-1)/2], Worst: list[len(list)-1]})
	}
	slices.SortFunc(out.SentBack, func(a, b SentBack) int { return cmp.Or(cmp.Compare(b.Times, a.Times), cmp.Compare(a.ID, b.ID)) })
	out.SentBack = out.SentBack[:min(len(out.SentBack), MaxSentBack)]
	return out, nil
}
