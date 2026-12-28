package trackertest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"guildhall/internal/tracker"
)

// RunRepository checks a tracker.Repository against what the interface says,
// whatever it is made of. open returns a new, empty one each time.
//
// What only one implementation can get wrong (a transaction cut short, a
// statement timeout) is tested next to that implementation.
func RunRepository(t *testing.T, open func(t *testing.T) tracker.Repository) {
	for _, c := range []struct {
		name string
		run  func(*repoSuite)
	}{
		{"people", (*repoSuite).people},
		{"first requests at once", (*repoSuite).firstRequestsAtOnce},
		{"people change each other at once", (*repoSuite).peopleAtOnce},
		{"create and read back", (*repoSuite).create},
		{"create with a key", (*repoSuite).createWithKey},
		{"nothing there", (*repoSuite).nothingThere},
		{"update", (*repoSuite).update},
		{"update with a stale rev", (*repoSuite).staleRev},
		{"twenty updates of one rev at once", (*repoSuite).updatesAtOnce},
		{"comment", (*repoSuite).comment},
		{"comments and updates at once", (*repoSuite).commentsAtOnce},
		{"load is one moment", (*repoSuite).loadIsOneMoment},
		{"files", (*repoSuite).files},
		{"files of a closed ticket", (*repoSuite).filesOfClosed},
		{"files while the ticket closes", (*repoSuite).filesWhileClosing},
		{"file limit at once", (*repoSuite).filesAtOnce},
		{"removing a file at once", (*repoSuite).removalsAtOnce},
		{"words", (*repoSuite).words},
		{"number", (*repoSuite).number},
		{"list matches the reference", (*repoSuite).listReference},
		{"inbox matches the reference", (*repoSuite).inboxReference},
		{"states in use", (*repoSuite).statesInUse},
		{"notices", (*repoSuite).notices},
		{"counts", (*repoSuite).counts},
		{"last moves", (*repoSuite).lastMoves},
		{"reading a ticket", (*repoSuite).readTicket},
		{"no shared memory", (*repoSuite).noSharedMemory},
		{"mentions", (*repoSuite).mentions},
		{"links", (*repoSuite).links},
		{"links of a closed ticket", (*repoSuite).linksOfClosed},
		{"links while the ticket closes", (*repoSuite).linksWhileClosing},
		{"links at once", (*repoSuite).linksAtOnce},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &repoSuite{T: t, r: open(t), ctx: context.Background()}
			for _, p := range []string{"alice", "bob", "carol", "dave"} {
				s.person(p)
			}
			c.run(s)
		})
	}
}

type repoSuite struct {
	*testing.T
	r   tracker.Repository
	ctx context.Context
}

var repoT0 = time.Date(2026, 12, 18, 9, 30, 0, 123456000, time.UTC)

// repoAt is n minutes after repoT0.
func repoAt(n int) time.Time { return repoT0.Add(time.Duration(n) * time.Minute) }

func repoMust[T any](s *repoSuite, what string) func(T, error) T {
	return func(v T, err error) T {
		s.Helper()
		if err != nil {
			s.Fatalf("%s: %v", what, err)
		}
		return v
	}
}

func (s *repoSuite) ok(what string, err error) {
	s.Helper()
	if err != nil {
		s.Fatalf("%s: %v", what, err)
	}
}

func (s *repoSuite) is(what string, err, want error) {
	s.Helper()
	if !errors.Is(err, want) {
		s.Errorf("%s = %v; want %v", what, err, want)
	}
}

func (s *repoSuite) equal(what string, got, want any) {
	s.Helper()
	if !reflect.DeepEqual(got, want) {
		s.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

func (s *repoSuite) person(subject string) tracker.Person {
	s.Helper()
	p := tracker.Person{Subject: subject, Account: subject + "-account", Role: tracker.Member, Active: true,
		FirstSeen: repoT0, LastSeen: repoT0}
	return repoMust[tracker.Person](s, "SeePerson")(s.r.SeePerson(s.ctx, p))
}

// repoTicket is a small ticket of alice's, last updated at at.
func repoTicket(at time.Time) tracker.Ticket {
	return tracker.Ticket{Kind: tracker.Task, State: "todo", Values: tracker.Values{Title: "a ticket"},
		Reporter: "alice", Created: at, Updated: at}
}

func (s *repoSuite) open(t tracker.Ticket, to ...tracker.Recipient) int64 {
	s.Helper()
	return repoMust[tracker.Record](s, "Create")(s.r.Create(s.ctx, t, "",
		tracker.Event{At: t.Updated, Actor: t.Reporter, Kind: tracker.Created, To: t.State}, to)).Ticket.ID
}

// store is Update without what it returns.
func (s *repoSuite) store(t tracker.Ticket, e tracker.Event, to []tracker.Recipient) error {
	_, err := s.r.Update(s.ctx, t, e, to)
	return err
}

// set is SetPerson based on the records as they are now, made by alice.
func (s *repoSuite) set(c tracker.PersonChange) tracker.Person {
	s.Helper()
	c.Rev = repoMust[tracker.Person](s, "Person")(s.r.Person(s.ctx, c.Subject)).Rev
	return repoMust[tracker.Person](s, "SetPerson")(s.r.SetPerson(s.ctx, c, repoMust[tracker.Person](s, "Person")(s.r.Person(s.ctx, "alice"))))
}

// load is Load, tidied.
func (s *repoSuite) load(id int64) tracker.Record {
	s.Helper()
	return tidied(repoMust[tracker.Record](s, "Load")(s.r.Load(s.ctx, id)))
}

// tidied is rec with empty Changes and Mentions, and no files and links, as nil: the two mean the same.
func tidied(rec tracker.Record) tracker.Record {
	if len(rec.Links) == 0 {
		rec.Links = nil
	}
	if len(rec.Files) == 0 {
		rec.Files = nil
	}
	for i := range rec.Events {
		if len(rec.Events[i].Changes) == 0 {
			rec.Events[i].Changes = nil
		}
		if len(rec.Events[i].Mentions) == 0 {
			rec.Events[i].Mentions = nil
		}
	}
	return rec
}

func (s *repoSuite) unread(person string) int {
	s.Helper()
	return repoMust[int](s, "Unread")(s.r.Unread(s.ctx, person))
}

func (s *repoSuite) noticesOf(person string, limit int) []tracker.StoredNotice {
	s.Helper()
	list := repoMust[[]tracker.StoredNotice](s, "Notices")(s.r.Notices(s.ctx, person, limit))
	for i := range list {
		if len(list[i].Event.Changes) == 0 {
			list[i].Event.Changes = nil
		}
		if len(list[i].Event.Mentions) == 0 {
			list[i].Event.Mentions = nil
		}
	}
	return list
}

func repoTurn(person string) tracker.Recipient {
	return tracker.Recipient{Person: person, Reason: tracker.ReasonTurn}
}

// repoAtOnce runs n calls that start together and returns what each returned.
func repoAtOnce(n int, call func(i int) error) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = call(i)
		})
	}
	close(start)
	wg.Wait()
	return errs
}

func (s *repoSuite) people() {
	_, err := s.r.Person(s.ctx, "nobody")
	s.is("Person of a stranger", err, tracker.ErrNotFound)
	alice := repoMust[tracker.Person](s, "Person")(s.r.Person(s.ctx, "alice"))
	_, err = s.r.SetPerson(s.ctx, tracker.PersonChange{Rev: 1, Subject: "nobody", Role: tracker.QA}, alice)
	s.is("SetPerson of a stranger", err, tracker.ErrNotFound)
	_, err = s.r.SetPerson(s.ctx, tracker.PersonChange{Rev: 1, Subject: "bob", Role: tracker.QA}, tracker.Person{Rev: 1, Subject: "nobody"})
	s.is("SetPerson by a stranger", err, tracker.ErrNotFound)
	_, err = s.r.Person(s.ctx, "nobody")
	s.is("Person after a failed SetPerson", err, tracker.ErrNotFound)

	first := tracker.Person{Rev: 7, Subject: "eve", Account: "eve1", DisplayName: "夏娃", Role: tracker.Admin, Active: true,
		FirstSeen: repoAt(1), LastSeen: repoAt(2)}
	seen := repoMust[tracker.Person](s, "SeePerson")(s.r.SeePerson(s.ctx, first))
	first.Rev = 1 // is the Repository's to assign
	s.equal("first SeePerson", seen, first)
	s.equal("Person", repoMust[tracker.Person](s, "Person")(s.r.Person(s.ctx, "eve")), first)

	changed := first
	changed.Rev, changed.Role, changed.DisplayName, changed.Active = 2, tracker.QA, "Eve \\ \"E\" 'e'", false
	change := tracker.PersonChange{Rev: 1, Subject: "eve", Role: changed.Role, DisplayName: changed.DisplayName, Active: changed.Active}
	s.equal("SetPerson", repoMust[tracker.Person](s, "SetPerson")(s.r.SetPerson(s.ctx, change, alice)), changed)

	// Neither the person nor whoever changes them may have changed since.
	for _, c := range []struct {
		name    string
		rev, by int64
	}{{"an old rev", 1, 1}, {"a rev that never was", 3, 1}, {"no rev", 0, 1}, {"an old rev of who does it", 2, 0}, {"a later rev of who does it", 2, 2}} {
		change.Rev, change.Role, alice.Rev = c.rev, tracker.PM, c.by
		_, err = s.r.SetPerson(s.ctx, change, alice)
		s.is("SetPerson with "+c.name, err, tracker.ErrConflict)
	}
	s.equal("Person after refused changes", repoMust[tracker.Person](s, "Person")(s.r.Person(s.ctx, "eve")), changed)
	self := repoMust[tracker.Person](s, "Person")(s.r.Person(s.ctx, "alice"))
	self = repoMust[tracker.Person](s, "SetPerson")(s.r.SetPerson(s.ctx, tracker.PersonChange{Rev: 1, Subject: "alice", Role: tracker.PM, Active: true}, self))
	if self.Rev != 2 || self.Role != tracker.PM {
		s.Errorf("alice changed herself to %+v", self)
	}

	// Only the account and the last visit follow a later request.
	again := tracker.Person{Subject: "eve", Account: "eve2", DisplayName: "x", Role: tracker.Member, Active: true,
		FirstSeen: repoAt(50), LastSeen: repoAt(60)}
	changed.Account, changed.LastSeen = again.Account, again.LastSeen
	s.equal("second SeePerson", repoMust[tracker.Person](s, "SeePerson")(s.r.SeePerson(s.ctx, again)), changed)
	s.equal("Person after it", repoMust[tracker.Person](s, "Person")(s.r.Person(s.ctx, "eve")), changed)

	for _, p := range []string{"Zoe", "_x", "é", "Alice", "a-b", "ab", "中"} {
		s.person(p)
	}
	var got []string
	for _, p := range repoMust[[]tracker.Person](s, "People")(s.r.People(s.ctx)) {
		got = append(got, p.Subject)
	}
	s.equal("People, in byte order", got, []string{"Alice", "Zoe", "_x", "a-b", "ab", "alice", "bob", "carol", "dave", "eve", "é", "中"})
}

func (s *repoSuite) firstRequestsAtOnce() {
	for i, err := range repoAtOnce(10, func(i int) error {
		_, err := s.r.SeePerson(s.ctx, tracker.Person{Subject: "new", Account: "new", Role: tracker.Member, Active: true,
			FirstSeen: repoAt(i), LastSeen: repoAt(i)})
		return err
	}) {
		s.ok(fmt.Sprintf("SeePerson %d", i), err)
	}
	s.equal("people", len(repoMust[[]tracker.Person](s, "People")(s.r.People(s.ctx))), 5)
}

// Of two people who deactivate each other at the same moment one comes first,
// and the other one is no longer who they were.
func (s *repoSuite) peopleAtOnce() {
	pair := []string{"alice", "bob"}
	for round := range 20 {
		var now []tracker.Person
		for _, p := range pair {
			now = append(now, s.set(tracker.PersonChange{Subject: p, Role: tracker.Admin, Active: true}))
		}
		now[0] = repoMust[tracker.Person](s, "Person")(s.r.Person(s.ctx, pair[0]))
		done := 0
		for i, err := range repoAtOnce(2, func(i int) error {
			other := now[1-i]
			_, err := s.r.SetPerson(s.ctx, tracker.PersonChange{Rev: other.Rev, Subject: other.Subject, Role: other.Role}, now[i])
			return err
		}) {
			if err == nil {
				done++
				continue
			}
			s.is(fmt.Sprintf("round %d: %s deactivates %s", round, pair[i], pair[1-i]), err, tracker.ErrConflict)
		}
		if done != 1 {
			s.Fatalf("round %d: %d of the two were deactivated; want 1", round, done)
		}
	}
}

// repoFull is a ticket with every field set, to text that is easily mangled.
func repoFull() tracker.Ticket {
	return tracker.Ticket{Kind: tracker.Bug, State: "verify", Values: tracker.Values{
		Title: `100% _done_ \ 'quoted' "twice" $1`, Body: "line one\nline two\r\n\ttabbed <b>&amp;</b>",
		Steps: "1. 開啟\n2. 關閉", Actual: "🙂", Expected: "{\"json\": [1]}", Acceptance: " spaces kept ",
		Rank: "V", Priority: "high", Project: "專案", Milestone: "M1", FoundVersion: "1.0", FixedVersion: "1.1",
		Due: "2027-02-28", Assignee: "bob", Reviewer: "carol"},
		Reporter: "alice", Source: "elsewhere", SourceRef: "group/project#7",
		Created: repoAt(1), Updated: repoAt(2), Closed: repoAt(3)}
}

func (s *repoSuite) create() {
	want := repoFull()
	given := want
	given.ID, given.Rev = 987654, 7 // both are the Repository's to assign
	event := tracker.Event{ID: 55, Ticket: 66, At: repoAt(2), Actor: "alice", Kind: tracker.Created, To: "verify", Note: "n\no",
		Changes: map[tracker.Field][2]string{tracker.Title: {"", `<&> \u0041 "q"`}, tracker.Due: {"2027-01-01", ""}}}
	made := repoMust[tracker.Record](s, "Create")(s.r.Create(s.ctx, given, "", event, []tracker.Recipient{repoTurn("bob"), {Person: "carol", Reason: tracker.ReasonWatch}}))
	id := made.Ticket.ID
	if id <= 0 || id == given.ID {
		s.Errorf("the new ticket has ID %d", id)
	}
	want.ID, want.Rev = id, 1
	s.equal("Ticket", repoMust[tracker.Ticket](s, "Ticket")(s.r.Ticket(s.ctx, id)), want)
	rec := s.load(id)
	s.equal("what Create returned", tidied(made), rec)
	s.equal("Load: ticket", rec.Ticket, want)
	if len(rec.Events) != 1 || len(rec.Files) != 0 {
		s.Fatalf("Load: %d events and %d files; want 1 and 0", len(rec.Events), len(rec.Files))
	}
	event.ID, event.Ticket = rec.Events[0].ID, id
	s.equal("Load: event", rec.Events[0], event)
	if n := s.noticesOf("bob", 10); len(n) != 1 || n[0].Reason != tracker.ReasonTurn || n[0].Read || n[0].Title != want.Title {
		s.Errorf("bob's notices: %+v", n)
	} else {
		s.equal("the notice's event", n[0].Event, event)
	}
	if n := s.noticesOf("carol", 10); len(n) != 1 || n[0].Reason != tracker.ReasonWatch {
		s.Errorf("carol's notices: %+v", n)
	}
	s.equal("alice's notices", len(s.noticesOf("alice", 10)), 0)

	// Empty fields come back empty, and the next ticket is another one.
	bare := repoTicket(repoAt(5))
	bare.ID, bare.Rev = s.open(bare), 1
	if bare.ID == id {
		s.Errorf("two tickets with ID %d", id)
	}
	s.equal("a bare ticket", s.load(bare.ID).Ticket, bare)
}

// The same key from the same reporter opens one ticket, also at once.
func (s *repoSuite) createWithKey() {
	open := func(reporter, key, title string, at int) (tracker.Record, error) {
		t := repoTicket(repoAt(at))
		t.Reporter, t.Title = reporter, title
		rec, err := s.r.Create(s.ctx, t, key, tracker.Event{At: t.Updated, Actor: reporter, Kind: tracker.Created, To: t.State}, []tracker.Recipient{repoTurn("dave")})
		return tidied(rec), err
	}
	must := func(reporter, key, title string, at int) tracker.Record {
		s.Helper()
		return repoMust[tracker.Record](s, "Create")(open(reporter, key, title, at))
	}
	first := must("alice", "k1", "first", 1)
	s.equal("the same key again", must("alice", "k1", "second", 2), first)
	s.equal("dave's unread", s.unread("dave"), 1)
	// It is the ticket as it is now, whatever has happened to it.
	t := first.Ticket
	t.Title, t.Updated = "renamed", repoAt(3)
	s.ok("Update", s.store(t, tracker.Event{Ticket: t.ID, At: repoAt(3), Actor: "bob", Kind: tracker.Edited, Note: "x"}, nil))
	s.equal("the same key later", must("alice", "k1", "third", 4), s.load(t.ID))
	ids := map[int64]bool{t.ID: true}
	for _, other := range [][2]string{{"alice", "k2"}, {"bob", "k1"}, {"alice", "K1"}, {"alice", ""}, {"alice", ""}} {
		if id := must(other[0], other[1], "another", 5).Ticket.ID; ids[id] {
			s.Errorf("%q opened ticket %d again", other, id)
		} else {
			ids[id] = true
		}
	}
	opened := make([]int64, 10)
	for i, err := range repoAtOnce(len(opened), func(i int) error {
		rec, err := open("carol", "at once", fmt.Sprint("by ", i), 6)
		opened[i] = rec.Ticket.ID
		return err
	}) {
		s.ok(fmt.Sprintf("Create %d", i), err)
	}
	if one := slices.Compact(opened); len(one) != 1 {
		s.Errorf("ten at once with one key opened %v", one)
	}
	s.equal("dave's unread", s.unread("dave"), 1+5+1)
	s.equal("tickets", len(s.list(tracker.Filter{Limit: 50})), 1+5+1)
}

func (s *repoSuite) nothingThere() {
	s.open(repoTicket(repoT0))
	event := tracker.Event{At: repoT0, Actor: "alice", Kind: tracker.Commented, Note: "x"}
	for _, id := range []int64{0, -1, 1 << 40, math.MaxInt64} {
		_, err := s.r.Ticket(s.ctx, id)
		s.is(fmt.Sprintf("Ticket(%d)", id), err, tracker.ErrNotFound)
		_, err = s.r.Load(s.ctx, id)
		s.is(fmt.Sprintf("Load(%d)", id), err, tracker.ErrNotFound)
		t := repoTicket(repoT0)
		t.ID, t.Rev = id, 1
		event.Ticket = id
		s.is(fmt.Sprintf("Update(%d)", id), s.store(t, event, []tracker.Recipient{repoTurn("bob")}), tracker.ErrNotFound)
		_, err = s.r.Comment(s.ctx, event, []tracker.Recipient{repoTurn("bob")})
		s.is(fmt.Sprintf("Comment(%d)", id), err, tracker.ErrNotFound)
		f := repoFile("f", id, repoT0)
		s.is(fmt.Sprintf("AddFile(%d)", id), s.r.AddFile(s.ctx, f, []byte("x"), 5, event), tracker.ErrNotFound)
	}
	for _, id := range []string{"", "f", "nope", "a\x00b", "\xff"} {
		_, err := s.r.File(s.ctx, id)
		s.is(fmt.Sprintf("File(%q)", id), err, tracker.ErrNotFound)
		_, err = s.r.FileBytes(s.ctx, id)
		s.is(fmt.Sprintf("FileBytes(%q)", id), err, tracker.ErrNotFound)
		s.is(fmt.Sprintf("RemoveFile(%q)", id), s.r.RemoveFile(s.ctx, id, event), tracker.ErrNotFound)
	}
	s.equal("bob's unread", s.unread("bob"), 0)
}

func (s *repoSuite) update() {
	first := repoFull()
	first.Closed = time.Time{}
	id := s.open(first)

	// Every field changes; what must not is changed in vain.
	next := tracker.Ticket{ID: id, Rev: 1, Kind: tracker.Task, State: "done", Values: tracker.Values{
		Title: "t2", Body: "b2", Steps: "s2", Actual: "a2", Expected: "e2", Acceptance: "c2", Rank: "C", Priority: "low",
		Project: "p2", Milestone: "m2", FoundVersion: "f2", FixedVersion: "x2", Due: "2028-02-29", Assignee: "carol", Reviewer: "dave"},
		Reporter: "bob", Source: "", SourceRef: "other", Created: repoAt(90), Updated: repoAt(10), Closed: repoAt(10)}
	event := tracker.Event{Ticket: id, At: repoAt(10), Actor: "carol", Kind: tracker.Moved, Action: "pass", From: "verify", To: "done",
		Note: "好", Changes: map[tracker.Field][2]string{tracker.Title: {first.Title, "t2"}}}
	changed := repoMust[tracker.Record](s, "Update")(s.r.Update(s.ctx, next, event, []tracker.Recipient{repoTurn("bob")}))
	want := next
	want.Rev, want.Kind, want.Reporter, want.Source, want.SourceRef, want.Created =
		2, first.Kind, first.Reporter, first.Source, first.SourceRef, first.Created
	rec := s.load(id)
	s.equal("what Update returned", tidied(changed), rec)
	s.equal("after Update", rec.Ticket, want)
	if len(rec.Events) != 2 {
		s.Fatalf("%d events; want 2", len(rec.Events))
	}
	if rec.Events[1].ID <= rec.Events[0].ID {
		s.Errorf("event IDs %d then %d; later ones are higher", rec.Events[0].ID, rec.Events[1].ID)
	}
	event.ID = rec.Events[1].ID
	s.equal("the event", rec.Events[1], event)
	s.equal("bob's unread", s.unread("bob"), 1)

	// Every field that can be empty is emptied, and the ticket is open again.
	bare := tracker.Ticket{ID: id, Rev: 2, State: "failed", Values: tracker.Values{Title: "t3"}, Updated: repoAt(11)}
	s.ok("Update to empty", s.store(bare, tracker.Event{Ticket: id, At: repoAt(11), Actor: "bob", Kind: tracker.Edited, Note: "x"}, nil))
	bare.Rev, bare.Kind, bare.Reporter, bare.Source, bare.SourceRef, bare.Created =
		3, first.Kind, first.Reporter, first.Source, first.SourceRef, first.Created
	s.equal("after emptying", s.load(id).Ticket, bare)

	// A comment written since t was read is later: Updated stays there.
	repoMust[tracker.Event](s, "Comment")(s.r.Comment(s.ctx, tracker.Event{Ticket: id, At: repoAt(30), Actor: "bob", Kind: tracker.Commented, Note: "late"}, nil))
	early := bare
	early.Title, early.Updated = "t4", repoAt(20)
	s.ok("Update after a later comment", s.store(early, tracker.Event{Ticket: id, At: repoAt(20), Actor: "bob", Kind: tracker.Edited, Note: "x"}, nil))
	early.Rev, early.Updated = 4, repoAt(30)
	s.equal("Updated never goes back", s.load(id).Ticket, early)
}

func (s *repoSuite) staleRev() {
	t := repoTicket(repoT0)
	t.ID = s.open(t)
	other := s.open(repoTicket(repoAt(1)))
	edit := tracker.Event{Ticket: t.ID, At: repoAt(5), Actor: "bob", Kind: tracker.Edited, Note: "x"}
	t.Rev, t.Title, t.Updated = 1, "second", repoAt(5)
	s.ok("Update", s.store(t, edit, nil))
	before, otherBefore := s.load(t.ID), s.load(other)
	for _, rev := range []int64{1, 0, 3, -1, math.MaxInt64} {
		stale := t
		stale.Rev, stale.Title, stale.Updated = rev, "stale", repoAt(9)
		s.is(fmt.Sprintf("Update with rev %d", rev), s.store(stale, edit, []tracker.Recipient{repoTurn("carol")}), tracker.ErrConflict)
	}
	s.equal("after refused updates", s.load(t.ID), before)
	s.equal("the other ticket", s.load(other), otherBefore)
	s.equal("carol's unread", s.unread("carol"), 0)
}

func (s *repoSuite) updatesAtOnce() {
	const n = 20
	t := repoTicket(repoT0)
	t.ID, t.Rev = s.open(t), 1
	for round := range 5 {
		errs := repoAtOnce(n, func(i int) error {
			mine := t
			mine.Title, mine.Updated = fmt.Sprintf("round %d by %d", round, i), repoAt(round+1)
			return s.store(mine, tracker.Event{Ticket: t.ID, At: mine.Updated, Actor: "bob", Kind: tracker.Edited, Note: mine.Title},
				[]tracker.Recipient{{Person: "carol", Reason: tracker.ReasonWatch}})
		})
		winner := -1
		for i, err := range errs {
			switch {
			case err == nil && winner < 0:
				winner = i
			case err == nil:
				s.Errorf("round %d: both %d and %d succeeded", round, winner, i)
			default:
				s.is(fmt.Sprintf("round %d: update %d", round, i), err, tracker.ErrConflict)
			}
		}
		rec := s.load(t.ID)
		title := fmt.Sprintf("round %d by %d", round, winner)
		if rec.Ticket.Title != title || rec.Ticket.Rev != t.Rev+1 {
			s.Fatalf("round %d: stored %q rev %d; want %q rev %d", round, rec.Ticket.Title, rec.Ticket.Rev, title, t.Rev+1)
		}
		if len(rec.Events) != round+2 || rec.Events[round+1].Note != title {
			s.Fatalf("round %d: %d events, the last %q; want %d, %q", round, len(rec.Events), rec.Events[len(rec.Events)-1].Note, round+2, title)
		}
		s.equal("carol's unread", s.unread("carol"), round+1)
		t.Rev++
	}
}

func (s *repoSuite) comment() {
	t := repoTicket(repoT0)
	t.ID, t.Rev = s.open(t), 1
	e := tracker.Event{Ticket: t.ID, At: repoAt(10), Actor: "bob", Kind: tracker.Commented, Note: "第一行\n第二行"}
	got := repoMust[tracker.Event](s, "Comment")(s.r.Comment(s.ctx, e, []tracker.Recipient{{Person: "alice", Reason: tracker.ReasonComment}}))
	rec := s.load(t.ID)
	if len(rec.Events) != 2 || got.ID != rec.Events[1].ID || got.ID == 0 {
		s.Fatalf("Comment returned event %d; stored are %+v", got.ID, rec.Events)
	}
	e.ID = got.ID
	got.Changes, got.Mentions = nil, nil
	s.equal("what Comment returned", got, e)
	s.equal("the stored comment", rec.Events[1], e)
	t.Updated = repoAt(10)
	s.equal("the ticket", rec.Ticket, t)
	s.equal("alice's unread", s.unread("alice"), 1)

	// One that arrives late does not set the ticket back.
	repoMust[tracker.Event](s, "Comment")(s.r.Comment(s.ctx, tracker.Event{Ticket: t.ID, At: repoAt(5), Actor: "bob", Kind: tracker.Commented, Note: "late"}, nil))
	s.equal("after an older comment", s.load(t.ID).Ticket, t)
}

func (s *repoSuite) commentsAtOnce() {
	const n = 20
	t := repoTicket(repoT0)
	t.ID, t.Rev = s.open(t), 1
	for i, err := range repoAtOnce(n+1, func(i int) error {
		if i == n {
			up := t
			up.Title, up.Updated = "changed", repoAt(3)
			return s.store(up, tracker.Event{Ticket: t.ID, At: repoAt(3), Actor: "bob", Kind: tracker.Edited, Note: "edit"}, nil)
		}
		_, err := s.r.Comment(s.ctx, tracker.Event{Ticket: t.ID, At: repoAt(10 + i), Actor: "carol", Kind: tracker.Commented, Note: fmt.Sprint(i)},
			[]tracker.Recipient{{Person: "alice", Reason: tracker.ReasonComment}})
		return err
	}) {
		s.ok(fmt.Sprintf("call %d", i), err)
	}
	rec := s.load(t.ID)
	t.Rev, t.Title, t.Updated = 2, "changed", repoAt(10+n-1)
	s.equal("the ticket", rec.Ticket, t)
	s.equal("events", len(rec.Events), n+2)
	s.equal("alice's unread", s.unread("alice"), n)
}

// Every Update adds one to Rev and one event, so in any Record they agree.
func (s *repoSuite) loadIsOneMoment() {
	t := repoTicket(repoT0)
	t.ID, t.Rev = s.open(t), 1
	const updates = 60
	done := make(chan error, 1)
	go func() {
		for i := range updates {
			mine := t
			mine.Rev, mine.Updated = int64(i+1), repoAt(i+1)
			if err := s.store(mine, tracker.Event{Ticket: t.ID, At: mine.Updated, Actor: "bob", Kind: tracker.Edited, Note: "x"}, nil); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for {
		rec := s.load(t.ID)
		if int64(len(rec.Events)) != rec.Ticket.Rev || !rec.Events[len(rec.Events)-1].At.Equal(rec.Ticket.Updated) {
			s.Errorf("rev %d updated %v, but %d events up to %v", rec.Ticket.Rev, rec.Ticket.Updated, len(rec.Events), rec.Events[len(rec.Events)-1].At)
		}
		select {
		case err := <-done:
			s.ok("Update", err)
			return
		default:
		}
	}
}

func repoFile(id string, ticket int64, at time.Time) tracker.File {
	return tracker.File{ID: id, Ticket: ticket, Name: "截圖 " + id + ".png", Type: "image/png", Size: 4, AddedBy: "bob", Added: at}
}

func (s *repoSuite) addFile(id string, ticket int64, at time.Time, max int) error {
	return s.r.AddFile(s.ctx, repoFile(id, ticket, at), []byte("\x00\xff"+id[:1]+"\n"), max,
		tracker.Event{Ticket: ticket, At: at, Actor: "bob", Kind: tracker.FileAdded, Note: repoFile(id, ticket, at).Name})
}

func (s *repoSuite) files() {
	t := repoTicket(repoT0)
	t.ID, t.Rev = s.open(t), 1
	other := s.open(repoTicket(repoT0))
	s.ok("AddFile to the other ticket", s.addFile("z", other, repoAt(1), 1)) // the limit is each ticket's own
	// In an order that is neither the IDs' nor its reverse.
	s.ok("AddFile b", s.addFile("b", t.ID, repoAt(1), 3))
	s.ok("AddFile c", s.addFile("c", t.ID, repoAt(2), 3))
	s.ok("AddFile a", s.addFile("a", t.ID, repoAt(3), 3))
	want := []tracker.File{repoFile("b", t.ID, repoAt(1)), repoFile("c", t.ID, repoAt(2)), repoFile("a", t.ID, repoAt(3))}
	rec := s.load(t.ID)
	s.equal("files, oldest first", rec.Files, want)
	t.Updated = repoAt(3)
	s.equal("the ticket", rec.Ticket, t)
	if len(rec.Events) != 4 || rec.Events[1].Kind != tracker.FileAdded || rec.Events[1].Note != want[0].Name {
		s.Errorf("events: %+v", rec.Events)
	}
	s.equal("File", repoMust[tracker.File](s, "File")(s.r.File(s.ctx, "c")), want[1])
	s.equal("FileBytes", repoMust[[]byte](s, "FileBytes")(s.r.FileBytes(s.ctx, "c")), []byte("\x00\xffc\n"))

	s.is("AddFile over the limit", s.addFile("d", t.ID, repoAt(9), 3), tracker.ErrTooManyFiles)
	s.equal("after a refused file", s.load(t.ID), rec)
	_, err := s.r.File(s.ctx, "d")
	s.is("File that was refused", err, tracker.ErrNotFound)

	remove := tracker.Event{Ticket: t.ID, At: repoAt(20), Actor: "alice", Kind: tracker.FileRemoved, Note: want[1].Name}
	s.ok("RemoveFile", s.r.RemoveFile(s.ctx, "c", remove))
	rec = s.load(t.ID)
	s.equal("files without the removed one", rec.Files, []tracker.File{want[0], want[2]})
	remove.ID = rec.Events[len(rec.Events)-1].ID
	s.equal("the event", rec.Events[len(rec.Events)-1], remove)
	t.Updated = repoAt(20)
	s.equal("the ticket after it", rec.Ticket, t)
	want[1].Removed = repoAt(20)
	s.equal("a removed File", repoMust[tracker.File](s, "File")(s.r.File(s.ctx, "c")), want[1])
	s.equal("its bytes are kept", repoMust[[]byte](s, "FileBytes")(s.r.FileBytes(s.ctx, "c")), []byte("\x00\xffc\n"))
	remove.At = repoAt(25)
	s.is("RemoveFile twice", s.r.RemoveFile(s.ctx, "c", remove), tracker.ErrNotFound)
	s.equal("after removing it twice", s.load(t.ID), rec)
	s.equal("and the File", repoMust[tracker.File](s, "File")(s.r.File(s.ctx, "c")), want[1])

	// A removed file does not count; an old time does not set the ticket back.
	s.ok("AddFile in its place", s.addFile("d", t.ID, repoAt(4), 3))
	remove.At = repoAt(5)
	s.ok("RemoveFile late", s.r.RemoveFile(s.ctx, "d", remove))
	s.equal("the ticket in the end", s.load(t.ID).Ticket, t)
	s.equal("the other ticket's files", len(s.load(other).Files), 1)
}

// A closed ticket takes no files and gives none up, until it is open again.
func (s *repoSuite) filesOfClosed() {
	t := repoTicket(repoT0)
	t.ID, t.Rev = s.open(t), 1
	s.ok("AddFile", s.addFile("a", t.ID, repoAt(1), 1))
	remove := tracker.Event{Ticket: t.ID, At: repoAt(9), Actor: "bob", Kind: tracker.FileRemoved}
	t.State, t.Updated, t.Closed = "done", repoAt(5), repoAt(5)
	s.ok("Update", s.store(t, tracker.Event{Ticket: t.ID, At: repoAt(5), Actor: "bob", Kind: tracker.Moved}, nil))
	before := s.load(t.ID)
	s.is("AddFile", s.addFile("b", t.ID, repoAt(9), 5), tracker.ErrForbidden)
	s.is("AddFile over the limit", s.addFile("b", t.ID, repoAt(9), 1), tracker.ErrForbidden)
	s.is("RemoveFile", s.r.RemoveFile(s.ctx, "a", remove), tracker.ErrForbidden)
	s.equal("the closed ticket", s.load(t.ID), before)
	_, err := s.r.File(s.ctx, "b")
	s.is("File that was refused", err, tracker.ErrNotFound)
	t.Rev, t.State, t.Updated, t.Closed = 2, "todo", repoAt(10), time.Time{}
	s.ok("Update", s.store(t, tracker.Event{Ticket: t.ID, At: repoAt(10), Actor: "bob", Kind: tracker.Moved}, nil))
	s.ok("AddFile once it is open again", s.addFile("b", t.ID, repoAt(11), 5))
	s.ok("RemoveFile once it is open again", s.r.RemoveFile(s.ctx, "a", remove))
}

// Whatever comes at the same moment as the closing is stored before it or not
// at all.
func (s *repoSuite) filesWhileClosing() {
	for round := range 20 {
		t := repoTicket(repoT0)
		t.ID, t.Rev = s.open(t), 1
		there, more := fmt.Sprint("there", round), fmt.Sprint("more", round)
		s.ok("AddFile", s.addFile(there, t.ID, repoAt(1), 5))
		t.State, t.Updated, t.Closed = "done", repoAt(5), repoAt(5)
		errs := repoAtOnce(3, func(i int) error {
			switch i {
			case 0:
				return s.store(t, tracker.Event{Ticket: t.ID, At: repoAt(5), Actor: "bob", Kind: tracker.Moved}, nil)
			case 1:
				return s.addFile(more, t.ID, repoAt(5), 5)
			}
			return s.r.RemoveFile(s.ctx, there, tracker.Event{Ticket: t.ID, At: repoAt(5), Actor: "bob", Kind: tracker.FileRemoved})
		})
		s.ok("Update", errs[0])
		rec, stored := s.load(t.ID), 0
		for _, err := range errs[1:] {
			if err == nil {
				stored++
			} else {
				s.is(fmt.Sprintf("round %d: a file while it closes", round), err, tracker.ErrForbidden)
			}
		}
		if last := rec.Events[len(rec.Events)-1].Kind; last != tracker.Moved || len(rec.Events) != 3+stored {
			s.Fatalf("round %d: %d changes of files were stored, the last of %d events is %s", round, stored, len(rec.Events), last)
		}
	}
}

func (s *repoSuite) filesAtOnce() {
	const there, max, n = 2, 5, 12
	id := s.open(repoTicket(repoT0))
	for i := range there {
		s.ok("AddFile", s.addFile(fmt.Sprintf("old%d", i), id, repoAt(1), max))
	}
	added := 0
	for i, err := range repoAtOnce(n, func(i int) error { return s.addFile(fmt.Sprintf("new%d", i), id, repoAt(2), max) }) {
		_, ferr := s.r.File(s.ctx, fmt.Sprintf("new%d", i))
		if err == nil {
			added++
			s.ok("File after it was added", ferr)
			continue
		}
		s.is(fmt.Sprintf("AddFile %d", i), err, tracker.ErrTooManyFiles)
		s.is("File that was refused", ferr, tracker.ErrNotFound)
	}
	rec := s.load(id)
	if added != max-there || len(rec.Files) != max || len(rec.Events) != 1+max {
		s.Errorf("%d were added, there are %d files and %d events; want %d, %d and %d",
			added, len(rec.Files), len(rec.Events), max-there, max, 1+max)
	}
}

func (s *repoSuite) removalsAtOnce() {
	id := s.open(repoTicket(repoT0))
	s.ok("AddFile", s.addFile("f", id, repoAt(1), 5))
	removed := 0
	for i, err := range repoAtOnce(10, func(int) error {
		return s.r.RemoveFile(s.ctx, "f", tracker.Event{Ticket: id, At: repoAt(2), Actor: "bob", Kind: tracker.FileRemoved})
	}) {
		if err == nil {
			removed++
			continue
		}
		s.is(fmt.Sprintf("RemoveFile %d", i), err, tracker.ErrNotFound)
	}
	if rec := s.load(id); removed != 1 || len(rec.Events) != 3 {
		s.Errorf("removed %d times, %d events; want 1 and 3", removed, len(rec.Events))
	}
}

func (s *repoSuite) list(f tracker.Filter) []tracker.Ticket {
	s.Helper()
	return repoMust[[]tracker.Ticket](s, "List")(s.r.List(s.ctx, f))
}

func repoIDs(list []tracker.Ticket) []int64 {
	ids := []int64{}
	for _, t := range list {
		ids = append(ids, t.ID)
	}
	return ids
}

// Words are looked for literally, wherever they are; only ASCII letters match
// in either case.
func (s *repoSuite) words() {
	texts := []string{`100% sure`, `100 sure`, `snake_case`, `snakeXcase`, `C:\temp`, `C:temp`, `Straße É`, `strasse é`, `登入 失敗`, `kelvin`, "\u212Aelvin", `it's "q" $1`}
	ids := map[string]int64{}
	for i, text := range texts {
		t := repoTicket(repoAt(i))
		if i%2 == 0 {
			t.Title = text
		} else {
			t.Body = text
		}
		ids[text] = s.open(t)
	}
	for _, c := range []struct {
		words []string
		want  []string
	}{
		{[]string{"100%"}, []string{`100% sure`}},
		{[]string{"%"}, []string{`100% sure`}},
		{[]string{"_"}, []string{`snake_case`}},
		{[]string{"E_C"}, []string{`snake_case`}},
		{[]string{`\`}, []string{`C:\temp`}},
		{[]string{`c:\T`}, []string{`C:\temp`}},
		{[]string{`\%`}, nil},
		{[]string{"SURE"}, []string{`100% sure`, `100 sure`}},
		{[]string{"100", "sure", "%"}, []string{`100% sure`}},
		{[]string{"100", "temp"}, nil},
		{[]string{"é"}, []string{`strasse é`}},
		{[]string{"É"}, []string{`Straße É`}},
		{[]string{"KELVIN"}, []string{`kelvin`}},
		{[]string{"失敗", "登入"}, []string{`登入 失敗`}},
		{[]string{`'S "Q" $1`}, []string{`it's "q" $1`}},
	} {
		want := []int64{}
		for _, text := range slices.Backward(texts) {
			if slices.Contains(c.want, text) {
				want = append(want, ids[text])
			}
		}
		s.equal(fmt.Sprintf("List with words %q", c.words), repoIDs(s.list(tracker.Filter{Words: c.words, Limit: 50})), want)
	}
	// Two words may be found in different places, not one across them.
	t := repoTicket(repoAt(50))
	t.Title, t.Body = "front", "back"
	id := s.open(t)
	s.equal("one word in each", repoIDs(s.list(tracker.Filter{Words: []string{"back", "front"}, Limit: 50})), []int64{id})
	s.equal("one word across", repoIDs(s.list(tracker.Filter{Words: []string{"frontback"}, Limit: 50})), []int64{})
	// Only the title and the body are searched.
	t = repoFull()
	t.Title, t.Body, t.Steps, t.Project = "x", "y", "zzhidden", "zzhidden"
	s.open(t)
	s.equal("a word in another field", repoIDs(s.list(tracker.Filter{Words: []string{"zzhidden"}, Limit: 50})), []int64{})
}

func (s *repoSuite) number() {
	closed := repoTicket(repoAt(1))
	closed.State, closed.Closed, closed.Rank = "done", repoAt(1), "A"
	id := s.open(closed)
	word := repoTicket(repoAt(2))
	word.Title = "with the word"
	other := s.open(word)
	open := []tracker.StateRef{{Kind: tracker.Task, State: "todo"}}
	for _, c := range []struct {
		name string
		f    tracker.Filter
		want []int64
	}{
		{"whatever the words and the states", tracker.Filter{Number: id, Words: []string{"word"}, States: open}, []int64{other, id}},
		{"with no state at all", tracker.Filter{Number: id, States: []tracker.StateRef{}}, []int64{id}},
		{"found by the word too", tracker.Filter{Number: other, Words: []string{"word"}}, []int64{other}},
		{"no such number", tracker.Filter{Number: 1 << 40, Words: []string{"word"}}, []int64{other}},
		{"the kind still holds", tracker.Filter{Number: id, Words: []string{"word"}, Kind: tracker.Bug}, []int64{}},
		{"the rank still holds", tracker.Filter{Number: id, Words: []string{"nowhere"}, Rank: "V"}, []int64{}},
		{"the reporter still holds", tracker.Filter{Number: id, Words: []string{"nowhere"}, Reporter: "bob"}, []int64{}},
		{"the cursor still holds", tracker.Filter{Number: id, Words: []string{"word"}, After: &tracker.Cursor{Updated: repoAt(1), ID: id}}, []int64{}},
		{"alone it narrows nothing", tracker.Filter{Number: id}, []int64{other, id}},
	} {
		c.f.Limit = 50
		s.equal("number: "+c.name, repoIDs(s.list(c.f)), c.want)
	}
}

var repoStates = []tracker.StateRef{
	{Kind: tracker.Bug, State: "triage"}, {Kind: tracker.Bug, State: "done"},
	{Kind: tracker.Task, State: "todo"}, {Kind: tracker.Task, State: "done"}, {Kind: tracker.Improvement, State: "todo"},
}

func repoPick[T any](r *rand.Rand, list ...T) T { return list[r.Intn(len(list))] }

func repoSome[T any](r *rand.Rand, list []T) []T {
	out := []T{}
	for _, v := range list {
		if r.Intn(2) == 0 {
			out = append(out, v)
		}
	}
	return out
}

// random stores n tickets with few different values, so that every filter
// finds some, and several updated at the same time. It returns them as a list
// shows them, with the body kept beside.
func (s *repoSuite) random(r *rand.Rand, n int) (list []tracker.Ticket, body map[int64]string) {
	s.Helper()
	body = map[int64]string{}
	for range n {
		st := repoPick(r, repoStates...)
		t := tracker.Ticket{Kind: st.Kind, State: st.State, Values: tracker.Values{
			Title: repoPick(r, "Red", "red Blue", "green"), Body: repoPick(r, "", "blue", "RED green"),
			Steps: "s", Actual: "a", Expected: "e", Acceptance: "c",
			Rank: repoPick(r, "", "V", "A"), Milestone: repoPick(r, "", "M1", "m1", "M1 "), Due: repoPick(r, "", "2026-12-31", "2027-01-02"), Priority: repoPick(r, "", "high", "low"),
			Assignee: repoPick(r, "", "alice", "bob", "carol"), Reviewer: repoPick(r, "", "bob", "dave")},
			Reporter: repoPick(r, "alice", "bob", "dave"), Created: repoT0, Updated: repoAt(r.Intn(8))}
		if st.State == "done" {
			t.Closed = t.Updated
		}
		t.ID, t.Rev = s.open(t), 1
		body[t.ID] = t.Body
		t.Body, t.Steps, t.Actual, t.Expected, t.Acceptance = "", "", "", "", ""
		list = append(list, t)
	}
	slices.SortFunc(list, repoListOrder)
	return list, body
}

func repoListOrder(a, b tracker.Ticket) int {
	return cmp.Or(b.Updated.Compare(a.Updated), cmp.Compare(b.ID, a.ID))
}

// randomFilter is a filter that finds some of the tickets random stores.
func randomFilter(r *rand.Rand, number int64) (f tracker.Filter) {
	if r.Intn(3) == 0 {
		f.Words = repoSome(r, []string{"red", "BLUE", "gree"})
	}
	if r.Intn(2) == 0 {
		f.States = repoSome(r, repoStates)
	}
	if r.Intn(4) == 0 {
		f.Number = number
	}
	if r.Intn(4) == 0 {
		f.Kind = repoPick(r, tracker.Kinds()...)
	}
	if r.Intn(4) == 0 {
		f.Rank = repoPick(r, "V", "A", "C")
	}
	if r.Intn(4) == 0 {
		f.Assignee = repoPick(r, "alice", "bob", "dave")
	}
	if r.Intn(4) == 0 {
		f.Reporter = repoPick(r, "alice", "bob")
	}
	if r.Intn(4) == 0 {
		f.Milestone = repoPick(r, "M1", "m1")
	}
	f.Open = r.Intn(4) == 0
	if r.Intn(4) == 0 {
		f.Holder = &tracker.Holder{Person: repoPick(r, "alice", "bob", "dave", ""), Reviewing: repoSome(r, repoStates)}
	}
	if r.Intn(4) == 0 {
		f.DueFrom = repoPick(r, "2026-12-31", "2027-01-01", "2027-01-02")
	}
	if r.Intn(4) == 0 {
		f.DueBefore = repoPick(r, "2026-12-31", "2027-01-01", "2027-01-03")
	}
	if r.Intn(4) == 0 {
		f.Ranks = repoSome(r, []string{"V", "S", "A"})
	}
	return f
}

// listReference compares List with the sentences of tracker.Filter and
// tracker.Order written out in Go, for many of them, page by page.
func (s *repoSuite) listReference() {
	r := rand.New(rand.NewSource(1))
	all, body := s.random(r, 80)
	nonempty := 0
	for range 800 {
		f := randomFilter(r, repoPick(r, all...).ID)
		if r.Intn(3) > 0 {
			f.Order = randomOrder(r)
		}
		want := []tracker.Ticket{}
		for _, t := range inOrder(all, f.Order) {
			found := true
			for _, w := range f.Words {
				w = strings.ToLower(w)
				found = found && (strings.Contains(strings.ToLower(t.Title), w) || strings.Contains(strings.ToLower(body[t.ID]), w))
			}
			if f.States != nil && !slices.Contains(f.States, tracker.StateRef{Kind: t.Kind, State: t.State}) {
				found = false
			}
			if f.Number == t.ID {
				found = true
			}
			if f.Holder != nil && f.Holder.Person != map[bool]string{true: t.Reviewer, false: t.Assignee}[slices.Contains(f.Holder.Reviewing, tracker.StateRef{Kind: t.Kind, State: t.State})] {
				found = false
			}
			if found && (f.DueFrom == "" || t.Due >= f.DueFrom) && (f.Kind == "" || f.Kind == t.Kind) && (f.Rank == "" || f.Rank == t.Rank) &&
				(f.Assignee == "" || f.Assignee == t.Assignee) && (f.Reporter == "" || f.Reporter == t.Reporter) &&
				(f.Milestone == "" || f.Milestone == t.Milestone) && (!f.Open || t.Closed.IsZero()) &&
				(f.DueBefore == "" || t.Due != "" && t.Due < f.DueBefore) && (f.Ranks == nil || slices.Contains(f.Ranks, t.Rank)) {
				want = append(want, t)
			}
		}
		if len(want) > 0 {
			nonempty++
		}
		got := []tracker.Ticket{}
		f.Limit = 1 + r.Intn(30)
		for {
			page := s.list(f)
			if len(page) > f.Limit {
				s.Fatalf("%+v: a page of %d tickets", f, len(page))
			}
			got = append(got, page...)
			if len(page) < f.Limit || len(got) > len(all) {
				break
			}
			last := page[len(page)-1]
			f.After = &tracker.Cursor{Updated: last.Updated, ID: last.ID}
			if f.Order != nil {
				f.After.Value = orderValue(last, f.Order.By)
			}
		}
		if !reflect.DeepEqual(got, want) {
			s.Fatalf("List %+v in pages of %d:\n got %v\nwant %v", f, f.Limit, got, want)
		}
	}
	if nonempty < 100 {
		s.Errorf("only %d of 800 filters found anything", nonempty)
	}
	s.equal("List with limit 0", len(s.list(tracker.Filter{})), 0)
}

// inboxReference does the same for Inbox.
func (s *repoSuite) inboxReference() {
	r := rand.New(rand.NewSource(2))
	all, _ := s.random(r, 80)
	inactive := []string{"bob", "dave"}
	for _, p := range inactive {
		s.set(tracker.PersonChange{Subject: p, Role: tracker.Member})
	}
	seats := []tracker.SeatRef{}
	for _, st := range repoStates {
		for _, seat := range []tracker.Seat{tracker.SeatReporter, tracker.SeatAssignee, tracker.SeatReviewer} {
			seats = append(seats, tracker.SeatRef{StateRef: st, Seat: seat})
		}
	}
	byID := func(a, b tracker.Ticket) int { return cmp.Compare(a.ID, b.ID) }
	nonempty := 0
	for range 300 {
		q := tracker.Inbox{Person: repoPick(r, "alice", "bob", "carol")}
		if r.Intn(2) == 0 {
			q.States = repoSome(r, repoStates)
		}
		if r.Intn(3) == 0 {
			q.All = repoSome(r, repoStates[:3])
		}
		if r.Intn(2) == 0 {
			q.Vacant = repoSome(r, repoSome(r, seats))
		}
		want := []tracker.Ticket{}
		for _, t := range all {
			st := tracker.StateRef{Kind: t.Kind, State: t.State}
			found := slices.Contains(q.All, st) ||
				slices.Contains(q.States, st) && slices.Contains([]string{t.Reporter, t.Assignee, t.Reviewer}, q.Person)
			for seat, who := range map[tracker.Seat]string{
				tracker.SeatReporter: t.Reporter, tracker.SeatAssignee: t.Assignee, tracker.SeatReviewer: t.Reviewer} {
				found = found || slices.Contains(q.Vacant, tracker.SeatRef{StateRef: st, Seat: seat}) && (who == "" || slices.Contains(inactive, who))
			}
			if found {
				want = append(want, t)
			}
		}
		if len(want) > 0 {
			nonempty++
		}
		got := append([]tracker.Ticket{}, repoMust[[]tracker.Ticket](s, "Inbox")(s.r.Inbox(s.ctx, q))...)
		slices.SortFunc(got, byID)
		slices.SortFunc(want, byID)
		if !reflect.DeepEqual(got, want) {
			s.Fatalf("Inbox %+v:\n got %v\nwant %v", q, got, want)
		}
	}
	if nonempty < 100 {
		s.Errorf("only %d of 300 inboxes held anything", nonempty)
	}
}

func (s *repoSuite) statesInUse() {
	s.equal("no tickets", len(repoMust[[]tracker.StateUse](s, "StatesInUse")(s.r.StatesInUse(s.ctx))), 0)
	for i, st := range []tracker.StateRef{repoStates[0], repoStates[2], repoStates[0], repoStates[4], repoStates[2], repoStates[2]} {
		t := repoTicket(repoT0)
		t.Kind, t.State = st.Kind, st.State
		if i >= 4 {
			t.Closed = repoAt(1)
		}
		s.open(t)
	}
	got := repoMust[[]tracker.StateUse](s, "StatesInUse")(s.r.StatesInUse(s.ctx))
	slices.SortFunc(got, func(a, b tracker.StateUse) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.State, b.State), cmp.Compare(fmt.Sprint(a.Closed), fmt.Sprint(b.Closed)))
	})
	s.equal("states in use", got, []tracker.StateUse{{StateRef: repoStates[0]}, {StateRef: repoStates[4]}, {StateRef: repoStates[2]}, {StateRef: repoStates[2], Closed: true}})
}

func (s *repoSuite) notices() {
	t := repoTicket(repoT0)
	t.ID, t.Rev = s.open(t, repoTurn("bob")), 1
	for i := range 4 {
		repoMust[tracker.Event](s, "Comment")(s.r.Comment(s.ctx, tracker.Event{Ticket: t.ID, At: repoAt(i + 1), Actor: "alice", Kind: tracker.Commented, Note: fmt.Sprint(i)},
			[]tracker.Recipient{{Person: "bob", Reason: tracker.ReasonComment}, {Person: "carol", Reason: tracker.ReasonWatch}}))
	}
	up := t
	up.Title, up.Updated = "renamed", repoAt(9)
	s.ok("Update", s.store(up, tracker.Event{Ticket: t.ID, At: repoAt(9), Actor: "alice", Kind: tracker.Edited, Note: "x",
		Changes: map[tracker.Field][2]string{tracker.Title: {t.Title, "renamed"}}}, nil))

	all := s.noticesOf("bob", 10)
	if len(all) != 5 || s.unread("bob") != 5 {
		s.Fatalf("bob has %d notices, %d unread; want 5 and 5", len(all), s.unread("bob"))
	}
	events := s.load(t.ID).Events
	for i, n := range all {
		if i > 0 && n.ID >= all[i-1].ID {
			s.Errorf("notice %d comes after %d; the highest is first", n.ID, all[i-1].ID)
		}
		s.equal("the notice's event", n.Event, events[4-i])
		if n.Title != "renamed" || n.Kind != t.Kind || n.Read {
			s.Errorf("notice %d: %s %q read %v; want the title now, unread", n.ID, n.Kind, n.Title, n.Read)
		}
	}
	if all[4].Reason != tracker.ReasonTurn || all[0].Reason != tracker.ReasonComment {
		s.Errorf("reasons: %+v", all)
	}
	s.equal("the latest two", s.noticesOf("bob", 2), all[:2])
	s.equal("a stranger's notices", len(s.noticesOf("nobody", 10))+s.unread("nobody"), 0)

	// Only the second newest, and nothing when the range is empty.
	s.ok("ReadNotices of one", s.r.ReadNotices(s.ctx, "bob", all[1].ID, all[1].ID, repoAt(19)))
	s.ok("ReadNotices of an empty range", s.r.ReadNotices(s.ctx, "bob", all[1].ID, all[2].ID, repoAt(19)))
	all[1].Read = true
	s.equal("after reading one", s.noticesOf("bob", 10), all)
	s.equal("bob's unread", s.unread("bob"), 4)
	// Up to and including the third newest; only bob's.
	s.ok("ReadNotices", s.r.ReadNotices(s.ctx, "bob", 0, all[2].ID, repoAt(20)))
	for i := range all {
		all[i].Read = i >= 1
	}
	s.equal("after reading three more", s.noticesOf("bob", 10), all)
	s.equal("bob's unread", s.unread("bob"), 1)
	s.equal("carol's unread", s.unread("carol"), 4)
	s.ok("ReadNotices again", s.r.ReadNotices(s.ctx, "bob", 0, all[2].ID, repoAt(21)))
	s.ok("ReadNotices of nothing", s.r.ReadNotices(s.ctx, "bob", 0, 0, repoAt(21)))
	s.equal("nothing more is read", s.noticesOf("bob", 10), all)
	s.ok("ReadNotices beyond the last", s.r.ReadNotices(s.ctx, "bob", 0, math.MaxInt64, repoAt(22)))
	s.equal("bob's unread in the end", s.unread("bob"), 0)
}

func (s *repoSuite) noSharedMemory() {
	changes := map[tracker.Field][2]string{tracker.Title: {"a", "b"}}
	want := maps.Clone(changes)
	t := repoTicket(repoT0)
	made := repoMust[tracker.Record](s, "Create")(s.r.Create(s.ctx, t, "", tracker.Event{At: repoT0, Actor: "alice", Kind: tracker.Created, To: "todo", Changes: changes},
		[]tracker.Recipient{repoTurn("bob")}))
	id := made.Ticket.ID
	made.Events[0].Changes[tracker.Title], made.Events[0].Note = [2]string{"w", "w"}, "w"
	raw := []byte("data")
	s.ok("AddFile", s.r.AddFile(s.ctx, repoFile("f", id, repoT0), raw, 5, tracker.Event{Ticket: id, At: repoT0, Actor: "bob", Kind: tracker.FileAdded}))

	// What was given is changed, then what was returned.
	changes[tracker.Title], raw[0] = [2]string{"x", "x"}, 'X'
	for range 2 {
		rec := s.load(id)
		s.equal("the event's changes", rec.Events[0].Changes, want)
		s.equal("the files", rec.Files, []tracker.File{repoFile("f", id, repoT0)})
		b := repoMust[[]byte](s, "FileBytes")(s.r.FileBytes(s.ctx, "f"))
		s.equal("the bytes", string(b), "data")
		n := s.noticesOf("bob", 1)
		s.equal("the notice's changes", n[0].Event.Changes, want)
		rec.Events[0].Changes[tracker.Title], rec.Events[0].Note, rec.Files[0].Name, b[0] = [2]string{"y", "y"}, "y", "y", 'Y'
		n[0].Event.Changes[tracker.Body] = [2]string{"z", "z"}
	}
}
