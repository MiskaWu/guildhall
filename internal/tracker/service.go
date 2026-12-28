package tracker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// service implements the rules of port.go on any Repository.
type service struct {
	repo Repository
	flow *Flow
	now  func() time.Time
}

var _ Service = (*service)(nil)

// Option configures NewService.
type Option func(*service)

// WithClock replaces the clock, for tests.
func WithClock(now func() time.Time) Option { return func(s *service) { s.now = now } }

// NewService returns the Service that keeps its tickets in repo and moves
// them by flow. It refuses a flow that lacks a state some ticket is in (rule
// 18), or that would close or open tickets by calling their state something
// else (rule 17), which is why it reads repo.
func NewService(ctx context.Context, repo Repository, flow *Flow, opts ...Option) (Service, error) {
	s := &service{repo: repo, flow: flow, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	used, err := repo.StatesInUse(ctx)
	if err != nil {
		return nil, err
	}
	var gone, turned []string
	for _, u := range used {
		name := string(u.Kind) + " " + strconv.Quote(u.State)
		switch st, ok := flow.state(u.Kind, u.State); {
		case !ok:
			gone = append(gone, name)
		case u.Closed != (st.Category == Closed):
			turned = append(turned, fmt.Sprintf("%s (%s)", name, map[bool]string{false: "open tickets", true: "closed tickets"}[u.Closed]))
		}
	}
	slices.Sort(gone)
	slices.Sort(turned)
	if gone = slices.Compact(gone); len(gone) > 0 {
		return nil, fmt.Errorf("the flow file lacks states some tickets are in: %s; put them back and mark them retired (rule 18)", strings.Join(gone, ", "))
	}
	if len(turned) > 0 {
		return nil, fmt.Errorf("the flow file closes states that open tickets are in, or opens those of closed ones: %s; "+
			"give them back their category, mark them retired if they are no longer wanted, and add a state with another key for the new meaning (rule 17)", strings.Join(turned, ", "))
	}
	return s, nil
}

// seenEvery is how accurate LastSeen is (rule 2).
const seenEvery = time.Hour

// meet reads who is asking and everybody else, and keeps the record of who
// is asking up to date (rule 2).
func (s *service) meet(ctx context.Context, v Visitor) (*scene, error) {
	if v.Subject == "" {
		return nil, errors.New("tracker: a visitor without a subject")
	}
	if !plain(v.Subject, len(v.Subject)) || !plain(v.Account, len(v.Account)) {
		return nil, &InvalidError{} // rule 26: the login's strings are stored as well
	}
	all, err := s.repo.People(ctx)
	if err != nil {
		return nil, err
	}
	// Whole microseconds are what the database keeps (rule 29).
	sc := &scene{flow: s.flow, now: s.now().UTC().Truncate(time.Microsecond), people: make(map[string]Person, len(all)+1)}
	for _, p := range all {
		sc.people[p.Subject] = p
	}
	me, known := sc.people[v.Subject]
	if !known || me.Account != v.Account || sc.now.Sub(me.LastSeen) >= seenEvery {
		if !known {
			me = Person{Subject: v.Subject, Role: Member, Active: true, FirstSeen: sc.now}
			if v.Admin {
				me.Role = Admin
			}
		}
		me.Account, me.LastSeen = v.Account, sc.now
		if me, err = s.repo.SeePerson(ctx, me); err != nil {
			return nil, err
		}
		sc.people[v.Subject] = me
	}
	sc.me = me
	return sc, nil
}

// enter is meet for everything but Me (rule 4).
func (s *service) enter(ctx context.Context, v Visitor) (*scene, error) {
	sc, err := s.meet(ctx, v)
	if err == nil && !sc.me.Active {
		return nil, ErrInactive
	}
	return sc, err
}

func managesPeople(v Visitor, p Person) bool { return p.Active && (v.Admin || p.Role == Admin) }

func (s *service) Me(ctx context.Context, v Visitor) (Me, error) {
	sc, err := s.meet(ctx, v)
	if err != nil {
		return Me{}, err
	}
	unread, err := s.repo.Unread(ctx, v.Subject)
	if err != nil {
		return Me{}, err
	}
	return Me{Person: sc.me, CanManagePeople: managesPeople(v, sc.me), Unread: unread}, nil
}

func (s *service) Flow(ctx context.Context, v Visitor) ([]KindInfo, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return nil, err
	}
	var out []KindInfo
	for _, k := range Kinds() {
		info := KindInfo{Kind: k, Name: s.flow.kinds[k].Name, ReviewerRoles: s.flow.reviewerRoles(k),
			CreateFields: s.flow.createFields(k, sc.me), CreateNeeds: Ticket{}.missing(s.flow.opening(k, sc.me.Role).Needs, "")}
		for _, st := range s.flow.kinds[k].States {
			if !st.Retired {
				info.States = append(info.States, s.flow.view(k, st.Key))
			}
		}
		out = append(out, info)
	}
	return out, nil
}

func (s *service) People(ctx context.Context, v Visitor) ([]Person, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return nil, err
	}
	return sc.byName(), nil
}

func (s *service) SetPerson(ctx context.Context, v Visitor, c PersonChange) (Person, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return Person{}, err
	}
	old, ok := sc.people[c.Subject]
	if !ok {
		return Person{}, ErrNotFound
	}
	if old.Rev != c.Rev {
		return Person{}, ErrConflict
	}
	if !managesPeople(v, sc.me) || c.Subject == v.Subject && !c.Active {
		return Person{}, ErrForbidden
	}
	c.DisplayName = strings.TrimSpace(c.DisplayName)
	if !slices.Contains(Roles(), c.Role) || !plainLine(c.DisplayName, MaxDisplayName) {
		return Person{}, &InvalidError{}
	}
	return s.repo.SetPerson(ctx, c, sc.me)
}

func (s *service) Home(ctx context.Context, v Visitor) (Home, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return Home{}, err
	}
	// Everything that can be my turn or that I take part in; row says which.
	q, manager, anyQA := Inbox{Person: v.Subject}, sc.me.Role.Manager(), sc.anyQA()
	s.flow.each(func(ref StateRef, st stateFlow) {
		if st.Category == Closed {
			return
		}
		q.States = append(q.States, ref)
		switch {
		case st.Turn == SeatQA && (sc.me.Role == QA || manager && !anyQA):
			q.All = append(q.All, ref)
		case st.Turn != SeatQA && manager:
			q.Vacant = append(q.Vacant, SeatRef{ref, st.Turn})
		}
	})
	list, err := s.repo.Inbox(ctx, q)
	if err != nil {
		return Home{}, err
	}
	slices.SortFunc(list, urgency)
	var mine, review, waiting []Row
	for _, r := range sc.rows(list) {
		to := &waiting
		switch {
		case r.Turn == nil: // it was closed since
			continue
		case r.Turn.Mine && r.Turn.Seat == SeatReviewer:
			to = &review
		case r.Turn.Mine:
			to = &mine
		case !r.Ticket.takesPart(v.Subject):
			continue
		}
		if len(*to) < MaxHome {
			*to = append(*to, r)
		}
	}
	rows, err := s.homeRows(ctx, sc, slices.Concat(mine, review, waiting))
	if err != nil {
		return Home{}, err
	}
	m, r := len(mine), len(mine)+len(review)
	return Home{Mine: rows[:m:m], Review: rows[m:r:r], Waiting: rows[r:]}, nil
}

func (s *service) Tickets(ctx context.Context, v Visitor, q Query) (TicketPage, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return TicketPage{}, err
	}
	f, ok := s.filter(sc, q)
	if !ok {
		return TicketPage{}, &InvalidError{}
	}
	list, err := s.repo.List(ctx, f)
	if err != nil {
		return TicketPage{}, err
	}
	var page TicketPage
	if len(list) > PageSize {
		list = list[:PageSize]
		page.Next = cursorAt(list[PageSize-1], f.Order).String()
	}
	page.Tickets = sc.rows(list)
	return page, nil
}

// filter translates q; false if some part of it cannot be.
func (s *service) filter(sc *scene, q Query) (Filter, bool) {
	f := Filter{Words: strings.Fields(q.Text), Kind: q.Kind, States: []StateRef{}, Rank: q.Rank,
		Assignee: q.Assignee, Reporter: q.Reporter, Milestone: q.Milestone, Limit: PageSize + 1}
	for _, text := range []string{q.Text, q.Assignee, q.Holder, q.Reporter, q.Milestone} {
		if !plain(text, len(text)) {
			return f, false
		}
	}
	if q.Kind != "" && !slices.Contains(Kinds(), q.Kind) || q.Category != "" && !slices.Contains(Categories(), q.Category) ||
		q.Rank != "" && !slices.Contains(Ranks(), q.Rank) {
		return f, false
	}
	if len(f.Words) == 1 {
		if n, err := strconv.ParseUint(strings.TrimPrefix(f.Words[0], "#"), 10, 63); err == nil {
			f.Number = int64(n)
		}
	}
	known, holder := false, Holder{Person: q.Holder}
	if q.Holder == Nobody {
		holder.Person = ""
	}
	s.flow.each(func(ref StateRef, st stateFlow) {
		known = known || q.State == st.Key
		if st.Category == Review {
			holder.Reviewing = append(holder.Reviewing, ref)
		}
		open := q.Category != "" || q.State != "" || st.Category != Closed
		if open && (q.Category == "" || q.Category == st.Category) && (q.State == "" || q.State == st.Key) {
			f.States = append(f.States, ref)
		}
	})
	if q.State != "" && !known {
		return f, false
	}
	if !sc.narrow(&f, q.Scope) {
		return f, false
	}
	if q.Holder != "" {
		f.Holder, f.Open = &holder, true
	}
	order, ok := sc.order(q)
	if !ok {
		return f, false
	}
	f.Order = order
	if q.After != "" {
		after, ok := parseCursor(q.After, order)
		if !ok {
			return f, false
		}
		f.After = &after
	}
	return f, true
}

func (s *service) Ticket(ctx context.Context, v Visitor, id int64) (Detail, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return Detail{}, err
	}
	r, err := s.repo.Load(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	return sc.detail(r), nil
}

var keyOfCreate = regexp.MustCompile(`^[A-Za-z0-9_-]*$`)

func (s *service) Create(ctx context.Context, v Visitor, k Kind, c Changes, key string) (Detail, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return Detail{}, err
	}
	if !slices.Contains(Kinds(), k) || len(key) > MaxKey || !keyOfCreate.MatchString(key) {
		return Detail{}, &InvalidError{}
	}
	if err := permit(c, s.flow.createFields(k, sc.me), nil); err != nil {
		return Detail{}, err
	}
	start := s.flow.opening(k, sc.me.Role)
	t := Ticket{Rev: 1, Kind: k, State: start.State, Reporter: v.Subject, Created: sc.now, Updated: sc.now}
	var barred []string
	if s.flow.view(k, t.State).Category == Review {
		barred = []string{v.Subject}
	}
	if _, err := sc.apply(&t, c, "", nil, start.Needs, barred...); err != nil {
		return Detail{}, err
	}
	r, err := s.repo.Create(ctx, t, key, Event{At: sc.now, Actor: v.Subject, Kind: Created, To: t.State}, sc.recipients(t, true, nil))
	if err != nil {
		return Detail{}, err
	}
	return sc.detail(r), nil
}

// current reads a ticket about to be changed.
func (s *service) current(ctx context.Context, v Visitor, id, rev int64) (*scene, Record, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return nil, Record{}, err
	}
	r, err := s.repo.Load(ctx, id)
	if err == nil && r.Ticket.Rev != rev {
		err = ErrConflict
	}
	return sc, r, err
}

func (s *service) Edit(ctx context.Context, v Visitor, id, rev int64, c Changes, note string) (Detail, error) {
	sc, r, err := s.current(ctx, v, id, rev)
	if err != nil {
		return Detail{}, err
	}
	t := r.Ticket
	if s.flow.view(t.Kind, t.State).Category == Closed {
		return Detail{}, ErrForbidden
	}
	if err := permit(c, s.flow.editable(t, sc.me), nil); err != nil {
		return Detail{}, err
	}
	sender, worker := s.flow.sending(r)
	changes, err := sc.apply(&t, c, note, nil, []Need{Note}, sender, worker)
	if err != nil {
		return Detail{}, err
	}
	if len(changes) > 0 {
		t.Updated = sc.now
		e := Event{Ticket: id, At: sc.now, Actor: v.Subject, Kind: Edited, Note: note, Changes: changes}
		if r, err = s.repo.Update(ctx, t, e, nil); err != nil {
			return Detail{}, err
		}
	}
	return sc.detail(r), nil
}

func (s *service) Act(ctx context.Context, v Visitor, id, rev int64, action string, c Changes, note string, mentions []Mention) (Detail, error) {
	sc, r, err := s.current(ctx, v, id, rev)
	if err != nil {
		return Detail{}, err
	}
	t := r.Ticket
	a, ok := s.flow.action(t.Kind, t.State, action)
	if !ok {
		return Detail{}, ErrUnavailable
	}
	if !a.may(t, sc.me) {
		return Detail{}, ErrForbidden
	}
	if err := permit(c, s.flow.editable(t, sc.me), a.Needs); err != nil {
		return Detail{}, err
	}
	sender, worker := "", "" // of the review this leads to, or ends well (rules 14 and 17)
	switch to, _ := s.flow.state(t.Kind, a.To); {
	case s.flow.sends(t, a):
		sender, worker = v.Subject, t.Assignee
	case to.Category == Review || to.Outcome == outcomeDone:
		sender, worker = s.flow.sending(r)
	}
	changes, err := sc.apply(&t, c, note, mentions, a.Needs, sender, worker)
	if err != nil {
		return Detail{}, err
	}
	e := Event{Ticket: id, At: sc.now, Actor: v.Subject, Kind: Moved, Action: a.Key, From: t.State, To: a.To, Note: unblank(note), Changes: changes, Mentions: mentions}
	t.State, t.Updated, t.Closed = a.To, sc.now, time.Time{}
	if s.flow.view(t.Kind, t.State).Category == Closed {
		t.Closed = sc.now
	}
	if r, err = s.repo.Update(ctx, t, e, sc.recipients(t, true, mentions)); err != nil {
		return Detail{}, err
	}
	return sc.detail(r), nil
}

func (s *service) Comment(ctx context.Context, v Visitor, id int64, text string, mentions []Mention) (EventView, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return EventView{}, err
	}
	t, err := s.repo.Ticket(ctx, id)
	if err != nil {
		return EventView{}, err
	}
	if !plain(text, MaxNote) || !sc.mentionable(text, mentions) {
		return EventView{}, &InvalidError{}
	}
	if unblank(text) == "" {
		return EventView{}, &MissingError{[]Need{Note}}
	}
	e, err := s.repo.Comment(ctx, Event{Ticket: id, At: sc.now, Actor: v.Subject, Kind: Commented, Note: text, Mentions: mentions}, sc.recipients(t, false, mentions))
	if err != nil {
		return EventView{}, err
	}
	return sc.event(t.Kind, e), nil
}

func (s *service) AddFile(ctx context.Context, v Visitor, id int64, name string, raw []byte) (FileView, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return FileView{}, err
	}
	t, err := s.repo.Ticket(ctx, id)
	if err != nil {
		return FileView{}, err
	}
	category := s.flow.view(t.Kind, t.State).Category
	if category == Closed {
		return FileView{}, ErrForbidden
	}
	if len(raw) > MaxFileBytes {
		return FileView{}, ErrFileTooLarge
	}
	is := fileType(raw)
	if is == "" {
		return FileView{}, ErrFileType
	}
	f := File{ID: newFileID(), Ticket: id, Name: fileName(name), Type: is, Size: len(raw), AddedBy: v.Subject, Added: sc.now}
	e := Event{Ticket: id, At: sc.now, Actor: v.Subject, Kind: FileAdded, Note: f.Name}
	if err := s.repo.AddFile(ctx, f, raw, MaxFiles, e); err != nil {
		return FileView{}, err
	}
	return sc.file(f, category), nil
}

func (s *service) RemoveFile(ctx context.Context, v Visitor, file string) error {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return err
	}
	f, err := s.file(ctx, file)
	if err != nil {
		return err
	}
	t, err := s.repo.Ticket(ctx, f.Ticket)
	if err != nil {
		return err
	}
	if !sc.file(f, s.flow.view(t.Kind, t.State).Category).Removable {
		return ErrForbidden
	}
	return s.repo.RemoveFile(ctx, file, Event{Ticket: t.ID, At: sc.now, Actor: v.Subject, Kind: FileRemoved, Note: f.Name})
}

func (s *service) OpenFile(ctx context.Context, v Visitor, file string) (File, []byte, error) {
	if _, err := s.enter(ctx, v); err != nil {
		return File{}, nil, err
	}
	f, err := s.file(ctx, file)
	if err != nil {
		return File{}, nil, err
	}
	raw, err := s.repo.FileBytes(ctx, file)
	if err != nil {
		return File{}, nil, err
	}
	return f, raw, nil
}

var fileIDFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

func newFileID() string {
	b := make([]byte, 16)
	rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// file is a file that has not been removed.
func (s *service) file(ctx context.Context, id string) (File, error) {
	if !fileIDFormat.MatchString(id) {
		return File{}, ErrNotFound
	}
	f, err := s.repo.File(ctx, id)
	if err != nil {
		return File{}, err
	}
	if !f.Removed.IsZero() {
		return File{}, ErrNotFound
	}
	return f, nil
}

// fileType is what raw is, if it is one of FileTypes (rule 27).
func fileType(raw []byte) string {
	is := http.DetectContentType(raw)
	if !slices.Contains(FileTypes(), is) {
		return ""
	}
	// Every Matroska file is called video/webm; a real one says so at its start.
	if is == "video/webm" && !bytes.Contains(raw[:min(len(raw), 64)], []byte("webm")) {
		return ""
	}
	return is
}

// fileName is the base name of an upload without control characters and those
// that turn the direction of text, cut to MaxFileName (rule 27). One of which
// nothing is left is called file.
func fileName(name string) string {
	name = strings.ToValidUTF8(name, "")
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, name))
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	if all := []rune(name); len(all) > MaxFileName {
		ext := []rune(path.Ext(name))
		if len(ext) > 20 { // not an extension
			ext = nil
		}
		name = string(all[:MaxFileName-len(ext)]) + string(ext)
	}
	return name
}

func (s *service) Notices(ctx context.Context, v Visitor) (NoticeList, error) {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return NoticeList{}, err
	}
	list, err := s.repo.Notices(ctx, v.Subject, MaxNotices)
	if err != nil {
		return NoticeList{}, err
	}
	unread, err := s.repo.Unread(ctx, v.Subject)
	if err != nil {
		return NoticeList{}, err
	}
	out := NoticeList{Unread: unread}
	for _, n := range list {
		if n.Daily != nil {
			out.Notices = append(out.Notices, Notice{ID: n.ID, Reason: n.Reason, Read: n.Read, Daily: n.Daily, By: sc.who(n.Daily.Author)})
			continue
		}
		out.Notices = append(out.Notices, Notice{ID: n.ID, Reason: n.Reason, Read: n.Read, Title: n.Title, Event: sc.event(n.Kind, n.Event)})
	}
	return out, nil
}

func (s *service) ReadNotices(ctx context.Context, v Visitor, from, upTo int64) error {
	sc, err := s.enter(ctx, v)
	if err != nil {
		return err
	}
	return s.repo.ReadNotices(ctx, v.Subject, from, upTo, sc.now)
}
