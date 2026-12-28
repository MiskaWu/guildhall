package tracker

import (
	"cmp"
	"context"
	"slices"
)

var _ DailyRepository = (*Memory)(nil)

func (d Daily) clone() Daily {
	d.Tickets = slices.Clone(d.Tickets)
	return d
}

// daily returns where author's report of day is in m.dailies, -1 if there is
// none. m.mu is held.
func (m *Memory) daily(author, day string) int {
	return slices.IndexFunc(m.dailies, func(d Daily) bool { return d.Author == author && d.Day == day })
}

func (m *Memory) Daily(_ context.Context, author, day string) (Daily, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.daily(author, day)
	if i < 0 {
		return Daily{}, ErrNotFound
	}
	return m.dailies[i].clone(), nil
}

func (m *Memory) Dailies(_ context.Context, author, before string, limit int) ([]Daily, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Daily
	for _, d := range m.dailies {
		if d.Author == author && d.Day < before {
			out = append(out, d.clone())
		}
	}
	slices.SortFunc(out, func(a, b Daily) int { return cmp.Compare(b.Day, a.Day) })
	return out[:min(len(out), max(0, limit))], nil
}

func (m *Memory) Submitted(_ context.Context, day string) ([]Daily, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Daily
	for _, d := range m.dailies {
		if d.Day == day && !d.Submitted.IsZero() {
			out = append(out, d.clone())
		}
	}
	slices.SortFunc(out, func(a, b Daily) int { return cmp.Compare(a.Author, b.Author) })
	return out, nil
}

func (m *Memory) SaveDaily(_ context.Context, d Daily, notify string) (Daily, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, rev := m.daily(d.Author, d.Day), int64(0)
	if i >= 0 {
		rev = m.dailies[i].Rev
	}
	if d.Rev != rev {
		return Daily{}, ErrConflict
	}
	if i < 0 {
		i = len(m.dailies)
		m.dailies = append(m.dailies, Daily{})
	}
	d.ID, d.Rev = int64(i+1), rev+1
	m.dailies[i] = d.clone()
	told := slices.ContainsFunc(m.notices, func(n memoryNotice) bool { return n.daily == d.ID && n.person == notify })
	if notify != "" && !told {
		m.notices = append(m.notices, memoryNotice{person: notify, reason: ReasonHelp, daily: d.ID, at: d.Updated})
	}
	return d.clone(), nil
}

func (m *Memory) TicketsByID(_ context.Context, ids []int64) ([]Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Ticket
	for _, t := range m.tickets {
		if slices.Contains(ids, t.ID) {
			out = append(out, t.short())
		}
	}
	return out, nil
}
