package store_test

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/knowledge"
	"guildhall/internal/store"
	"guildhall/internal/tracker"
	"guildhall/internal/tracker/trackertest"
)

// The behaviour every tracker.Repository has.
func TestTrackerRepositoryConformance(t *testing.T) {
	trackertest.RunRepository(t, func(t *testing.T) tracker.Repository {
		repo, _ := newRepo(t)
		return repo.Tracker()
	})
}

// newTracker has the people alice and bob, one ticket and a file "f" on it.
func newTracker(t *testing.T, opts ...store.Option) (*store.TrackerStore, *pgxpool.Pool, tracker.Ticket) {
	t.Helper()
	ctx := context.Background()
	repo, pool := newRepo(t, opts...)
	s := repo.Tracker()
	for _, p := range []string{"alice", "bob"} {
		if _, err := s.SeePerson(ctx, tracker.Person{Subject: p, Account: p, Role: tracker.Member, Active: true, FirstSeen: t0, LastSeen: t0}); err != nil {
			t.Fatal(err)
		}
	}
	k := tracker.Ticket{Kind: tracker.Task, State: "todo", Values: tracker.Values{Title: "a ticket"}, Reporter: "alice", Created: t0, Updated: t0}
	made, err := s.Create(ctx, k, "", tracker.Event{At: t0, Actor: "alice", Kind: tracker.Created, To: "todo"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	k.ID, k.Rev = made.Ticket.ID, 1
	if err := s.AddFile(ctx, trackerFile("f", k.ID), []byte("x"), 5, tracker.Event{At: t0, Actor: "bob", Kind: tracker.FileAdded}); err != nil {
		t.Fatal(err)
	}
	return s, pool, k
}

func trackerFile(id string, ticket int64) tracker.File {
	return tracker.File{ID: id, Ticket: ticket, Name: id, Type: "image/png", Size: 1, AddedBy: "bob", Added: t0}
}

// trackerWrites is every write to a ticket, with the event and the recipients given.
func trackerWrites(s *store.TrackerStore, k tracker.Ticket) map[string]func(context.Context, tracker.Event, []tracker.Recipient) error {
	k.Title, k.Updated = "changed", t0.Add(time.Hour)
	return map[string]func(context.Context, tracker.Event, []tracker.Recipient) error{
		"Create": func(ctx context.Context, e tracker.Event, to []tracker.Recipient) error {
			_, err := s.Create(ctx, k, "", e, to)
			return err
		},
		"Update": func(ctx context.Context, e tracker.Event, to []tracker.Recipient) error {
			_, err := s.Update(ctx, k, e, to)
			return err
		},
		"Comment": func(ctx context.Context, e tracker.Event, to []tracker.Recipient) error {
			_, err := s.Comment(ctx, e, to)
			return err
		},
		"AddFile": func(ctx context.Context, e tracker.Event, _ []tracker.Recipient) error {
			return s.AddFile(ctx, trackerFile("new", k.ID), []byte("x"), 5, e)
		},
		"RemoveFile": func(ctx context.Context, e tracker.Event, _ []tracker.Recipient) error {
			return s.RemoveFile(ctx, "f", e)
		},
	}
}

func trackerEvent(k tracker.Ticket) tracker.Event {
	return tracker.Event{Ticket: k.ID, At: t0.Add(time.Hour), Actor: "bob", Kind: tracker.Commented, Note: "x"}
}

// trackerDump is everything the module has stored.
func trackerDump(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var b strings.Builder
	for _, table := range []string{"people", "tickets", "events", "files", "notices", "dailies", "links"} {
		var rows string
		if err := pool.QueryRow(context.Background(), `SELECT coalesce(string_agg(x::text, E'\n' ORDER BY x::text), '') FROM tracker_`+table+` x`).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		b.WriteString(table + ":\n" + rows + "\n")
	}
	return b.String()
}

// Rule 24: when the event or a notice cannot be stored, neither is the rest.
func TestTrackerWritesAreWholeOrNotAtAll(t *testing.T) {
	ctx := context.Background()
	s, pool, k := newTracker(t)
	before := trackerDump(t, pool)
	bob := tracker.Recipient{Person: "bob", Reason: tracker.ReasonTurn}
	for name, write := range trackerWrites(s, k) {
		e := trackerEvent(k)
		stranger := e
		stranger.Actor = "nobody"
		unknown := e
		unknown.Kind = "no such kind"
		nul := e
		nul.Changes = map[tracker.Field][2]string{tracker.Title: {"", "a\x00b"}}
		cases := map[string]func() error{
			"an event by nobody known":     func() error { return write(ctx, stranger, nil) },
			"an event of an unknown kind":  func() error { return write(ctx, unknown, nil) },
			"a change that cannot be kept": func() error { return write(ctx, nul, nil) },
			"a notice to nobody known": func() error {
				return write(ctx, e, []tracker.Recipient{bob, {Person: "nobody", Reason: tracker.ReasonWatch}})
			},
			"two notices to the same one":   func() error { return write(ctx, e, []tracker.Recipient{bob, bob}) },
			"a notice for an unknown cause": func() error { return write(ctx, e, []tracker.Recipient{bob, {Person: "alice", Reason: "whim"}}) },
		}
		for what, call := range cases {
			if strings.Contains(what, "notice") && strings.HasSuffix(name, "File") {
				continue // files notify nobody
			}
			if err := call(); err == nil {
				t.Errorf("%s with %s succeeded", name, what)
			}
			if after := trackerDump(t, pool); after != before {
				t.Fatalf("%s with %s left something behind:\n%s\nbefore:\n%s", name, what, after, before)
			}
		}
	}
	// The same calls do succeed with nothing wrong, each on its own.
	for name, write := range trackerWrites(s, k) {
		if err := write(ctx, trackerEvent(k), []tracker.Recipient{bob}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// noTrackerSQL is noSessionSQL for the tables of this module.
func noTrackerSQL(t *testing.T, what string, err error) {
	t.Helper()
	noSessionSQL(t, what, err)
	if strings.Contains(err.Error(), "tracker_") {
		t.Errorf("%s: the message %q names a table", what, err)
	}
}

// Text PostgreSQL cannot hold is this module's ErrInvalid, not the other's.
func TestTrackerTextPostgreSQLRejectsIsInvalid(t *testing.T) {
	ctx := context.Background()
	s, pool, k := newTracker(t)
	before := trackerDump(t, pool)
	for _, bad := range []string{"a\x00b", "\xff\xfe"} {
		calls := map[string]func() error{
			"List": func() error {
				_, err := s.List(ctx, tracker.Filter{Words: []string{bad}, Limit: 5})
				return err
			},
			"SeePerson": func() error {
				_, err := s.SeePerson(ctx, tracker.Person{Subject: bad, Role: tracker.Member})
				return err
			},
		}
		for name, write := range trackerWrites(s, k) {
			e := trackerEvent(k)
			e.Note = bad
			calls[name] = func() error { return write(ctx, e, nil) }
		}
		for name, call := range calls {
			err := call()
			if !errors.Is(err, tracker.ErrInvalid) || errors.Is(err, knowledge.ErrInvalid) {
				t.Errorf("%s with %q = %v; want tracker.ErrInvalid only", name, bad, err)
				continue
			}
			noTrackerSQL(t, name, err)
		}
		if _, err := s.Person(ctx, bad); !errors.Is(err, tracker.ErrNotFound) {
			t.Errorf("Person(%q) = %v; want ErrNotFound", bad, err)
		}
	}
	if after := trackerDump(t, pool); after != before {
		t.Errorf("a refused write left something behind:\n%s", after)
	}
}

// Every call behind a lock ends with ErrTimeout, and with the caller's own
// error when it is the caller who gave up; a write then has stored nothing.
func TestTrackerTimeoutsAndCancellation(t *testing.T) {
	ctx := context.Background()
	s, pool, k := newTracker(t, store.WithStatementTimeout(250*time.Millisecond))
	calls := map[string]func(context.Context) error{
		"Person":    func(ctx context.Context) error { _, err := s.Person(ctx, "bob"); return err },
		"People":    func(ctx context.Context) error { _, err := s.People(ctx); return err },
		"Counts":    func(ctx context.Context) error { _, err := s.Counts(ctx, []tracker.Filter{{}}); return err },
		"LastMoves": func(ctx context.Context) error { _, err := s.LastMoves(ctx, []int64{k.ID}); return err },
		"UnreadTickets": func(ctx context.Context) error {
			_, err := s.UnreadTickets(ctx, "bob", []int64{k.ID})
			return err
		},
		"ReadTicket": func(ctx context.Context) error { return s.ReadTicket(ctx, "bob", k.ID, 5, t0) },
		"SeePerson": func(ctx context.Context) error {
			_, err := s.SeePerson(ctx, tracker.Person{Subject: "x", Role: tracker.QA})
			return err
		},
		"SetPerson": func(ctx context.Context) error {
			_, err := s.SetPerson(ctx, tracker.PersonChange{Rev: 1, Subject: "bob", Role: tracker.QA}, tracker.Person{Rev: 1, Subject: "alice"})
			return err
		},
		"StatesInUse": func(ctx context.Context) error { _, err := s.StatesInUse(ctx); return err },
		"Ticket":      func(ctx context.Context) error { _, err := s.Ticket(ctx, k.ID); return err },
		"Load":        func(ctx context.Context) error { _, err := s.Load(ctx, k.ID); return err },
		"List":        func(ctx context.Context) error { _, err := s.List(ctx, tracker.Filter{Limit: 5}); return err },
		"Inbox": func(ctx context.Context) error {
			_, err := s.Inbox(ctx, tracker.Inbox{All: []tracker.StateRef{{Kind: tracker.Task, State: "todo"}}})
			return err
		},
		"File":        func(ctx context.Context) error { _, err := s.File(ctx, "f"); return err },
		"FileBytes":   func(ctx context.Context) error { _, err := s.FileBytes(ctx, "f"); return err },
		"Notices":     func(ctx context.Context) error { _, err := s.Notices(ctx, "bob", 5); return err },
		"Unread":      func(ctx context.Context) error { _, err := s.Unread(ctx, "bob"); return err },
		"ReadNotices": func(ctx context.Context) error { return s.ReadNotices(ctx, "bob", 0, 5, t0) },
	}
	for name, write := range trackerWrites(s, k) {
		calls[name] = func(ctx context.Context) error { return write(ctx, trackerEvent(k), nil) }
	}
	before := trackerDump(t, pool)
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx)
	// The events table too, so that a write is also stopped half way.
	if _, err := holder.Exec(ctx, `LOCK TABLE tracker_people, tracker_tickets, tracker_events, tracker_files, tracker_notices IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	expect := func(name string, call func(context.Context) error) {
		if err := call(ctx); !errors.Is(err, store.ErrTimeout) {
			t.Errorf("%s behind a lock = %v; want ErrTimeout", name, err)
		} else {
			noTrackerSQL(t, name, err)
		}
		short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		defer cancel()
		if err := call(short); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, store.ErrTimeout) {
			t.Errorf("%s past the caller's deadline = %v; want context.DeadlineExceeded only", name, err)
		}
	}
	atOnce := func(names []string) { // each waits for the timeout; a few connections stay free
		var wg sync.WaitGroup
		for i := range 10 {
			wg.Go(func() {
				for j := i; j < len(names); j += 10 {
					expect(names[j], calls[names[j]])
				}
			})
		}
		wg.Wait()
	}
	atOnce(slices.Collect(maps.Keys(calls)))
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// Half way: the ticket's row is written, its event has to wait.
	half, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer half.Rollback(ctx)
	if _, err := half.Exec(ctx, `LOCK TABLE tracker_events IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	atOnce(slices.Collect(maps.Keys(trackerWrites(s, k))))
	if err := half.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// At the very end: everything is written, but the ticket cannot be read
	// back. Whoever is told to try again must not find it stored.
	last, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer last.Rollback(ctx)
	if _, err := last.Exec(ctx, `LOCK TABLE tracker_files IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	atOnce([]string{"Create", "Update"})
	if err := last.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if after := trackerDump(t, pool); after != before {
		t.Errorf("a write that timed out left something behind:\n%s\nbefore:\n%s", after, before)
	}
}

// However many requests for tickets hang, documents are found as fast as ever:
// the module never holds more than half of the connections.
func TestTrackerLeavesConnectionsToTheDocuments(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const conns, hanging = 6, 20
	repo, pool := newRepoWith(t, func(c *pgxpool.Config) { c.MaxConns = conns })
	s, library := repo.Tracker(), knowledge.NewLibrary(repo)
	holder, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig) // not one of the pool's
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(context.Background())
	if _, err := holder.Exec(ctx, `BEGIN; LOCK TABLE tracker_people, tracker_tickets, tracker_events, tracker_files, tracker_notices IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range hanging {
		wg.Go(func() {
			for ctx.Err() == nil { // whoever is cut off comes back
				switch i % 4 {
				case 0:
					s.List(ctx, tracker.Filter{Limit: 5})
				case 1:
					s.Load(ctx, 1)
				case 2:
					s.Unread(ctx, "bob")
				case 3:
					s.ReadNotices(ctx, "bob", 0, 5, t0)
				}
			}
		})
	}
	for start := time.Now(); pool.Stat().AcquiredConns() < conns/2; time.Sleep(time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatalf("%d connections are in use: nothing hangs", pool.Stat().AcquiredConns())
		}
	}
	for range 50 {
		one, stop := context.WithTimeout(ctx, 2*time.Second)
		if _, err := library.Search(one, knowledge.Viewer{Groups: []string{"g"}}, knowledge.Query{Terms: "企劃", Limit: 5}); err != nil {
			t.Fatalf("a search while tickets hang: %v", err)
		}
		stop()
		if n := pool.Stat().AcquiredConns(); n > conns/2 {
			t.Fatalf("tickets hold %d of %d connections", n, conns)
		}
	}
	cancel()
	wg.Wait()
}

// With 20,000 tickets, a few years of a team, neither the lists nor home read
// the whole table. The times are logged (go test -v) but not judged: they
// depend on the machine.
func TestTrackerListsUseIndexes(t *testing.T) {
	ctx := context.Background()
	// One connection: what it has prepared is asked for below.
	repo, pool := newRepoWith(t, func(cfg *pgxpool.Config) { cfg.MaxConns = 1 })
	s := repo.Tracker()
	// 40 people (p3 and p4 gone), 95 % of the tickets closed, bodies of about
	// 1.5 KB that do not compress, an event and a notice a ticket.
	seeded := time.Now()
	seed, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer seed.Rollback(ctx)
	for _, sql := range []string{
		`SET LOCAL statement_timeout = 0`,
		`INSERT INTO tracker_people (subject, name, active, first_seen, last_seen)
			SELECT 'p' || i, 'p' || i, i NOT IN (3, 4), now(), now() FROM generate_series(0, 39) i`,
		`INSERT INTO tracker_tickets (kind, state, title, body, rank, milestone, reporter, assignee, reviewer, due, created, updated, closed)
			SELECT kind, state, 'synthetic ticket ' || i, 'word' || i % 997 || ' ' || substr(noise, 1 + i * 37 % 60000, 1500),
				CASE WHEN kind = 'bug' THEN (ARRAY['V','S','A','B','C'])[1 + i % 5] ELSE '' END, 'M' || i / 1000,
				'p' || i * 7 % 40, CASE WHEN state <> 'triage' THEN 'p' || i * 11 % 40 END, CASE WHEN state IN ('verify', 'review', 'done') THEN 'p' || i * 13 % 40 END,
				CASE WHEN i % 3 > 0 THEN date '2026-01-01' + i / 20 END, at, at, CASE WHEN state IN ('done') THEN at END
			FROM (SELECT i, timestamptz '2024-01-01' + i * interval '1 hour' AS at, kind,
					CASE WHEN i % 20 > 0 THEN 'done' WHEN kind = 'bug' THEN (ARRAY['triage','ready','fixing','verify'])[1 + i / 20 % 4]
						ELSE (ARRAY['todo','doing','review'])[1 + i / 20 % 3] END AS state
				FROM (SELECT i, (ARRAY['bug','bug','task','improvement'])[1 + i / 7 % 4] AS kind FROM generate_series(1, 20000) i) x) y,
				(SELECT string_agg(md5(j::text), ' ') AS noise FROM generate_series(1, 2000) j) z`,
		`INSERT INTO tracker_events (ticket, at, actor, kind, note)
			SELECT t.id, t.created, t.reporter, 'created', '' FROM tracker_tickets t ORDER BY t.id`,
		`INSERT INTO tracker_events (ticket, at, actor, kind, note)
			SELECT t.id, t.created, t.reporter, k, 'x' FROM tracker_tickets t, unnest(ARRAY['moved', 'moved', 'commented']) k ORDER BY t.id`,
		`INSERT INTO tracker_notices (person, event, reason, read)
			SELECT 'p' || id % 40, id, 'watch', CASE WHEN id < 19000 THEN now() END FROM tracker_events WHERE kind = 'created' ORDER BY id`,
		`ANALYZE tracker_people, tracker_tickets, tracker_events, tracker_notices`,
	} {
		if _, err := seed.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := seed.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Logf("20,000 tickets stored in %.1f s", time.Since(seeded).Seconds())

	ref := func(k tracker.Kind, states ...string) (list []tracker.StateRef) {
		for _, st := range states {
			list = append(list, tracker.StateRef{Kind: k, State: st})
		}
		return list
	}
	var open, triage, active, review []tracker.StateRef
	triage = ref(tracker.Bug, "triage")
	active, review = ref(tracker.Bug, "ready", "fixing"), ref(tracker.Bug, "verify")
	for _, k := range []tracker.Kind{tracker.Task, tracker.Improvement} {
		active, review = append(active, ref(k, "todo", "doing")...), append(review, ref(k, "review")...)
	}
	open = slices.Concat(triage, active, review)
	names := func(refs []tracker.StateRef) (list []string) {
		for _, r := range refs {
			list = append(list, r.String())
		}
		return list
	}
	var vacant []tracker.SeatRef
	for _, st := range active {
		vacant = append(vacant, tracker.SeatRef{StateRef: st, Seat: tracker.SeatAssignee})
	}
	for _, st := range review {
		vacant = append(vacant, tracker.SeatRef{StateRef: st, Seat: tracker.SeatReviewer})
	}

	timed := func(name string, call func() (int, error)) {
		// More than the five calls after which PostgreSQL may settle for a plan
		// that does not look at the arguments.
		var took []time.Duration
		var n int
		for range 11 {
			start := time.Now()
			var err error
			if n, err = call(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			took = append(took, time.Since(start))
		}
		slices.Sort(took)
		t.Logf("%-42s %4d rows, median %6.2f ms, slowest %6.2f ms", name, n, ms(took[5]), ms(took[10]))
		if n == 0 {
			t.Errorf("%s found nothing: it measures nothing", name)
		}
	}
	// check looks at the plan made for these arguments; that List and Inbox do
	// get it is checked after them.
	check := func(name, sql string, args []any) {
		rows, _ := pool.Query(ctx, `EXPLAIN (VERBOSE) `+sql, args...) // CollectRows returns its error
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		plan := strings.Join(lines, "\n")
		if regexp.MustCompile(`Seq Scan on \S*tracker_(tickets|events|notices)`).MatchString(plan) {
			t.Errorf("%s reads the whole table:\n%s", name, plan)
		}
		for _, line := range lines {
			if !strings.Contains(sql, "ILIKE") && strings.Contains(line, "Output:") &&
				regexp.MustCompile(`\b(body|steps|actual|expected|acceptance|raw)\b`).MatchString(line) {
				t.Errorf("%s reads long texts: %s", name, line)
			}
		}
	}

	// ILIKE has no index: every text is read until enough are found. Its time is
	// logged, its plan is not judged.
	const rareWord = "a rare word, every state"
	at := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		f    tracker.Filter
	}{
		{"open tickets, first page", tracker.Filter{States: open}},
		{"every state, a page in the middle", tracker.Filter{After: &tracker.Cursor{Updated: at, ID: 8784}}},
		{"closed ones, a page in the middle", tracker.Filter{States: ref(tracker.Bug, "done"), After: &tracker.Cursor{Updated: at, ID: 8784}}},
		{"one state", tracker.Filter{States: triage}},
		{"one assignee, open", tracker.Filter{States: open, Assignee: "p20"}},
		{"one reporter, every state", tracker.Filter{Reporter: "p7"}},
		{"rank V, open", tracker.Filter{States: open, Rank: "V"}},
		{"one milestone, every state", tracker.Filter{Milestone: "M3"}},
		{"a common word, every state", tracker.Filter{Words: []string{"synthetic"}}},
		{"a word in the text, open", tracker.Filter{Words: []string{"word60 "}, States: open}},
		{rareWord, tracker.Filter{Words: []string{"WORD500 "}}},
		{"late", tracker.Filter{States: open, Open: true, DueBefore: "2026-12-24"}},
		{"due soon", tracker.Filter{States: open, Open: true, DueFrom: "2026-12-24", DueBefore: "2026-12-28"}},
		{"what one person holds", tracker.Filter{States: open, Open: true, Holder: &tracker.Holder{Person: "p20", Reviewing: review}}},
		{"what nobody holds", tracker.Filter{States: open, Open: true, Holder: &tracker.Holder{Reviewing: review}}},
		{"by state, open", tracker.Filter{States: open, Order: &tracker.Order{By: tracker.SortState, Values: names(open)}}},
		{"by assignee, open, a page in the middle", tracker.Filter{States: open, Order: &tracker.Order{By: tracker.SortAssignee, Values: []string{"p1", "p10", "p11", "p20"}},
			After: &tracker.Cursor{Updated: at, ID: 8784, Value: "p11"}}},
		{"by due date, open", tracker.Filter{States: open, Order: &tracker.Order{By: tracker.SortDue, Desc: true}}},
		{"a number, open", tracker.Filter{Words: []string{"12345"}, Number: 12345, States: open}},
	} {
		c.f.Limit = 51
		sql, args, err := store.ListSQL(c.f)
		if err != nil {
			t.Fatal(err)
		}
		if c.name != rareWord {
			check("List: "+c.name, sql, args)
		}
		timed("List: "+c.name, func() (int, error) { list, err := s.List(ctx, c.f); return len(list), err })
	}
	for _, c := range []struct {
		name string
		q    tracker.Inbox
	}{
		{"a member", tracker.Inbox{Person: "p20", States: open}},
		{"QA", tracker.Inbox{Person: "p20", States: open, All: triage}},
		{"a manager", tracker.Inbox{Person: "p20", States: open, All: triage, Vacant: vacant}},
	} {
		sql, args, err := store.InboxSQL(c.q)
		if err != nil {
			t.Fatal(err)
		}
		check("Inbox: "+c.name, sql, args)
		timed("Inbox: "+c.name, func() (int, error) { list, err := s.Inbox(ctx, c.q); return len(list), err })
	}
	counted := []tracker.Filter{{States: open, Open: true}, {States: review}, {States: open, Open: true, DueBefore: "2026-12-24"}, {States: open, Open: true, Ranks: []string{"V", "S"}}}
	sql, args := store.CountsSQL(counted)
	check("Counts", sql, args)
	timed("Counts", func() (int, error) {
		n, err := s.Counts(ctx, counted)
		return slices.Min(append(n, 1<<30)), err
	})
	var home []int64 // as many tickets as Home holds
	for i := range int64(300) {
		home = append(home, 20000-i*40)
	}
	check("LastMoves", store.LastMovesSQL, []any{home})
	timed("LastMoves", func() (int, error) { list, err := s.LastMoves(ctx, home); return len(list), err })
	check("UnreadTickets", store.UnreadTicketsSQL, []any{"p0", home})
	timed("UnreadTickets", func() (int, error) { list, err := s.UnreadTickets(ctx, "p0", home); return len(list), err })
	var prepared int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_prepared_statements
		WHERE name <> '' AND (statement LIKE 'SELECT id, rev,%FROM tracker_tickets WHERE%' OR statement LIKE 'SELECT ARRAY%')`).Scan(&prepared); err != nil || prepared != 0 {
		t.Errorf("%d list statements are prepared (%v): their plan may stop looking at the arguments", prepared, err)
	}
	timed("Load", func() (int, error) { rec, err := s.Load(ctx, 12345); return len(rec.Events), err })
	timed("Notices", func() (int, error) { list, err := s.Notices(ctx, "p5", 50); return len(list), err })
	timed("Unread", func() (int, error) { return s.Unread(ctx, "p5") })
	timed("StatesInUse", func() (int, error) { list, err := s.StatesInUse(ctx); return len(list), err })
}

// The rules, over PostgreSQL: the same Service and the same independent model
// that internal/tracker runs in memory, only less of it.
func TestTrackerRules(t *testing.T) {
	trackertest.RunModel(t, func(t *testing.T, now func() time.Time) tracker.Service {
		t.Parallel()
		// Every world has a pool of its own and many run at a time.
		repo, _ := newRepoWith(t, func(c *pgxpool.Config) { c.MaxConns = 2 })
		svc, err := tracker.NewService(t.Context(), repo.Tracker(), tracker.DefaultFlow(), tracker.WithClock(now))
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}, trackertest.Size{Walks: 10, OneSeating: true})
}
