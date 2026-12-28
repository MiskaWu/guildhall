package tracker

import (
	"context"
	"math"
	"slices"
	"time"
)

// place is where o puts a ticket with this ID and value, the lowest first.
func (o *Order) place(id int64, value string) int64 {
	n := id
	switch o.By {
	case SortNumber:
	case SortDue:
		day, err := time.Parse(time.DateOnly, value)
		if err != nil { // none
			return math.MaxInt64
		}
		n = day.Unix()
	default:
		if i := slices.Index(o.Values, value); i >= 0 {
			return int64(i)
		}
		return math.MaxInt64
	}
	if o.Desc {
		return -n
	}
	return n
}

func (m *Memory) Counts(_ context.Context, filters []Filter) ([]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]int, len(filters))
	for i, f := range filters {
		f.After = nil
		for _, t := range m.tickets {
			if f.matches(t) {
				out[i]++
			}
		}
	}
	return out, nil
}

func (m *Memory) LastMoves(_ context.Context, tickets []int64) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Event
	seen := map[int64]bool{}
	for _, e := range slices.Backward(m.events) {
		if e.Kind == Moved && !seen[e.Ticket] && slices.Contains(tickets, e.Ticket) {
			seen[e.Ticket] = true
			out = append(out, e.clone())
		}
	}
	return out, nil
}

func (m *Memory) UnreadTickets(_ context.Context, person string, tickets []int64) ([]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []int64
	for _, n := range m.notices {
		if t := m.events[n.event-1].Ticket; n.person == person && n.read.IsZero() && slices.Contains(tickets, t) && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *Memory) ReadTicket(_ context.Context, person string, ticket, upTo int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.notices {
		if n := &m.notices[i]; n.person == person && n.event <= upTo && m.events[n.event-1].Ticket == ticket && n.read.IsZero() {
			n.read = at
		}
	}
	return nil
}
