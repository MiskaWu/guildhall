package trackertest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"guildhall/internal/tracker"
)

// This file drives a Service and the model side by side.

// Open returns a Service with the built-in flow over an empty Repository and
// the given clock. It is called once for every world the model builds, each
// in a test of its own, and can call t.Parallel if the worlds share nothing.
type Open func(t *testing.T, now func() time.Time) tracker.Service

// Size is how much of the model RunModel goes through.
type Size struct {
	Walks int // random histories, of 40 requests each
	// OneSeating tries one of the seatings in each state, the next one every
	// time, instead of all of them. The rules are the same code over every
	// Repository, so a slow one need not repeat all of it.
	OneSeating bool
}

// RunModel checks the Service against the model: every state with every
// identity and every action and field, what values are allowed, files,
// people, lists and notices, and then walks random histories.
// After every request that changed something, everybody's view of everything is
// compared. A failure prints the requests that led to it.
func RunModel(t *testing.T, open Open, size Size) {
	// The quick ones come first.
	for _, c := range []struct {
		name string
		run  func(*testing.T, Open)
	}{
		{"opening", openings}, {"values", values}, {"not text", notText}, {"files", files}, {"people", people}, {"inactive", inactive},
		{"nobody left", nobodyLeft}, {"handing on", handingOn}, {"lists", lists}, {"notices", notices},
		{"handoffs", handoffs}, {"reading tickets", readTickets}, {"late", lateness}, {"at once", atOnce},
		{"mentions", mentions}, {"links", links},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, open) })
	}
	for i := range size.Walks {
		t.Run(fmt.Sprint("walk/", i), func(t *testing.T) { walk(t, open, uint64(i)) })
	}
	states := 0
	for _, k := range kinds {
		for _, s := range k.stages {
			seatings := seatings
			switch {
			case size.OneSeating:
				seatings = seatings[states%len(seatings):][:1]
			case k.kind == tracker.Improvement:
				seatings = seatings[:1] // it moves as a task does
			}
			states++
			for _, seats := range seatings {
				t.Run(fmt.Sprintf("matrix/%s/%s/%s", k.kind, s.key, seats.name), func(t *testing.T) { matrix(t, open, k, s.key, seats) })
			}
		}
	}
}

// The people of every world. root and site are administrators of the site;
// site has role member all the same. gone is deactivated, and nobody never
// logged in.
var cast = []struct {
	subject string
	role    tracker.Role
	display string
	active  bool
}{
	{"root", tracker.Admin, "", true},
	{"rep", tracker.Member, "回報的人", true},
	{"dev", tracker.Member, "", true},
	{"member", tracker.Member, "", true},
	{"qa1", tracker.QA, "測試一", true},
	{"qa2", tracker.QA, "", true},
	{"pm", tracker.PM, "", true},
	{"producer", tracker.Producer, "", true},
	{"admin", tracker.Admin, "", true},
	{"site", tracker.Member, "", true},
	{"gone", tracker.Member, "", false},
}

func siteAdmin(subject string) bool { return subject == "root" || subject == "site" }

// call is a request that can change something.
type call struct {
	op     string
	by     string
	ticket int  // its number in the model
	stale  bool // name another Rev than the current one
	kind   tracker.Kind
	key    string // of create
	action string
	set    map[tracker.Field]string
	note   string
	person tracker.PersonChange
	upload sample
	file   string // ID
	// of a comment or an action
	mentions []tracker.Mention
	other    int // of link and unlink: the number of the other ticket
}

const (
	opSetPerson  = "setPerson"
	opCreate     = "create"
	opEdit       = "edit"
	opAct        = "act"
	opComment    = "comment"
	opAddFile    = "addFile"
	opRemoveFile = "removeFile"
	opLink       = "link"
	opUnlink     = "unlink"
)

func (c call) String() string {
	short := func(s string) string {
		if r := []rune(s); len(r) > 40 {
			return fmt.Sprintf("%q… (%d)", string(r[:20]), len(r))
		}
		return fmt.Sprintf("%q", s)
	}
	out := c.by + " " + c.op
	switch c.op {
	case opSetPerson:
		return out + fmt.Sprintf(" %+v stale=%v", c.person, c.stale)
	case opCreate:
		out += " " + string(c.kind) + " " + c.key
	default:
		out += fmt.Sprint(" #", c.ticket)
	}
	if c.stale {
		out += " (stale)"
	}
	out += " " + c.action + c.upload.name + c.file
	for _, f := range slices.Sorted(maps.Keys(c.set)) {
		out += " " + string(f) + "=" + short(c.set[f])
	}
	if c.note != "" {
		out += " note=" + short(c.note)
	}
	if len(c.mentions) > 0 {
		out += fmt.Sprintf(" mentions=%+v", c.mentions)
	}
	if c.other != 0 {
		out += fmt.Sprint(" other=#", c.other)
	}
	return out
}

// ids are the numbers the Service gave to what the model counts.
type ids struct {
	ticket []int64
	event  map[int]int64 // by fact
}

// play is a Service, and what everything it accepted adds up to.
type play struct {
	t     *testing.T
	svc   tracker.Service
	clock time.Time
	step  time.Duration
	now   *world
	ids   ids
	names map[string]string    // the account names logins say now
	asked map[string]time.Time // each person's last request
	raw   map[string][]byte    // the bytes of each file
	trace []string
	quiet bool // only the asking person looks
}

var taipei = time.FixedZone("UTC+8", 8*3600)

// start opens a world with its cast.
func start(t *testing.T, open Open) *play {
	t.Helper()
	p := &play{t: t, step: 7*time.Second + 1234567, clock: time.Date(2026, 12, 24, 9, 30, 0, 987654321, taipei),
		now: newWorld(), ids: ids{event: map[int]int64{}}, names: map[string]string{}, asked: map[string]time.Time{}, raw: map[string][]byte{}}
	p.svc = open(t, func() time.Time { return p.clock })
	for _, c := range cast {
		p.names[c.subject] = c.subject + "-account"
		p.visitor(c.subject)
		if _, err := p.svc.Me(t.Context(), p.visitor(c.subject)); err != nil {
			t.Fatalf("the first request of %s: %v", c.subject, err)
		}
	}
	p.usual()
	return p
}

// usual gives everybody the role and state they have in cast.
func (p *play) usual() {
	p.t.Helper()
	for _, c := range cast {
		if now := p.now.people[c.subject]; now.Role != c.role || now.DisplayName != c.display || now.Active != c.active {
			p.must(call{op: opSetPerson, by: "root", person: tracker.PersonChange{Subject: c.subject, Role: c.role, DisplayName: c.display, Active: c.active}})
		}
	}
}

func (p *play) fail(format string, args ...any) {
	p.t.Helper()
	from := max(0, len(p.trace)-60)
	p.t.Fatalf("MODEL: %s\nafter:\n  %s", fmt.Sprintf(format, args...), strings.Join(p.trace[from:], "\n  "))
}

func (p *play) time() time.Time { return p.clock.UTC().Truncate(time.Microsecond) }

func (p *play) add(f fact) int {
	f.at = p.time()
	return p.now.happen(f)
}

// visitor is subject making a request now, which is what creates and renames
// people (rule 2).
func (p *play) visitor(subject string) tracker.Visitor {
	if old := p.now.people[subject]; old == nil || old.Account != p.names[subject] {
		role := tracker.Member
		if siteAdmin(subject) {
			role = tracker.Admin
		}
		p.add(fact{what: seen, subject: subject, account: p.names[subject], role: role})
	}
	p.asked[subject] = p.time()
	return tracker.Visitor{Subject: subject, Account: p.names[subject], Admin: siteAdmin(subject)}
}

// tell describes an answer as verdict.String does.
func tell(err error) string {
	if err == nil {
		return "ok"
	}
	v := verdict{}
	for _, known := range []error{tracker.ErrNotFound, tracker.ErrInactive, tracker.ErrConflict, tracker.ErrUnavailable, tracker.ErrForbidden, tracker.ErrInvalid,
		tracker.ErrSelfReview, tracker.ErrMissing, tracker.ErrFileTooLarge, tracker.ErrFileType, tracker.ErrTooManyFiles, tracker.ErrTooManyLinks} {
		if errors.Is(err, known) {
			v.err = known
		}
	}
	if v.err == nil {
		return "not an error of the contract: " + err.Error()
	}
	if invalid := (*tracker.InvalidError)(nil); errors.As(err, &invalid) {
		v.fields = invalid.Fields
	}
	if missing := (*tracker.MissingError)(nil); errors.As(err, &missing) {
		v.needs = missing.Needs
	}
	return v.String()
}

var nothing = regexp.MustCompile(`: (null|\[\]|\{\})(,?)\n`)

// alike is reflect.DeepEqual, except that no slice or map is like an empty one.
func alike(a, b reflect.Value) bool {
	if a.Type() != b.Type() {
		return false
	}
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return alike(a.Elem(), b.Elem())
	case reflect.Struct:
		if a.Type() == reflect.TypeFor[time.Time]() {
			return a.Interface() == b.Interface() // UTC, too
		}
		for i := range a.NumField() {
			if !alike(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !alike(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Map:
		if a.Len() != b.Len() {
			return false
		}
		for _, k := range a.MapKeys() {
			if v := b.MapIndex(k); !v.IsValid() || !alike(a.MapIndex(k), v) {
				return false
			}
		}
		return true
	}
	return a.Equal(b)
}

func shown(v any) string {
	raw, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		panic(err)
	}
	return nothing.ReplaceAllString(string(raw)+"\n", ": none$2\n")
}

// same compares two views; no slice, an empty one and an empty map are alike.
func (p *play) same(what string, want, got any) {
	if alike(reflect.ValueOf(want), reflect.ValueOf(got)) {
		return
	}
	p.t.Helper()
	a, b := shown(want), shown(got)
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			from := max(0, i-12)
			p.fail("%s\nexpected %s\ngot      %s\nin\n%s", what, x[i], y[i], strings.Join(y[from:min(len(y), i+3)], "\n"))
		}
	}
	p.fail("%s\nexpected %s\ngot      %s", what, a, b)
}

// learn takes the IDs of a ticket's events from the first view that has them.
func (p *play) learn(t *history, got tracker.Detail) {
	p.t.Helper()
	last := int64(0)
	for i, e := range got.Events {
		if i < len(t.events) && p.ids.event[t.events[i].fact] == 0 {
			p.ids.event[t.events[i].fact] = e.ID
		}
		if e.ID <= last {
			p.fail("event %d of ticket %d has ID %d, the one before it %d", i, t.n, e.ID, last)
		}
		last = e.ID
	}
}

var fileID = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// do makes a request and compares the answer; if it changed something, also
// what everybody sees of the ticket, and if not, what the asking person sees.
func (p *play) do(c call) verdict {
	p.t.Helper()
	ctx := p.t.Context()
	p.clock = p.clock.Add(p.step)
	v := p.visitor(c.by)
	want, f := p.now.judge(c)
	p.trace = append(p.trace, fmt.Sprintf("%-60s => %s", c, want))

	id, rev := p.idOf(c.ticket), int64(1)
	if c.ticket > 0 && c.ticket <= len(p.ids.ticket) {
		rev = p.now.tickets[c.ticket-1].Rev
	}
	if who := p.now.people[c.person.Subject]; c.op == opSetPerson && who != nil {
		rev = who.Rev
	}
	if c.stale && rev > 1 {
		rev--
	} else if c.stale {
		rev++
	}
	c.person.Rev = rev
	set := tracker.Changes(maps.Clone(c.set))
	var (
		d    tracker.Detail
		e    tracker.EventView
		who  tracker.Person
		file tracker.FileView
		err  error
	)
	switch c.op {
	case opSetPerson:
		who, err = p.svc.SetPerson(ctx, v, c.person)
	case opCreate:
		d, err = p.svc.Create(ctx, v, c.kind, set, c.key)
	case opEdit:
		d, err = p.svc.Edit(ctx, v, id, rev, set, c.note)
	case opAct:
		d, err = p.svc.Act(ctx, v, id, rev, c.action, set, c.note, c.mentions)
	case opComment:
		e, err = p.svc.Comment(ctx, v, id, c.note, c.mentions)
	case opAddFile:
		file, err = p.svc.AddFile(ctx, v, id, c.upload.name, c.upload.raw)
	case opRemoveFile:
		err = p.svc.RemoveFile(ctx, v, c.file)
	case opLink:
		d, err = p.svc.Link(ctx, v, id, p.idOf(c.other))
	case opUnlink:
		d, err = p.svc.Unlink(ctx, v, id, p.idOf(c.other))
	}
	if got := tell(err); got != want.String() {
		p.fail("%s\nexpected %s\ngot      %s", c, want, got)
	}
	if f == nil {
		if c.op == opCreate {
			c.ticket = p.now.opened[[2]string{c.by, c.key}]
		}
		if want.err == nil {
			p.same("the answer to "+c.String(), p.now.detail(c.by, p.now.tickets[c.ticket-1], &p.ids), d)
		}
		p.see(c.by, c.ticket)
		return want
	}
	f.by = c.by
	switch c.op {
	case opCreate:
		if n := len(p.ids.ticket); n > 0 && d.Ticket.ID <= p.ids.ticket[n-1] || d.Ticket.ID < 1 {
			p.fail("the new ticket has number %d", d.Ticket.ID)
		}
		p.ids.ticket = append(p.ids.ticket, d.Ticket.ID)
	case opAddFile:
		if _, taken := p.raw[file.ID]; taken || !fileID.MatchString(file.ID) {
			p.fail("the new file has ID %q", file.ID)
		}
		p.raw[file.ID] = c.upload.raw
		f.file.ID, f.file.Ticket, f.file.Added = file.ID, id, p.time()
	}
	n := p.add(*f)
	if f.other != 0 { // the other side of it
		back := *f
		back.ticket, back.other = f.other, f.ticket
		p.add(back)
	}
	switch c.op {
	case opSetPerson:
		if late := p.asked[c.person.Subject].Sub(who.LastSeen); late < 0 || late >= time.Hour {
			p.fail("%s was seen %s, their last request was %s", c.person.Subject, who.LastSeen, p.asked[c.person.Subject])
		}
		who.LastSeen = time.Time{}
		p.same("the answer to "+c.String(), *p.now.people[c.person.Subject], who)
		return want
	case opComment:
		p.ids.event[n] = e.ID
		t := p.now.tickets[c.ticket-1]
		p.same("the answer to "+c.String(), p.now.eventView(t, t.events[len(t.events)-1], &p.ids), e)
	case opAddFile:
		t := p.now.tickets[c.ticket-1]
		p.same("the answer to "+c.String(), p.now.fileView(c.by, t, t.files[len(t.files)-1]), file)
	case opCreate, opEdit, opAct, opLink, opUnlink:
		t := p.now.tickets[f.ticket-1]
		p.learn(t, d)
		p.same("the answer to "+c.String(), p.now.detail(c.by, t, &p.ids), d)
	}
	for _, who := range cast {
		if !p.quiet {
			p.see(who.subject, f.ticket)
			p.see(who.subject, f.other)
		}
	}
	return want
}

// idOf is the ID of a ticket the model counts, or one there is not.
func (p *play) idOf(ticket int) int64 {
	if ticket < 1 || ticket > len(p.ids.ticket) {
		return int64(1)<<40 + int64(ticket)
	}
	return p.ids.ticket[ticket-1]
}

// must makes a request the model expects to succeed.
func (p *play) must(c call) {
	p.t.Helper()
	if v := p.do(c); v.err != nil {
		p.fail("the case is wrong: %s is %s", c, v)
	}
}

// see compares subject's view of a ticket.
func (p *play) see(subject string, ticket int) {
	p.t.Helper()
	if ticket < 1 || ticket > len(p.now.tickets) {
		return
	}
	v := p.visitor(subject)
	d, err := p.svc.Ticket(p.t.Context(), v, p.ids.ticket[ticket-1])
	if !p.now.active(subject) {
		if !errors.Is(err, tracker.ErrInactive) {
			p.fail("%s is deactivated and sees ticket %d: %v", subject, ticket, err)
		}
		return
	}
	if err != nil {
		p.fail("%s sees ticket %d: %v", subject, ticket, err)
	}
	t := p.now.tickets[ticket-1]
	p.learn(t, d)
	p.same(fmt.Sprintf("ticket %d as %s sees it", ticket, subject), p.now.detail(subject, t, &p.ids), d)
}

// look compares what everybody sees outside a ticket.
func (p *play) look() {
	p.t.Helper()
	for _, c := range cast {
		p.lookAs(c.subject)
	}
}

func (p *play) lookAs(subject string) {
	p.t.Helper()
	ctx, v := p.t.Context(), p.visitor(subject)
	me, err := p.svc.Me(ctx, v)
	p.fine(err, subject, "Me")
	if late := p.time().Sub(me.Person.LastSeen); late < 0 || late >= time.Hour {
		p.fail("%s asks at %s and was last seen %s", subject, p.time(), me.Person.LastSeen)
	}
	me.Person.LastSeen = time.Time{}
	list, _ := p.now.noticeList(subject, &p.ids)
	active := p.now.active(subject)
	p.same("Me of "+subject, tracker.Me{Person: *p.now.people[subject], Unread: list.Unread,
		CanManagePeople: active && (siteAdmin(subject) || p.now.role(subject) == tracker.Admin)}, me)
	home, err := p.svc.Home(ctx, v)
	if !active {
		if !errors.Is(err, tracker.ErrInactive) {
			p.fail("%s is deactivated and has a Home: %v", subject, err)
		}
		return
	}
	p.fine(err, subject, "Home")
	p.same("Home of "+subject, p.now.home(subject, &p.ids), home)

	got, err := p.svc.Notices(ctx, v)
	p.fine(err, subject, "Notices")
	last := int64(1) << 62
	for i := range got.Notices {
		n := &got.Notices[i]
		if n.ID >= last || n.ID < 1 {
			p.fail("notice %d of %s has ID %d, the newer one %d", i, subject, n.ID, last)
		}
		last, n.ID = n.ID, 0
	}
	p.same("Notices of "+subject, list, got)

	everybody, err := p.svc.People(ctx, v)
	p.fine(err, subject, "People")
	for i := range everybody {
		e := &everybody[i]
		if late := p.asked[e.Subject].Sub(e.LastSeen); late < 0 || late >= time.Hour {
			p.fail("%s was seen %s, their last request was %s", e.Subject, e.LastSeen, p.asked[e.Subject])
		}
		e.LastSeen = time.Time{}
	}
	p.same("People", p.now.everybody(), everybody)
	flow, err := p.svc.Flow(ctx, v)
	p.fine(err, subject, "Flow")
	p.same("Flow of "+subject, p.now.flow(subject), flow)
	p.counts(subject)
	p.list(subject, tracker.Query{})
}

func (p *play) fine(err error, subject, what string) {
	p.t.Helper()
	if err != nil {
		p.fail("%s of %s: %v", what, subject, err)
	}
}

// list compares every page of a query.
func (p *play) list(subject string, q tracker.Query) int {
	p.t.Helper()
	var got []tracker.Row
	for page := 1; ; page++ {
		l, err := p.svc.Tickets(p.t.Context(), p.visitor(subject), q)
		p.fine(err, subject, fmt.Sprintf("Tickets %+v", q))
		got = append(got, l.Tickets...)
		if l.Next == "" {
			break
		}
		if len(got) != page*50 {
			p.fail("page %d of %+v ends after %d tickets", page, q, len(got))
		}
		q.After = l.Next
	}
	q.After = ""
	want := p.now.list(subject, p.day(), q, &p.ids)
	p.same(fmt.Sprintf("Tickets %+v", q), want, got)
	return len(want)
}

// markRead reads subject's notices up to the i-th newest, or only that one.
func (p *play) markRead(subject string, i int, one bool) {
	p.t.Helper()
	ctx, v := p.t.Context(), p.visitor(subject)
	got, err := p.svc.Notices(ctx, v)
	p.fine(err, subject, "Notices")
	_, facts := p.now.noticeList(subject, &p.ids)
	if len(got.Notices) != len(facts) {
		p.fail("%s has %d notices, expected %d", subject, len(got.Notices), len(facts))
	}
	if len(facts) == 0 {
		return
	}
	i %= len(facts)
	p.trace = append(p.trace, fmt.Sprintf("%s reads the notices up to the %d-th newest (only that one: %v)", subject, i, one))
	from, first := int64(0), 0
	if one {
		from, first = got.Notices[i].ID, facts[i]
	}
	p.fine(p.svc.ReadNotices(ctx, v, from, got.Notices[i].ID), subject, "ReadNotices")
	p.add(fact{what: read, subject: subject, from: first, upTo: facts[i]})
}

// Every state, every identity, every action and field.

type seating struct {
	name                         string
	reporter, assignee, reviewer string
	then                         func(p *play, ticket int) // once the ticket is in its state
}

func become(subject string, role tracker.Role, active bool) func(*play, int) {
	return func(p *play, _ int) {
		p.must(call{op: opSetPerson, by: "root", person: tracker.PersonChange{Subject: subject, Role: role, Active: active}})
	}
}

var seatings = []seating{
	{"three people", "rep", "dev", "qa1", nil},
	{"my own ticket", "dev", "dev", "pm", nil},
	{"people with roles", "producer", "qa2", "admin", nil},
	{"the reporter left", "rep", "dev", "qa1", become("rep", tracker.Member, false)},
	{"the assignee left", "rep", "dev", "qa1", become("dev", tracker.Member, false)},
	{"the reviewer left", "rep", "dev", "qa1", become("qa1", tracker.QA, false)},
	{"the reviewer has another role now", "rep", "dev", "qa1", become("qa1", tracker.Member, true)},
	{"empty seats", "rep", "dev", "qa1", func(p *play, n int) {
		for _, f := range []tracker.Field{tracker.Assignee, tracker.Reviewer} {
			if p.now.canChange("pm", p.now.tickets[n-1], f) {
				p.must(call{op: opEdit, by: "pm", ticket: n, set: map[tracker.Field]string{f: ""}, note: "空出來"})
			}
		}
	}},
}

// ways lists the actions that lead to each state, as "who action".
var ways = map[tracker.Kind]map[string]string{
	tracker.Bug: {
		"triage": "", "need_info": "pm ask", "ready": "pm accept", "fixing": "pm accept,assignee start",
		"verify": "pm accept,assignee submit", "failed": "pm accept,assignee submit,reviewer fail",
		"done": "pm accept,assignee submit,reviewer pass", "invalid": "pm dismiss",
	},
	tracker.Task: {
		"todo": "", "doing": "assignee start", "review": "assignee submit", "returned": "assignee submit,reviewer fail",
		"done": "assignee submit,reviewer pass", "dropped": "pm drop",
	},
}

// build opens a ticket and takes it to a state, everybody being as usual.
func (p *play) build(k tracker.Kind, state string, s seating) int {
	p.t.Helper()
	p.usual()
	p.must(call{op: opCreate, by: s.reporter, kind: k, set: map[tracker.Field]string{tracker.Title: "存檔後閃退"}})
	n := len(p.now.tickets)
	full := map[tracker.Field]string{tracker.Assignee: s.assignee, tracker.Reviewer: s.reviewer}
	if k == tracker.Bug {
		full[tracker.Rank], full[tracker.FixedVersion] = "A", "v1.2"
	} else {
		full[tracker.Acceptance] = "不再閃退"
	}
	p.must(call{op: opEdit, by: "pm", ticket: n, set: full, note: "分派"})
	way := ways[k]
	if way == nil {
		way = ways[tracker.Task]
	}
	for _, w := range strings.FieldsFunc(way[state], func(r rune) bool { return r == ',' }) {
		who, action, _ := strings.Cut(w, " ")
		who = map[string]string{"assignee": s.assignee, "reviewer": s.reviewer, "pm": "pm"}[who]
		p.must(call{op: opAct, by: who, ticket: n, action: action, note: "如說明"})
	}
	if got := p.now.tickets[n-1].State; got != state {
		p.fail("the case is wrong: it leads to %s, not %s", got, state)
	}
	if s.then != nil {
		s.then(p, n)
	}
	return n
}

// other is a valid new value for each field.
var other = map[tracker.Field]string{
	tracker.Title: "改過的標題", tracker.Body: "第一行\n第二行", tracker.Steps: "一\n二", tracker.Actual: "閃退", tracker.Expected: "不閃退",
	tracker.Acceptance: "連續存檔十次都正常", tracker.Rank: "S", tracker.Priority: "high", tracker.Project: "主程式", tracker.Milestone: "M2",
	tracker.FoundVersion: "v1.1", tracker.FixedVersion: "v1.3", tracker.Due: "2027-01-31", tracker.Assignee: "member", tracker.Reviewer: "qa2",
}

func matrix(t *testing.T, open Open, k kindTable, state string, s seating) {
	var actions []string
	for _, s := range k.stages {
		for _, m := range s.moves {
			if !slices.Contains(actions, m.key) {
				actions = append(actions, m.key)
			}
		}
	}
	actions = append(actions, "nonsense")
	p := start(t, open)
	p.must(call{op: opCreate, by: "member", kind: tracker.Task, set: map[tracker.Field]string{tracker.Title: "別人的單"}})
	stranger := len(p.now.tickets)
	n := p.build(k.kind, state, s)
	p.look()
	try := func(c call) {
		c.ticket = n
		if before := p.now.facts; p.do(c).err == nil && p.now.facts > before {
			p.quiet = true // everybody looked the first time
			n = p.build(k.kind, state, s)
			p.quiet = false
		}
	}
	for _, who := range cast {
		for _, action := range actions {
			// Everything any action of that name needs, and nothing it does not.
			full, there := map[tracker.Field]string{}, false
			for _, m := range stageOf(k.kind, state).moves {
				there = there || m.key == action
				for _, need := range m.needs {
					if m.key == action && need != note {
						full[tracker.Field(need)] = other[tracker.Field(need)]
					}
				}
			}
			more := maps.Clone(full)
			more[tracker.Title] = other[tracker.Title]
			emptied := map[tracker.Field]string{}
			for f := range full {
				emptied[f] = ""
			}
			base := call{op: opAct, by: who.subject, action: action}
			if !there {
				base.note = "原因"
				try(base)
				continue
			}
			for _, set := range []map[tracker.Field]string{nil, emptied, more, full} {
				for _, why := range []string{"", "原因"} {
					c := base
					c.set, c.note = set, why
					try(c)
				}
			}
			base.set, base.note, base.stale = full, "原因", true
			try(base)
		}
		for _, f := range tracker.Fields() {
			try(call{op: opEdit, by: who.subject, set: map[tracker.Field]string{f: other[f]}, note: "更正"})
		}
		try(call{op: opEdit, by: who.subject, note: "什麼都沒改"})
		try(call{op: opComment, by: who.subject, note: "看一下"})
		try(call{op: opAddFile, by: who.subject, upload: samples[0]})
		try(call{op: opLink, by: who.subject, other: stranger})
		try(call{op: opUnlink, by: who.subject, other: stranger})
	}
	p.look()
}

func openings(t *testing.T, open Open) {
	p := start(t, open)
	for _, who := range cast {
		for _, k := range kinds {
			base := map[tracker.Field]string{tracker.Title: "新的單"}
			p.do(call{op: opCreate, by: who.subject, kind: k.kind, set: base})
			p.do(call{op: opCreate, by: who.subject, kind: k.kind})
			for _, f := range tracker.Fields() {
				set := maps.Clone(base)
				set[f] = other[f]
				p.do(call{op: opCreate, by: who.subject, kind: k.kind, set: set})
			}
			for _, set := range []map[tracker.Field]string{
				{tracker.Assignee: "dev", tracker.Rank: "B"},
				{tracker.Assignee: "dev", tracker.Rank: "B", tracker.Reviewer: "qa2"},
				{tracker.Assignee: "pm", tracker.Rank: "B", tracker.Reviewer: "pm"},
				{tracker.Assignee: who.subject, tracker.Reviewer: "admin"},
			} {
				set[tracker.Title] = "有分派的單"
				p.do(call{op: opCreate, by: who.subject, kind: k.kind, set: set})
			}
		}
	}
	p.do(call{op: opCreate, by: "rep", kind: "story", set: map[tracker.Field]string{tracker.Title: "沒有這種"}})
	p.do(call{op: opCreate, by: "rep", kind: ""})
	p.look()
	// The same key is the same request, whatever it says now; the answer is
	// the ticket as it is now, and nobody is told again (rule 24).
	for _, by := range []string{"rep", "member", "rep"} {
		for _, key := range []string{"k", "K", strings.Repeat("-_", 32), strings.Repeat("x", 65), "a b", "a\nb", "鍵", "a\x00b"} {
			for _, title := range []string{"一次", "兩次"} {
				p.do(call{op: opCreate, by: by, kind: tracker.Bug, key: key, set: map[tracker.Field]string{tracker.Title: title}})
			}
		}
		p.must(call{op: opComment, by: "qa1", ticket: p.now.opened[[2]string{by, "k"}], note: "之後又發生的事"})
		p.do(call{op: opCreate, by: by, kind: tracker.Task, key: "k"}) // it still has to be one that could be opened
	}
	p.look()
}

// tried lists values for each field, good and bad.
func tried(f tracker.Field) []string {
	switch f {
	case tracker.Rank:
		return []string{"V", "S", "A", "B", "C", "", "D", "v", " A"}
	case tracker.Priority:
		return []string{"high", "normal", "low", "", "urgent", "High"}
	case tracker.Due:
		return []string{"2026-12-31", "2028-02-29", "2027-02-29", "2026-13-01", "2026-04-31", "2026-1-2", "tomorrow", "0000-01-01", "2026-12-31T00:00:00Z", "+026-12-31", ""}
	case tracker.Assignee, tracker.Reviewer:
		return []string{"member", "qa2", "producer", "pm", "gone", "nobody", "a\x00b", "\xff", ""}
	}
	n := longest[f]
	return []string{"字", strings.Repeat("長", n), strings.Repeat("長", n+1), "  前後有空白 ", "兩\n行", "tab\there", "a\x00b", "\xff", "   ", " \n ", "再一個", ""}
}

func values(t *testing.T, open Open) {
	for _, k := range kinds {
		t.Run(string(k.kind), func(t *testing.T) {
			p := start(t, open)
			p.must(call{op: opCreate, by: "pm", kind: k.kind, set: map[tracker.Field]string{tracker.Title: "標題"}})
			for _, f := range k.fields {
				for _, v := range tried(f) {
					p.do(call{op: opEdit, by: "pm", ticket: 1, set: map[tracker.Field]string{f: v}, note: "試試看"})
					p.do(call{op: opEdit, by: "pm", ticket: 1, set: map[tracker.Field]string{f: v}, note: "再一次就沒有改變"})
					p.do(call{op: opCreate, by: "pm", kind: k.kind, set: map[tracker.Field]string{tracker.Title: "另一張", f: v}})
				}
			}
			// Several bad ones are named together, in the order of Fields, and before anything else that is wrong.
			p.do(call{op: opEdit, by: "pm", ticket: 1, set: map[tracker.Field]string{tracker.Reviewer: "nobody", tracker.Due: "x", tracker.Title: " "}})
			p.do(call{op: opEdit, by: "pm", ticket: 1, set: map[tracker.Field]string{tracker.Reviewer: "admin", tracker.Assignee: "admin"}})
			p.do(call{op: opEdit, by: "pm", ticket: 1, set: map[tracker.Field]string{"nonsense": "x"}, note: "沒有這一欄"})
			p.do(call{op: opEdit, by: "pm", ticket: 9, note: "沒有這張單"})
			p.do(call{op: opAct, by: "pm", ticket: 9, action: "start"})
			for _, why := range []string{"", " \n", strings.Repeat("長", 5000), strings.Repeat("長", 5001), strings.Repeat(" ", 5001), "a\x00b", "\xff", "第一行\r\n第二行"} {
				p.do(call{op: opEdit, by: "pm", ticket: 1, set: map[tracker.Field]string{tracker.Body: fmt.Sprint(p.now.facts)}, note: why})
				p.do(call{op: opEdit, by: "pm", ticket: 1, note: why})
				p.do(call{op: opComment, by: "member", ticket: 1, note: why})
			}
			p.do(call{op: opComment, by: "member", ticket: 9, note: "沒有這張單"})
			p.look()
		})
	}
}

// Every string that is no text is refused, whichever way it comes, and
// changes nothing (rule 26). A field is named; nothing else is.
func notText(t *testing.T, open Open) {
	p := start(t, open)
	n := p.build(tracker.Bug, "ready", seatings[0])
	ctx, id, rev := t.Context(), p.ids.ticket[n-1], p.now.tickets[n-1].Rev
	pm := p.visitor("pm")
	for _, bad := range []string{"a\x00b", "\x00", "a\xffb", "\xe5\xad"} {
		tries := map[string]func() error{
			"the note of an edit": func() error {
				_, err := p.svc.Edit(ctx, pm, id, rev, tracker.Changes{tracker.Body: "x"}, bad)
				return err
			},
			"the note of an edit that changes nothing": func() error { _, err := p.svc.Edit(ctx, pm, id, rev, nil, bad); return err },
			"the note of an action":                    func() error { _, err := p.svc.Act(ctx, pm, id, rev, "start", nil, bad, nil); return err },
			"a comment":                                func() error { _, err := p.svc.Comment(ctx, pm, id, bad, nil); return err },
			"who is mentioned": func() error {
				_, err := p.svc.Comment(ctx, pm, id, "@x", []tracker.Mention{{Len: 2, Person: bad}})
				return err
			},
			"a display name": func() error {
				_, err := p.svc.SetPerson(ctx, p.visitor("root"), tracker.PersonChange{Rev: p.now.people["dev"].Rev, Subject: "dev", Role: tracker.Member, DisplayName: bad, Active: true})
				return err
			},
			"a role": func() error {
				_, err := p.svc.SetPerson(ctx, p.visitor("root"), tracker.PersonChange{Rev: p.now.people["dev"].Rev, Subject: "dev", Role: tracker.Role(bad), Active: true})
				return err
			},
			"a kind": func() error { _, err := p.svc.Create(ctx, pm, tracker.Kind(bad), nil, ""); return err },
			"a key": func() error {
				_, err := p.svc.Create(ctx, pm, tracker.Bug, tracker.Changes{tracker.Title: "x"}, bad)
				return err
			},
			"the account of a login": func() error { _, err := p.svc.Me(ctx, tracker.Visitor{Subject: "pm", Account: bad}); return err },
			"the subject of a login": func() error { _, err := p.svc.Me(ctx, tracker.Visitor{Subject: bad, Account: "x"}); return err },
		}
		for name, q := range map[string]tracker.Query{
			"text": {Text: bad}, "kind": {Kind: tracker.Kind(bad)}, "category": {Category: tracker.Category(bad)}, "state": {State: bad}, "rank": {Rank: bad},
			"assignee": {Assignee: bad}, "reporter": {Reporter: bad}, "milestone": {Milestone: bad}, "after": {After: bad},
		} {
			tries["the filter "+name] = func() error { _, err := p.svc.Tickets(ctx, pm, q); return err }
		}
		for name, try := range tries {
			if err := try(); tell(err) != refuse(tracker.ErrInvalid).String() {
				p.fail("%s is %q: %v", name, bad, err)
			}
		}
		for _, f := range bugFields {
			named := verdict{err: tracker.ErrInvalid, fields: []tracker.Field{f}}.String()
			set := tracker.Changes{tracker.Title: "x", f: bad}
			if _, err := p.svc.Edit(ctx, pm, id, rev, set, "更正"); tell(err) != named {
				p.fail("%s is edited to %q: %v", f, bad, err)
			}
			if f == tracker.FixedVersion { // nobody fills it in when opening
				continue
			}
			if _, err := p.svc.Create(ctx, pm, tracker.Bug, set, ""); tell(err) != named {
				p.fail("a bug is opened with %s %q: %v", f, bad, err)
			}
		}
	}
	for _, c := range cast {
		p.see(c.subject, n)
	}
	p.look()
}

// sample is an upload: is is the type it should get, "" to be refused.
type sample struct {
	name   string
	keptAs string
	is     string
	raw    []byte
}

const (
	png  = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	mp4  = "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"
	webm = "\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\xf7\x81\x01\x42\xf2\x81\x04\x42\xf3\x81\x08\x42\x82\x84webm"
)

var samples = []sample{
	{"截圖.png", "截圖.png", "image/png", []byte(png)},
	{"photo.png", "photo.png", "image/jpeg", []byte("\xff\xd8\xff\xe0\x00\x10JFIF")},
	{"a.gif", "a.gif", "image/gif", []byte("GIF89a\x01\x00\x01\x00")},
	{"a.webp", "a.webp", "image/webp", []byte("RIFF\x24\x00\x00\x00WEBPVP8 ")},
	{"錄影.mp4", "錄影.mp4", "video/mp4", []byte(mp4)},
	{"a.webm", "a.webm", "video/webm", []byte(webm)},
	{`C:\Users\x\桌面\圖 1.png`, "圖 1.png", "image/png", []byte(png)},
	{"../../etc/圖.png", "圖.png", "image/png", []byte(png)},
	{"a\r\nb\x00\u007f.png", "ab.png", "image/png", []byte(png)},
	{"a\xffb.png", "ab.png", "image/png", []byte(png)},
	{"photo\u202egnp.exe", "photognp.exe", "image/png", []byte(png)},
	{"\u061c\u200ea\u200f\u202a\u202b\u202c\u202db\u2066\u2067\u2068c\u2069.png", "abc.png", "image/png", []byte(png)},
	{"家\u200d人.png", "家\u200d人.png", "image/png", []byte(png)}, // a joiner turns nothing
	{strings.Repeat("長", 250) + ".png", strings.Repeat("長", 196) + ".png", "image/png", []byte(png)},
	{"a." + strings.Repeat("x", 250), "a." + strings.Repeat("x", 198), "image/png", []byte(png)},
	{"", "file", "image/png", []byte(png)},
	{"/", "file", "image/png", []byte(png)},
	{"..", "file", "image/png", []byte(png)},
	{"網頁.png", "", "", []byte("<!DOCTYPE html><script>alert(1)</script>")},
	{"向量.png", "", "", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)},
	{"文件.png", "", "", []byte("%PDF-1.7\n")},
	{"文字.png", "", "", []byte("hello")},
	{"空的.png", "", "", nil},
	{"影片.webm", "", "", []byte("\x1a\x45\xdf\xa3\x93\x42\x82\x88matroska")},
}

func files(t *testing.T, open Open) {
	p := start(t, open)
	p.must(call{op: opCreate, by: "rep", kind: tracker.Task, set: map[tracker.Field]string{tracker.Title: "有附件", tracker.Assignee: "dev"}})
	for i, s := range samples {
		s.raw = append(slices.Clip(s.raw), fmt.Sprint(i)...)
		p.do(call{op: opAddFile, by: "rep", ticket: 1, upload: s})
	}
	t1 := func() *history { return p.now.tickets[0] }
	p.openAll()
	big := sample{"大.png", "大.png", "image/png", append([]byte(png), make([]byte, 8<<20-len(png))...)}
	p.must(call{op: opAddFile, by: "dev", ticket: 1, upload: big})
	bigger := sample{"更大.txt", "", "", make([]byte, 8<<20+1)}
	p.do(call{op: opAddFile, by: "dev", ticket: 1, upload: bigger})
	for len(t1().files) < 20 {
		p.must(call{op: opAddFile, by: "member", ticket: 1, upload: samples[0]})
	}
	p.do(call{op: opAddFile, by: "member", ticket: 1, upload: samples[0]}) // one too many
	p.do(call{op: opAddFile, by: "member", ticket: 1, upload: samples[len(samples)-1]})
	p.do(call{op: opAddFile, by: "member", ticket: 1, upload: bigger})
	p.do(call{op: opAddFile, by: "member", ticket: 7, upload: samples[0]})
	for i, by := range []string{"member", "gone", "site", "dev", "qa1", "rep", "rep", "pm", "producer", "admin"} {
		p.do(call{op: opRemoveFile, by: by, ticket: 1, file: t1().files[i/2].ID})
	}
	p.openAll()
	p.must(call{op: opAddFile, by: "member", ticket: 1, upload: samples[1]}) // there is room again
	for _, id := range []string{"", "x", strings.Repeat("A", 22), "\x00", strings.Repeat("\xff", 22)} {
		p.do(call{op: opRemoveFile, by: "pm", ticket: 1, file: id})
		if _, _, err := p.svc.OpenFile(t.Context(), p.visitor("pm"), id); !errors.Is(err, tracker.ErrNotFound) {
			p.fail("file %q opens: %v", id, err)
		}
	}
	// A closed ticket keeps its files, and they can be opened.
	p.must(call{op: opAct, by: "pm", ticket: 1, action: "drop", note: "不做了"})
	p.do(call{op: opAddFile, by: "pm", ticket: 1, upload: samples[0]})
	p.do(call{op: opAddFile, by: "pm", ticket: 1, upload: bigger})
	last := t1().files[len(t1().files)-1].ID
	p.do(call{op: opRemoveFile, by: "member", ticket: 1, file: last})
	p.do(call{op: opRemoveFile, by: "pm", ticket: 1, file: last})
	p.openAll()
	p.look()
}

// openAll opens every file there ever was.
func (p *play) openAll() {
	p.t.Helper()
	for _, t := range p.now.tickets {
		for i, f := range t.files {
			who := cast[i%len(cast)].subject
			got, raw, err := p.svc.OpenFile(p.t.Context(), p.visitor(who), f.ID)
			switch {
			case !p.now.active(who):
				if !errors.Is(err, tracker.ErrInactive) {
					p.fail("%s is deactivated and opens a file: %v", who, err)
				}
			case !f.Removed.IsZero():
				if !errors.Is(err, tracker.ErrNotFound) || raw != nil {
					p.fail("%s opens a removed file: %v", who, err)
				}
			default:
				p.fine(err, who, "OpenFile")
				p.same("the file "+f.Name, f, got)
				if !bytes.Equal(raw, p.raw[f.ID]) {
					p.fail("the bytes of %s changed", f.Name)
				}
			}
		}
	}
}

func people(t *testing.T, open Open) {
	p := start(t, open)
	change := func(by, subject string, role tracker.Role, display string, active bool) {
		p.do(call{op: opSetPerson, by: by, person: tracker.PersonChange{Subject: subject, Role: role, DisplayName: display, Active: active}})
	}
	for _, c := range cast {
		change(c.subject, "member", tracker.QA, "由"+c.subject+"改", true)
		change(c.subject, "nobody", tracker.QA, "", true)
		change(c.subject, c.subject, p.now.role(c.subject), "", false)
		change(c.subject, "member", "boss", "", true)
		p.look()
	}
	for _, name := range []string{" 有空白 ", strings.Repeat("長", 60), strings.Repeat("長", 61), "兩\n行", "a\x00", "\xff", "  "} {
		change("admin", "member", tracker.Member, name, true)
	}
	change("pm", "nobody", "boss", "", true)
	change("pm", "member", "boss", "", true)
	// Based on what somebody has changed since: refused, whatever else is wrong with it.
	for _, by := range []string{"root", "admin", "pm"} {
		for _, role := range []tracker.Role{tracker.PM, "boss"} {
			for _, active := range []bool{true, false} {
				for _, subject := range []string{"member", "nobody", by} {
					p.do(call{op: opSetPerson, by: by, stale: true, person: tracker.PersonChange{Subject: subject, Role: role, Active: active}})
				}
			}
		}
	}
	p.look()
	// Names, roles and being active show at once on tickets that exist already.
	p.must(call{op: opCreate, by: "rep", kind: tracker.Task, set: map[tracker.Field]string{tracker.Title: "改名", tracker.Assignee: "dev", tracker.Reviewer: "member"}})
	change("root", "dev", tracker.Member, "新名字", true)
	p.names["rep"] = "renamed"
	p.see("pm", 1) // rep has not been back: still the old name
	p.see("rep", 1)
	p.see("pm", 1)
	change("site", "dev", tracker.Member, "", false)
	p.see("pm", 1)
	p.look()
	// An administrator may give up the role, but not deactivate themselves.
	change("admin", "admin", tracker.Member, "", false)
	change("admin", "admin", tracker.Member, "", true)
	change("admin", "admin", tracker.Admin, "", true)
	// LastSeen follows within the hour, and after a long absence.
	for range 9 {
		p.clock = p.clock.Add(25 * time.Minute)
		p.look()
	}
	p.clock = p.clock.Add(50 * time.Hour)
	p.lookAs("gone")
	p.look()
}

// Every request of somebody deactivated is refused, whatever else is wrong with it.
func inactive(t *testing.T, open Open) {
	p := start(t, open)
	p.must(call{op: opCreate, by: "rep", kind: tracker.Task, set: map[tracker.Field]string{tracker.Title: "一張單"}})
	p.must(call{op: opAddFile, by: "rep", ticket: 1, upload: samples[0]})
	ctx, v, id, file := t.Context(), p.visitor("gone"), p.ids.ticket[0], p.now.tickets[0].files[0].ID
	for name, f := range map[string]func() error{
		"Flow":         func() error { _, err := p.svc.Flow(ctx, v); return err },
		"People":       func() error { _, err := p.svc.People(ctx, v); return err },
		"SetPerson":    func() error { _, err := p.svc.SetPerson(ctx, v, tracker.PersonChange{Subject: "nobody"}); return err },
		"Home":         func() error { _, err := p.svc.Home(ctx, v); return err },
		"Counts":       func() error { _, err := p.svc.Counts(ctx, v); return err },
		"ReadTicket":   func() error { return p.svc.ReadTicket(ctx, v, id, 1) },
		"ReadTicket 0": func() error { return p.svc.ReadTicket(ctx, v, 0, 1) },
		"Tickets":      func() error { _, err := p.svc.Tickets(ctx, v, tracker.Query{Kind: "x"}); return err },
		"Ticket":       func() error { _, err := p.svc.Ticket(ctx, v, id); return err },
		"Ticket 0":     func() error { _, err := p.svc.Ticket(ctx, v, 0); return err },
		"Create":       func() error { _, err := p.svc.Create(ctx, v, "x", nil, ""); return err },
		"Edit":         func() error { _, err := p.svc.Edit(ctx, v, id, 0, nil, ""); return err },
		"Act":          func() error { _, err := p.svc.Act(ctx, v, id, 0, "x", nil, "", nil); return err },
		"Comment":      func() error { _, err := p.svc.Comment(ctx, v, id, "", nil); return err },
		"Link":         func() error { _, err := p.svc.Link(ctx, v, id, id); return err },
		"Unlink":       func() error { _, err := p.svc.Unlink(ctx, v, id, 0); return err },
		"AddFile":      func() error { _, err := p.svc.AddFile(ctx, v, id, "", nil); return err },
		"RemoveFile":   func() error { return p.svc.RemoveFile(ctx, v, file) },
		"OpenFile":     func() error { _, _, err := p.svc.OpenFile(ctx, v, file); return err },
		"Notices":      func() error { _, err := p.svc.Notices(ctx, v); return err },
		"ReadNotices":  func() error { return p.svc.ReadNotices(ctx, v, 1, 1) },
		"ReadNotices0": func() error { return p.svc.ReadNotices(ctx, v, 0, 0) },
	} {
		if err := f(); !errors.Is(err, tracker.ErrInactive) {
			p.fail("%s of somebody deactivated: %v", name, err)
		}
	}
	p.look()
}

// Without any active QA, what waits for them is the managers' (rule 20).
func nobodyLeft(t *testing.T, open Open) {
	p := start(t, open)
	seats := seatings[0]
	n := p.build(tracker.Bug, "triage", seats)
	m := p.build(tracker.Bug, "need_info", seats)
	become("qa1", tracker.QA, false)(p, 0)
	p.look()
	become("qa2", tracker.QA, false)(p, 0)
	p.look()
	p.must(call{op: opAct, by: "rep", ticket: m, action: "supply", note: "補上紀錄"})
	p.must(call{op: opCreate, by: "producer", kind: tracker.Bug, set: map[tracker.Field]string{tracker.Title: "沒有 QA 的時候"}})
	p.look()
	become("member", tracker.QA, true)(p, 0)
	p.see("pm", n)
	p.look()
}

// Whoever says that the work is done needs somebody else to agree, however the
// seats are changed around it (rule 14).
func handingOn(t *testing.T, open Open) {
	for _, k := range []tracker.Kind{tracker.Bug, tracker.Task} {
		t.Run(string(k), func(t *testing.T) {
			doing, seats := "doing", seating{reporter: "rep", assignee: "qa2", reviewer: "qa1"}
			if k == tracker.Bug {
				doing = "fixing"
			}
			swap := map[tracker.Field]string{tracker.Assignee: "dev", tracker.Reviewer: "qa2"}
			p := start(t, open)
			n := p.build(k, doing, seats)
			submit := call{op: opAct, by: "qa2", ticket: n, action: "submit", set: swap, note: "做好了"}
			if v := p.do(submit); v.err != tracker.ErrSelfReview {
				p.fail("the assignee hands on and becomes the reviewer in one step: the model says %s", v)
			}
			submit.by = "pm" // nor can anybody arrange it for them
			if v := p.do(submit); v.err != tracker.ErrSelfReview {
				p.fail("a manager makes the assignee the reviewer in one step: the model says %s", v)
			}
			// Handing on first is fine: then somebody else says it is done.
			p.must(call{op: opEdit, by: "qa2", ticket: n, set: swap, note: "換人做"})
			submit.set = nil
			submit.by = "qa2"
			if v := p.do(submit); v.err != tracker.ErrForbidden {
				p.fail("who handed the ticket on still sends it to review: the model says %s", v)
			}
			submit.by = "dev"
			p.must(submit)
			p.must(call{op: opAct, by: "qa2", ticket: n, action: "pass"})

			who := func(f tracker.Field, subject string) map[tracker.Field]string {
				return map[tracker.Field]string{f: subject}
			}
			self := func(c call) {
				t.Helper()
				c.ticket, c.note = n, "我來驗"
				if v := p.do(c); v.err != tracker.ErrSelfReview {
					p.fail("%s: the model says %s", c, v)
				}
			}
			// A manager who sends somebody else's work to review is not its
			// reviewer: not when they send it, whether they name themselves or
			// are on the ticket already, and not later in the review.
			n = p.build(k, doing, seats)
			self(call{op: opAct, by: "pm", action: "submit", set: who(tracker.Reviewer, "pm")})
			p.must(call{op: opEdit, by: "pm", ticket: n, set: who(tracker.Reviewer, "pm"), note: "之後我驗"})
			self(call{op: opAct, by: "pm", action: "submit"})
			p.must(call{op: opAct, by: "pm", ticket: n, action: "submit", set: who(tracker.Reviewer, "qa1"), note: "代為送驗"})
			self(call{op: opEdit, by: "pm", set: who(tracker.Reviewer, "pm")})
			self(call{op: opEdit, by: "admin", set: who(tracker.Reviewer, "pm")}) // nor can anybody arrange it for them
			p.look()
			p.must(call{op: opEdit, by: "admin", ticket: n, set: who(tracker.Reviewer, "admin"), note: "換人驗"})
			p.must(call{op: opAct, by: "admin", ticket: n, action: "fail", note: "還沒好"})
			// The next review is another one: who sends it then counts.
			p.must(call{op: opEdit, by: "pm", ticket: n, set: who(tracker.Reviewer, "pm"), note: "這次我驗"})
			p.must(call{op: opAct, by: "qa2", ticket: n, action: "submit", note: "好了"})
			p.must(call{op: opAct, by: "pm", ticket: n, action: "pass"})
			// Whose work it was until somebody else sent it off under another
			// name does not review it, either.
			n = p.build(k, doing, seating{reporter: "rep", assignee: "admin", reviewer: "qa1"})
			p.must(call{op: opAct, by: "pm", ticket: n, action: "submit", set: who(tracker.Assignee, "dev"), note: "代為送驗，掛別人的名字"})
			self(call{op: opEdit, by: "admin", set: who(tracker.Reviewer, "admin")})
			self(call{op: opEdit, by: "admin", set: who(tracker.Reviewer, "pm")})
			p.must(call{op: opEdit, by: "admin", ticket: n, set: who(tracker.Reviewer, "qa2"), note: "請別人驗"})
			p.look()
		})
	}
}

func lists(t *testing.T, open Open) {
	p := start(t, open)
	at := func(list []string, i int) string { return list[i%len(list)] }
	for i := range 130 {
		// Some share a time, so that the number decides.
		p.step = time.Duration(i%3) * time.Second
		by := at([]string{"rep", "rep", "rep", "member"}, i)
		set := map[tracker.Field]string{
			tracker.Title:     fmt.Sprintf("單 %d %s", i, at([]string{"Login fails", "100%_done", `back\slash`, "登入失敗"}, i)),
			tracker.Body:      at([]string{"", "login again", "SAVE twice"}, i),
			tracker.Priority:  at([]string{"", "low", "high", "normal"}, i/2),
			tracker.Due:       at([]string{"2027-01-02", "", "2026-12-01"}, i/3),
			tracker.Milestone: at([]string{"M1", "", "m1", "M1 "}, i),
		}
		k := at([]string{"bug", "bug", "bug", "task", "improvement"}, i)
		if k != "bug" {
			set[tracker.Assignee], set[tracker.Reviewer] = at([]string{"dev", "rep", ""}, i), at([]string{"pm", "", "qa1", "admin"}, i/2)
		}
		p.must(call{op: opCreate, by: by, kind: tracker.Kind(k), set: set})
	}
	p.step = time.Second
	for i := range 40 {
		n, k := i*3+1, p.now.tickets[i*3].Kind
		switch {
		case k == tracker.Bug && i%4 == 0:
			p.must(call{op: opAct, by: "qa1", ticket: n, action: "dismiss", note: "重複"})
		case k == tracker.Bug:
			p.must(call{op: opEdit, by: "qa1", ticket: n, set: map[tracker.Field]string{tracker.Rank: at([]string{"C", "V", "A", "S", "B"}, i/3), tracker.Assignee: "dev"}, note: "定級"})
		default:
			p.must(call{op: opAct, by: "producer", ticket: n, action: "submit", note: "好了", set: map[tracker.Field]string{
				tracker.Assignee: "dev", tracker.Reviewer: at([]string{"pm", "qa1"}, i), tracker.Acceptance: "正常"}})
		}
	}
	p.look()
	some := 0
	for _, q := range []tracker.Query{
		{Text: "login"}, {Text: "LOGIN fails"}, {Text: "登入"}, {Text: "  save   單 "}, {Text: "%"}, {Text: "_"}, {Text: `\`}, {Text: "nowhere"},
		{Text: fmt.Sprint(p.ids.ticket[3])}, {Text: fmt.Sprint("#", p.ids.ticket[0])}, {Text: fmt.Sprint(" ", p.ids.ticket[0], " "), Kind: tracker.Bug},
		{Text: fmt.Sprint(p.ids.ticket[0]), Kind: tracker.Task}, {Text: fmt.Sprint(p.ids.ticket[0], " ", "單")}, {Text: "99999999999999999999"}, {Text: "#"}, {Text: "-1"},
		{Kind: tracker.Bug}, {Kind: tracker.Improvement}, {Category: tracker.Closed}, {Category: tracker.Todo}, {Category: tracker.Review, Kind: tracker.Task},
		{State: "done"}, {State: "invalid"}, {State: "triage"}, {State: "triage", Kind: tracker.Task}, {State: "review"}, {State: "triage", Category: tracker.Closed},
		{Rank: "V"}, {Rank: "A", Assignee: "dev"}, {Assignee: "dev"}, {Assignee: "nobody"}, {Reporter: "member"}, {Reporter: "rep", Text: "login"},
		{Milestone: "M1"}, {Milestone: "m1"}, {Milestone: "M"},
		{Holder: "dev"}, {Holder: "pm"}, {Holder: "pm", Category: tracker.Review}, {Holder: "nobody"}, {Holder: tracker.Nobody}, {Holder: tracker.Nobody, Category: tracker.Review},
		{Holder: "dev", Scope: tracker.ScopeLate}, {Holder: "dev", Scope: tracker.ScopeSoon}, {Holder: "dev", Category: tracker.Closed}, {Text: fmt.Sprint(p.ids.ticket[0]), Holder: tracker.Nobody},
	} {
		some += p.list("member", q)
	}
	if some < 400 {
		t.Fatalf("the case is wrong: only %d tickets in all lists", some)
	}
	for _, c := range []struct {
		q    tracker.Query
		more int
	}{
		{tracker.Query{}, 2 * tracker.PageSize}, {tracker.Query{Kind: tracker.Bug}, tracker.PageSize}, {tracker.Query{Category: tracker.Closed}, 1},
		{tracker.Query{Text: "login"}, tracker.PageSize}, {tracker.Query{Scope: tracker.ScopeOpen}, 2 * tracker.PageSize},
		{tracker.Query{Scope: tracker.ScopeLate}, 10}, {tracker.Query{Scope: tracker.ScopeSevere}, 5}, {tracker.Query{Scope: tracker.ScopeLate, Category: tracker.Review}, 1},
	} {
		if n := p.sorted("member", c.q); n <= c.more {
			t.Fatalf("the case is wrong: only %d tickets in %+v", n, c.q)
		}
	}
	p.list("member", tracker.Query{Scope: tracker.ScopeOpen, Category: tracker.Closed})
	for _, q := range []tracker.Query{{Scope: "closed"}, {Sort: "title"}, {Sort: "-due"}, {Desc: true}, {After: "1.2.bug"},
		{Sort: tracker.SortNumber, After: "1.2.2"}, {Sort: tracker.SortDue, After: "1.2.soon"}, {Sort: tracker.SortDue, After: "1.2.2026-2-3"},
		{Sort: tracker.SortDue, After: "1.2.0000-01-01"}, {Sort: tracker.SortKind, After: "1.2.\x00"}, {Sort: tracker.SortKind, After: "1.2.\xff"},
		{Sort: tracker.SortKind, After: "1.2."}, {Kind: "story"}, {Category: "open"}, {State: "nonsense"}, {Rank: "D"}, {After: "x"}, {After: "1.2.3"}, {After: "99999999999999999999.1"},
		{After: "9223372036854775807.1"}, {Text: "a\x00b"}, {Text: "\xff"}, {Assignee: "\x00"}, {Holder: "\x00"}, {Reporter: "\x00"}, {Milestone: "\xff"}} {
		_, err := p.svc.Tickets(t.Context(), p.visitor("member"), q)
		if invalid := (*tracker.InvalidError)(nil); !errors.As(err, &invalid) || len(invalid.Fields) > 0 {
			p.fail("Tickets %+v: %v", q, err)
		}
	}
}

func notices(t *testing.T, open Open) {
	p := start(t, open)
	n := p.build(tracker.Task, "review", seatings[0])
	for i := range 60 {
		p.must(call{op: opComment, by: []string{"member", "rep", "dev"}[i%3], ticket: n, note: fmt.Sprint("第 ", i, " 則")})
	}
	p.look()
	p.markRead("dev", 3, true)
	p.look()
	for _, i := range []int{45, 49, 10, 30, 0} {
		p.markRead("dev", i, false)
		p.look()
	}
	p.must(call{op: opAct, by: "qa1", ticket: n, action: "pass"})
	p.must(call{op: opComment, by: "member", ticket: n, note: "結案後還能留言"})
	p.must(call{op: opAct, by: "pm", ticket: n, action: "reopen", note: "又壞了"})
	p.look()
	if err := p.svc.ReadNotices(t.Context(), p.visitor("rep"), 0, 0); err != nil {
		p.fail("ReadNotices up to 0: %v", err)
	}
	p.look()
}

// Of several edits based on the same Rev, one wins (rule 22).
func atOnce(t *testing.T, open Open) {
	p := start(t, open)
	n := p.build(tracker.Task, "doing", seatings[0])
	id, rev, v := p.ids.ticket[n-1], p.now.tickets[n-1].Rev, p.visitor("pm")
	answers := make([]error, 20)
	var wg sync.WaitGroup
	for i := range answers {
		wg.Go(func() {
			_, answers[i] = p.svc.Edit(context.WithoutCancel(t.Context()), v, id, rev, tracker.Changes{tracker.Title: fmt.Sprint("版本 ", i)}, "同時改")
		})
	}
	wg.Wait()
	won := -1
	for i, err := range answers {
		switch {
		case err == nil && won < 0:
			won = i
		case !errors.Is(err, tracker.ErrConflict):
			p.fail("edit %d of twenty at once: %v, and %d won", i, err, won)
		}
	}
	if won < 0 {
		p.fail("none of twenty edits at once won")
	}
	p.add(fact{what: tracker.Edited, by: "pm", ticket: n, set: map[tracker.Field]string{tracker.Title: fmt.Sprint("版本 ", won)}, note: "同時改"})
	p.see("pm", n)
	p.look()
}

// walk makes 40 requests chosen at random, most of them sensible.
func walk(t *testing.T, open Open, seed uint64) {
	p := start(t, open)
	r := rand.New(rand.NewPCG(seed, 29))
	one := func(list []string) string { return list[r.IntN(len(list))] }
	subjects := make([]string, len(cast))
	for i, c := range cast {
		subjects[i] = c.subject
	}
	value := func(f tracker.Field) string {
		switch {
		case r.IntN(12) == 0:
			return one(tried(f))
		case f == tracker.Assignee || f == tracker.Reviewer:
			return one([]string{"dev", "qa1", "qa2", "pm", "admin", "rep", "member", ""})
		case f == tracker.Rank:
			return one([]string{"V", "S", "A", "B", "C"})
		case r.IntN(3) == 0:
			return other[f]
		}
		return one(tried(f)[:2])
	}
	why := func() string {
		return one([]string{"原因", "原因", "原因", "原因", "第一行\n第二行", ""})
	}
	open1 := func() call {
		k := kinds[r.IntN(len(kinds))]
		by := one(subjects)
		can := p.now.canFillIn(by, k.kind)
		set := map[tracker.Field]string{tracker.Title: "隨機的單"}
		_, required := opens(k.kind, p.now.role(by))
		for _, f := range can {
			if r.IntN(4) == 0 || slices.Contains(required, tracker.Need(f)) && r.IntN(5) > 0 {
				set[f] = value(f)
			}
		}
		return call{op: opCreate, by: by, kind: k.kind, set: set, key: one([]string{"", "", "", "k1", "k2"})}
	}
	p.do(open1())
	for range 40 {
		if r.IntN(10) == 0 {
			p.clock = p.clock.Add(time.Duration(r.IntN(100)) * time.Minute)
		}
		if len(p.now.tickets) == 0 || len(p.now.tickets) < 4 && r.IntN(8) == 0 {
			p.do(open1())
			continue
		}
		n := 1 + r.IntN(len(p.now.tickets))
		if r.IntN(60) == 0 {
			n += 100
		}
		c := call{by: one(subjects), ticket: n, note: why(), stale: r.IntN(25) == 0, set: map[tracker.Field]string{}}
		var t *history
		if n <= len(p.now.tickets) {
			t = p.now.tickets[n-1]
		}
		switch pick := r.IntN(23); {
		case pick < 10: // act, usually as somebody who can
			c.op, c.action = opAct, "nonsense"
			if t == nil {
				break
			}
			moves := stageOf(t.Kind, t.State).moves
			m := moves[r.IntN(len(moves))]
			c.action = m.key
			for range 20 {
				if r.IntN(10) == 0 || p.now.canPress(c.by, t, m) {
					break
				}
				c.by = one(subjects)
			}
			for _, need := range m.needs {
				if f := tracker.Field(need); need != note && (t.Get(f) == "" && r.IntN(6) > 0 || r.IntN(5) == 0) {
					c.set[f] = value(f)
				}
			}
			if r.IntN(6) == 0 {
				f := tracker.Fields()[r.IntN(15)]
				c.set[f] = value(f)
			}
			if r.IntN(4) == 0 {
				c.note, c.mentions = said("請", "@"+one(subjects), "看")
			}
		case pick < 14:
			c.op = opEdit
			for range 1 + r.IntN(3) {
				f := tracker.Fields()[r.IntN(15)]
				if t == nil || p.now.canChange(c.by, t, f) || r.IntN(5) == 0 {
					c.set[f] = value(f)
				}
			}
		case pick < 15:
			c.op = opComment
			c.note, c.mentions = said("看", "@"+one(subjects), "與", "@"+one(subjects))
		case pick >= 20:
			c.op, c.other = one([]string{opLink, opLink, opUnlink}), 1+r.IntN(len(p.now.tickets))
		case pick < 16:
			c.op, c.upload = opAddFile, samples[r.IntN(len(samples))]
		case pick < 17:
			c.op = opRemoveFile
			if t != nil && len(t.files) > 0 {
				c.file = t.files[r.IntN(len(t.files))].ID
			}
		case pick < 19:
			subject := one(subjects[1:])
			c.op, c.by = opSetPerson, one([]string{"root", "root", "site", "admin", c.by})
			c.person = tracker.PersonChange{Subject: subject, Role: anyone[r.IntN(len(anyone))], Active: r.IntN(3) > 0}
			if r.IntN(2) == 0 { // mostly back to normal, or nobody is left to do anything
				usual := cast[slices.Index(subjects, subject)]
				c.person = tracker.PersonChange{Subject: subject, Role: usual.role, DisplayName: usual.display, Active: true}
			}
		default:
			if p.now.active(c.by) {
				if t != nil && r.IntN(2) == 0 {
					p.readTicket(c.by, n, r.IntN(len(t.events)))
				} else {
					p.markRead(c.by, r.IntN(50), r.IntN(2) == 0)
				}
			}
			p.names[c.by] = one([]string{c.by + "-account", c.by + "-renamed"})
			p.look()
			continue
		}
		before := p.now.facts
		p.do(c)
		if p.now.facts > before {
			p.look()
		}
	}
	p.openAll()
	p.sorted(subjects[0], tracker.Query{})
	p.sorted(subjects[0], tracker.Query{Scope: tracker.ScopeLate})
}
