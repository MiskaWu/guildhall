package tracker

import (
	"bytes"
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Memory is a Repository in memory, for development and tests: everything is
// gone after a restart. It is safe for concurrent use.
type Memory struct {
	mu      sync.Mutex
	people  []Person // by Subject
	tickets []Ticket // the one with ID n is at n-1
	events  []Event  // likewise
	files   []File   // in the order they were added
	raw     map[string][]byte
	notices []memoryNotice      // like tickets
	opened  map[[2]string]int64 // the ticket a reporter opened with a key
	dailies []Daily             // the one with ID n is at n-1
	links   map[pair]bool       // the ones there are
}

type memoryNotice struct {
	person string
	reason Reason
	event  int64     // 0 when it is about a daily report
	daily  int64     // its ID
	at     time.Time // when it was sent, for a daily report
	read   time.Time // zero while unread
}

var _ Repository = (*Memory)(nil)

// NewMemory returns an empty one.
func NewMemory() *Memory {
	return &Memory{raw: map[string][]byte{}, opened: map[[2]string]int64{}, links: map[pair]bool{}}
}

// person returns where subject is or belongs in m.people. m.mu is held.
func (m *Memory) person(subject string) (int, bool) {
	return slices.BinarySearchFunc(m.people, subject, func(p Person, s string) int { return cmp.Compare(p.Subject, s) })
}

func (m *Memory) active(subject string) bool {
	i, ok := m.person(subject)
	return ok && m.people[i].Active
}

func (m *Memory) Person(_ context.Context, subject string) (Person, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.person(subject)
	if !ok {
		return Person{}, ErrNotFound
	}
	return m.people[i], nil
}

func (m *Memory) People(context.Context) ([]Person, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.people), nil
}

func (m *Memory) SeePerson(_ context.Context, p Person) (Person, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.person(p.Subject)
	if !ok {
		p.Rev = 1
		m.people = slices.Insert(m.people, i, p)
	}
	m.people[i].Account, m.people[i].LastSeen = p.Account, p.LastSeen
	return m.people[i], nil
}

func (m *Memory) SetPerson(_ context.Context, c PersonChange, by Person) (Person, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.person(c.Subject)
	j, there := m.person(by.Subject)
	if !ok || !there {
		return Person{}, ErrNotFound
	}
	p := &m.people[i]
	if p.Rev != c.Rev || m.people[j].Rev != by.Rev {
		return Person{}, ErrConflict
	}
	p.Rev++
	p.Role, p.DisplayName, p.Active = c.Role, c.DisplayName, c.Active
	return *p, nil
}

func (m *Memory) StatesInUse(context.Context) ([]StateUse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	used := map[StateUse]bool{}
	for _, t := range m.tickets {
		used[StateUse{StateRef{t.Kind, t.State}, !t.Closed.IsZero()}] = true
	}
	return slices.Collect(maps.Keys(used)), nil
}

// ticket returns the stored ticket. m.mu is held.
func (m *Memory) ticket(id int64) (*Ticket, error) {
	if id < 1 || id > int64(len(m.tickets)) {
		return nil, ErrNotFound
	}
	return &m.tickets[id-1], nil
}

func (m *Memory) Ticket(_ context.Context, id int64) (Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.ticket(id)
	if err != nil {
		return Ticket{}, err
	}
	return *t, nil
}

func (m *Memory) Load(_ context.Context, id int64) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.load(id)
}

// load is Load. m.mu is held.
func (m *Memory) load(id int64) (Record, error) {
	t, err := m.ticket(id)
	if err != nil {
		return Record{}, err
	}
	r := Record{Ticket: *t, Links: m.linksOf(id)}
	for _, e := range m.events {
		if e.Ticket == id {
			r.Events = append(r.Events, e.clone())
		}
	}
	for _, f := range m.files {
		if f.Ticket == id && f.Removed.IsZero() {
			r.Files = append(r.Files, f)
		}
	}
	return r, nil
}

// clone copies the parts of e that are not copied by assigning it.
func (e Event) clone() Event {
	e.Changes, e.Mentions = maps.Clone(e.Changes), slices.Clone(e.Mentions)
	return e
}

func (t Ticket) short() Ticket {
	t.Body, t.Steps, t.Actual, t.Expected, t.Acceptance = "", "", "", "", ""
	return t
}

// asciiLower lowers only A to Z, as Filter.Words says.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

func (f Filter) matches(t Ticket) bool {
	is := func(want, have string) bool { return want == "" || want == have }
	if !is(string(f.Kind), string(t.Kind)) || !is(f.Rank, t.Rank) || !is(f.Assignee, t.Assignee) || !is(f.Reporter, t.Reporter) || !is(f.Milestone, t.Milestone) {
		return false
	}
	if h := f.Holder; h != nil {
		seat := t.Assignee
		if slices.Contains(h.Reviewing, StateRef{t.Kind, t.State}) {
			seat = t.Reviewer
		}
		if seat != h.Person {
			return false
		}
	}
	if f.Open && !t.Closed.IsZero() || f.DueFrom != "" && t.Due < f.DueFrom || f.DueBefore != "" && (t.Due == "" || t.Due >= f.DueBefore) || f.Ranks != nil && !slices.Contains(f.Ranks, t.Rank) {
		return false
	}
	if f.After != nil && f.compare(cursorAt(t, f.Order), *f.After) <= 0 {
		return false
	}
	if f.Number != 0 && f.Number == t.ID {
		return true
	}
	title, body := asciiLower(t.Title), asciiLower(t.Body)
	for _, w := range f.Words {
		if w = asciiLower(w); !strings.Contains(title, w) && !strings.Contains(body, w) {
			return false
		}
	}
	return f.States == nil || slices.Contains(f.States, StateRef{t.Kind, t.State})
}

// compare is the order of List.
func (f Filter) compare(a, b Cursor) int {
	first := 0
	if f.Order != nil {
		first = cmp.Compare(f.Order.place(a.ID, a.Value), f.Order.place(b.ID, b.Value))
	}
	return cmp.Or(first, b.Updated.Compare(a.Updated), cmp.Compare(b.ID, a.ID))
}

func (m *Memory) List(_ context.Context, f Filter) ([]Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Ticket
	for _, t := range m.tickets {
		if f.matches(t) {
			out = append(out, t.short())
		}
	}
	slices.SortFunc(out, func(a, b Ticket) int {
		return f.compare(cursorAt(a, f.Order), cursorAt(b, f.Order))
	})
	return out[:min(len(out), max(0, f.Limit))], nil
}

func (m *Memory) Inbox(_ context.Context, q Inbox) ([]Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Ticket
	for _, t := range m.tickets {
		ref := StateRef{t.Kind, t.State}
		if q.Person != "" && t.takesPart(q.Person) && slices.Contains(q.States, ref) || slices.Contains(q.All, ref) ||
			slices.ContainsFunc(q.Vacant, func(v SeatRef) bool { return v.StateRef == ref && !m.active(t.holder(v.Seat)) }) {
			out = append(out, t.short())
		}
	}
	return out, nil
}

// record stores e and the notices of it, and moves the ticket's Updated on.
// m.mu is held, and nothing can fail any more.
func (m *Memory) record(t *Ticket, e Event, to []Recipient) Event {
	e = e.clone()
	e.ID, e.Ticket = int64(len(m.events)+1), t.ID
	m.events = append(m.events, e)
	if e.At.After(t.Updated) {
		t.Updated = e.At
	}
	for _, r := range to {
		m.notices = append(m.notices, memoryNotice{person: r.Person, reason: r.Reason, event: e.ID})
	}
	return e.clone()
}

func (m *Memory) Create(_ context.Context, t Ticket, key string, e Event, to []Recipient) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if key != "" {
		if id, ok := m.opened[[2]string{t.Reporter, key}]; ok {
			return m.load(id)
		}
	}
	t.ID, t.Rev = int64(len(m.tickets)+1), 1
	m.tickets = append(m.tickets, t)
	if key != "" {
		m.opened[[2]string{t.Reporter, key}] = t.ID
	}
	m.record(&m.tickets[t.ID-1], e, to)
	return m.load(t.ID)
}

func (m *Memory) Update(_ context.Context, t Ticket, e Event, to []Recipient) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, err := m.ticket(t.ID)
	if err != nil {
		return Record{}, err
	}
	if old.Rev != t.Rev {
		return Record{}, ErrConflict
	}
	t.Rev++
	t.Kind, t.Reporter, t.Source, t.SourceRef, t.Created = old.Kind, old.Reporter, old.Source, old.SourceRef, old.Created
	if old.Updated.After(t.Updated) {
		t.Updated = old.Updated
	}
	*old = t
	m.record(old, e, to)
	return m.load(t.ID)
}

func (m *Memory) Comment(_ context.Context, e Event, to []Recipient) (Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.ticket(e.Ticket)
	if err != nil {
		return Event{}, err
	}
	return m.record(t, e, to), nil
}

func (m *Memory) AddFile(_ context.Context, f File, raw []byte, max int, e Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.ticket(f.Ticket)
	if err != nil {
		return err
	}
	if !t.Closed.IsZero() {
		return ErrForbidden
	}
	there := 0
	for _, old := range m.files {
		if old.Ticket == f.Ticket && old.Removed.IsZero() {
			there++
		}
	}
	if there >= max {
		return ErrTooManyFiles
	}
	m.files = append(m.files, f)
	m.raw[f.ID] = bytes.Clone(raw)
	m.record(t, e, nil)
	return nil
}

// file returns the stored file. m.mu is held.
func (m *Memory) file(id string) (*File, error) {
	i := slices.IndexFunc(m.files, func(f File) bool { return f.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	return &m.files[i], nil
}

func (m *Memory) RemoveFile(_ context.Context, id string, e Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, err := m.file(id)
	if err != nil {
		return err
	}
	if !f.Removed.IsZero() {
		return ErrNotFound
	}
	t, err := m.ticket(f.Ticket)
	if err != nil {
		return err
	}
	if !t.Closed.IsZero() {
		return ErrForbidden
	}
	f.Removed = e.At
	m.record(t, e, nil)
	return nil
}

func (m *Memory) File(_ context.Context, id string) (File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, err := m.file(id)
	if err != nil {
		return File{}, err
	}
	return *f, nil
}

func (m *Memory) FileBytes(_ context.Context, id string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, ok := m.raw[id]
	if !ok {
		return nil, ErrNotFound
	}
	return bytes.Clone(raw), nil
}

func (m *Memory) Notices(_ context.Context, person string, limit int) ([]StoredNotice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []StoredNotice
	for i, n := range slices.Backward(m.notices) {
		if len(out) >= limit {
			break
		}
		if n.person == person && n.daily != 0 {
			d := m.dailies[n.daily-1]
			out = append(out, StoredNotice{ID: int64(i + 1), Reason: n.reason, Read: !n.read.IsZero(), Daily: &DailyNotice{Author: d.Author, Day: d.Day, At: n.at}})
		} else if n.person == person {
			e := m.events[n.event-1]
			t := m.tickets[e.Ticket-1]
			out = append(out, StoredNotice{ID: int64(i + 1), Reason: n.reason, Read: !n.read.IsZero(), Kind: t.Kind, Title: t.Title, Event: e.clone()})
		}
	}
	return out, nil
}

func (m *Memory) Unread(_ context.Context, person string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	unread := 0
	for _, n := range m.notices {
		if n.person == person && n.read.IsZero() {
			unread++
		}
	}
	return unread, nil
}

func (m *Memory) ReadNotices(_ context.Context, person string, from, upTo int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.notices {
		if n, id := &m.notices[i], int64(i+1); n.person == person && from <= id && id <= upTo && n.read.IsZero() {
			n.read = at
		}
	}
	return nil
}
