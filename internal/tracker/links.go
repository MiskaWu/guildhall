package tracker

import (
	"cmp"
	"context"
	"slices"
)

// Linked tickets (rules 38 and 39): what the service allows, and how Memory
// keeps them.

func (s *service) Link(ctx context.Context, v Visitor, id, other int64) (Detail, error) {
	return s.relate(ctx, v, id, other, Linked)
}

func (s *service) Unlink(ctx context.Context, v Visitor, id, other int64) (Detail, error) {
	return s.relate(ctx, v, id, other, Unlinked)
}

func (s *service) relate(ctx context.Context, v Visitor, id, other int64, kind EventKind) (Detail, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return Detail{}, err
	}
	t, err := s.repo.Ticket(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	o, err := s.repo.Ticket(ctx, other)
	if err != nil {
		return Detail{}, err
	}
	if len(s.flow.editable(t, sc.me)) == 0 {
		return Detail{}, ErrForbidden
	}
	if id == other {
		return Detail{}, &InvalidError{}
	}
	e := Event{Ticket: id, At: sc.now, Actor: v.Subject, Kind: kind, Link: other, Note: o.Title}
	back := e
	back.Ticket, back.Link, back.Note = other, id, t.Title
	var r Record
	if kind == Linked {
		r, err = s.repo.Link(ctx, e, back, MaxLinks)
	} else {
		r, err = s.repo.Unlink(ctx, e, back)
	}
	if err != nil {
		return Detail{}, err
	}
	return sc.detail(r), nil
}

// pair is two linked tickets, the lower ID first.
type pair [2]int64

func pairOf(a, b int64) pair { return pair{min(a, b), max(a, b)} }

func (p pair) has(id int64) bool { return p[0] == id || p[1] == id }

// linksOf returns the tickets linked to id, as Record.Links. m.mu is held.
func (m *Memory) linksOf(id int64) (out []Ticket) {
	for p := range m.links {
		if p.has(id) {
			out = append(out, m.tickets[p[0]+p[1]-id-1].short())
		}
	}
	slices.SortFunc(out, func(a, b Ticket) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (m *Memory) Link(_ context.Context, e, back Event, max int) (Record, error) {
	return m.relate(e, back, func(p pair) error {
		if len(m.linksOf(p[0])) >= max || len(m.linksOf(p[1])) >= max {
			return ErrTooManyLinks
		}
		m.links[p] = true
		return nil
	}, false)
}

func (m *Memory) Unlink(_ context.Context, e, back Event) (Record, error) {
	return m.relate(e, back, func(p pair) error { delete(m.links, p); return nil }, true)
}

// relate runs change if the two tickets are linked or not, as from says, and
// records it.
func (m *Memory) relate(e, back Event, change func(pair) error, from bool) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.ticket(e.Ticket)
	if err != nil {
		return Record{}, err
	}
	o, err := m.ticket(back.Ticket)
	if err != nil {
		return Record{}, err
	}
	if !t.Closed.IsZero() {
		return Record{}, ErrForbidden
	}
	if p := pairOf(t.ID, o.ID); m.links[p] == from {
		if err := change(p); err != nil {
			return Record{}, err
		}
		m.record(t, e, nil)
		m.record(o, back, nil)
	}
	return m.load(t.ID)
}
