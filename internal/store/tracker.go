package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/knowledge"
	"guildhall/internal/tracker"
)

// TrackerStore keeps Team Tracker in PostgreSQL (the tables whose names start
// with tracker_). Like Repository it holds no rules.
//
// Concurrency: every write to a ticket first updates the ticket's own row and
// so waits for any other write to it. What follows in the transaction (count
// the files, add the event) sees everything written before, and the events of
// a ticket get their IDs in the order they are committed.
//
// It shares the pool with the documents, and takes at most half of the
// connections at any time: however many slow requests somebody sends here, the
// other half goes on answering searches.
type TrackerStore struct {
	pool  *pgxpool.Pool
	slots chan struct{} // holds one element for each connection in use here
}

var _ tracker.Repository = (*TrackerStore)(nil)

// Tracker returns a TrackerStore on the Repository's pool. Each one counts its
// own connections, so a program opens one.
func (r *Repository) Tracker() *TrackerStore {
	return &TrackerStore{pool: r.pool, slots: make(chan struct{}, max(1, r.pool.Config().MaxConns/2))}
}

// slot waits until this may use a connection. Whoever gets one calls done
// after giving the connection back.
func (s *TrackerStore) slot(ctx context.Context) (done func(), err error) {
	select {
	case s.slots <- struct{}{}:
		return func() { <-s.slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// trackerFail is fail for this module: a missing row is tracker.ErrNotFound,
// the module's own errors stay as they are, and text the database cannot hold
// is tracker.ErrInvalid.
func trackerFail(ctx context.Context, op string, err error) error {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return tracker.ErrNotFound
	case errors.Is(err, tracker.ErrNotFound), errors.Is(err, tracker.ErrConflict), errors.Is(err, tracker.ErrForbidden),
		errors.Is(err, tracker.ErrTooManyFiles), errors.Is(err, tracker.ErrTooManyLinks):
		return err
	}
	err = fail(ctx, "tracker: "+op, err)
	var c *classified
	if errors.As(err, &c) && c.kind == knowledge.ErrInvalid {
		c.kind = tracker.ErrInvalid
	}
	return err
}

// storable reports whether PostgreSQL can hold s as text. Nothing is stored
// under a name it cannot hold, so looking for one is ErrNotFound.
func storable(s string) bool { return utf8.ValidString(s) && !strings.Contains(s, "\x00") }

// inTx runs f in a transaction that is committed only if f succeeds.
func (s *TrackerStore) inTx(ctx context.Context, op string, opts pgx.TxOptions, f func(pgx.Tx) error) error {
	done, err := s.slot(ctx)
	if err != nil {
		return trackerFail(ctx, op, err)
	}
	defer done()
	tx, err := s.pool.BeginTx(ctx, opts)
	if err != nil {
		return trackerFail(ctx, op, err)
	}
	defer tx.Rollback(ctx)
	if err := f(tx); err != nil {
		return trackerFail(ctx, op, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return trackerFail(ctx, op, err)
	}
	return nil
}

func orNull(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// People

const personColumns = `subject, rev, name, display_name, role, active, first_seen, last_seen`

func scanPerson(row pgx.CollectableRow) (p tracker.Person, err error) {
	err = row.Scan(&p.Subject, &p.Rev, &p.Account, &p.DisplayName, &p.Role, &p.Active, &p.FirstSeen, &p.LastSeen)
	p.FirstSeen, p.LastSeen = p.FirstSeen.UTC(), p.LastSeen.UTC()
	return p, err
}

// one runs a query that returns a row at most; none is tracker.ErrNotFound.
func one[T any](ctx context.Context, s *TrackerStore, op string, scan pgx.RowToFunc[T], sql string, args ...any) (T, error) {
	var zero T
	done, err := s.slot(ctx)
	if err != nil {
		return zero, trackerFail(ctx, op, err)
	}
	defer done()
	rows, _ := s.pool.Query(ctx, sql, args...) // CollectOneRow returns its error
	v, err := pgx.CollectOneRow(rows, scan)
	if err != nil {
		return zero, trackerFail(ctx, op, err)
	}
	return v, nil
}

// all runs a query and returns every row.
func all[T any](ctx context.Context, s *TrackerStore, op string, scan pgx.RowToFunc[T], sql string, args ...any) ([]T, error) {
	done, err := s.slot(ctx)
	if err != nil {
		return nil, trackerFail(ctx, op, err)
	}
	defer done()
	rows, _ := s.pool.Query(ctx, sql, args...) // CollectRows returns its error
	list, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return nil, trackerFail(ctx, op, err)
	}
	return list, nil
}

// Person implements tracker.Repository.
func (s *TrackerStore) Person(ctx context.Context, subject string) (tracker.Person, error) {
	if !storable(subject) {
		return tracker.Person{}, tracker.ErrNotFound
	}
	return one(ctx, s, "read person", scanPerson, `SELECT `+personColumns+` FROM tracker_people WHERE subject = $1`, subject)
}

// People implements tracker.Repository.
func (s *TrackerStore) People(ctx context.Context) ([]tracker.Person, error) {
	return all(ctx, s, "list people", scanPerson, `SELECT `+personColumns+` FROM tracker_people ORDER BY subject COLLATE "C"`)
}

// SeePerson implements tracker.Repository.
func (s *TrackerStore) SeePerson(ctx context.Context, p tracker.Person) (tracker.Person, error) {
	return one(ctx, s, "record visit", scanPerson, `INSERT INTO tracker_people (`+personColumns+`)
		VALUES ($1, 1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (subject) DO UPDATE SET name = EXCLUDED.name, last_seen = EXCLUDED.last_seen
		RETURNING `+personColumns, p.Subject, p.Account, p.DisplayName, p.Role, p.Active, p.FirstSeen, p.LastSeen)
}

// SetPerson implements tracker.Repository. Both rows are locked before they
// are looked at, in the same order by everybody: of two people who change each
// other at once, the second one sees what the first one did.
func (s *TrackerStore) SetPerson(ctx context.Context, c tracker.PersonChange, by tracker.Person) (p tracker.Person, err error) {
	if !storable(c.Subject) || !storable(by.Subject) {
		return p, tracker.ErrNotFound
	}
	err = s.inTx(ctx, "change person", pgx.TxOptions{}, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `SELECT `+personColumns+` FROM tracker_people WHERE subject = ANY($1)
			ORDER BY subject COLLATE "C" FOR NO KEY UPDATE`, []string{c.Subject, by.Subject})
		both, err := pgx.CollectRows(rows, scanPerson) // returns the error of Query, too
		if err != nil {
			return err
		}
		revs := map[string]int64{}
		for _, p := range both {
			revs[p.Subject] = p.Rev
		}
		if revs[c.Subject] == 0 || revs[by.Subject] == 0 {
			return tracker.ErrNotFound
		}
		if revs[c.Subject] != c.Rev || revs[by.Subject] != by.Rev {
			return tracker.ErrConflict
		}
		rows, _ = tx.Query(ctx, `UPDATE tracker_people SET rev = rev + 1, role = $2, display_name = $3, active = $4
			WHERE subject = $1 RETURNING `+personColumns, c.Subject, c.Role, c.DisplayName, c.Active)
		p, err = pgx.CollectOneRow(rows, scanPerson)
		return err
	})
	if err != nil {
		return tracker.Person{}, err
	}
	return p, nil
}

// Reading tickets

// The columns scanTicket reads, with the long texts and without.
const (
	ticketStart  = `id, rev, kind, state, title, `
	ticketLong   = `body, steps, actual, expected, acceptance`
	ticketNoLong = `'', '', '', '', ''`
	ticketEnd    = `, rank, priority, project, milestone, found_version, fixed_version, coalesce(to_char(due, 'YYYY-MM-DD'), ''),
		coalesce(assignee, ''), coalesce(reviewer, ''), reporter, source, source_ref, created, updated, closed`
	ticketColumns = ticketStart + ticketLong + ticketEnd
	ticketBrief   = ticketStart + ticketNoLong + ticketEnd
)

func scanTicket(row pgx.CollectableRow) (t tracker.Ticket, err error) {
	var closed *time.Time
	err = row.Scan(&t.ID, &t.Rev, &t.Kind, &t.State, &t.Title, &t.Body, &t.Steps, &t.Actual, &t.Expected, &t.Acceptance,
		&t.Rank, &t.Priority, &t.Project, &t.Milestone, &t.FoundVersion, &t.FixedVersion, &t.Due,
		&t.Assignee, &t.Reviewer, &t.Reporter, &t.Source, &t.SourceRef, &t.Created, &t.Updated, &closed)
	t.Created, t.Updated, t.Closed = t.Created.UTC(), t.Updated.UTC(), utc(closed)
	return t, err
}

// newer_kind and mentioned: see migration 0012.
const (
	// All of them have a value also without an event, as a notice about a daily report is.
	eventColumns = `coalesce(e.id, 0), coalesce(e.ticket, 0), coalesce(e.at, 'epoch'), coalesce(e.actor, ''), coalesce(nullif(e.newer_kind, ''), e.kind, ''),
		coalesce(e.action, ''), coalesce(e.from_state, ''), coalesce(e.to_state, ''), coalesce(e.note, ''), coalesce(e.changes, '{}'),
		coalesce(e.mentions, '[]'), coalesce(e.link, 0)`
	noticeReason = `CASE WHEN n.mentioned THEN 'mention' ELSE n.reason END`
)

// eventInto is where to scan eventColumns; done finishes the event after it.
func eventInto(e *tracker.Event) (into []any, done func()) {
	return []any{&e.ID, &e.Ticket, &e.At, &e.Actor, &e.Kind, &e.Action, &e.From, &e.To, &e.Note, &e.Changes, &e.Mentions, &e.Link}, func() {
		e.At = e.At.UTC()
		if len(e.Changes) == 0 {
			e.Changes = nil
		}
		if len(e.Mentions) == 0 {
			e.Mentions = nil
		}
	}
}

const fileColumns = `id, ticket, name, type, size, added_by, added, removed`

func scanFile(row pgx.CollectableRow) (f tracker.File, err error) {
	var removed *time.Time
	err = row.Scan(&f.ID, &f.Ticket, &f.Name, &f.Type, &f.Size, &f.AddedBy, &f.Added, &removed)
	f.Added, f.Removed = f.Added.UTC(), utc(removed)
	return f, err
}

// StatesInUse implements tracker.Repository.
func (s *TrackerStore) StatesInUse(ctx context.Context) ([]tracker.StateUse, error) {
	return all(ctx, s, "list states", func(row pgx.CollectableRow) (u tracker.StateUse, err error) {
		err = row.Scan(&u.Kind, &u.State, &u.Closed)
		return u, err
	}, `SELECT DISTINCT kind, state, closed IS NOT NULL FROM tracker_tickets`)
}

// Ticket implements tracker.Repository.
func (s *TrackerStore) Ticket(ctx context.Context, id int64) (tracker.Ticket, error) {
	return one(ctx, s, "read ticket", scanTicket, `SELECT `+ticketColumns+` FROM tracker_tickets WHERE id = $1`, id)
}

// Load implements tracker.Repository. Its statements see one snapshot.
func (s *TrackerStore) Load(ctx context.Context, id int64) (tracker.Record, error) {
	return s.record(ctx, "load ticket", pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(pgx.Tx) (int64, error) { return id, nil })
}

// record runs f in a transaction and reads, still in it, the ticket whose ID f
// returns. If that cannot be read, what f did is undone as well: an error
// always means that nothing was stored.
func (s *TrackerStore) record(ctx context.Context, op string, opts pgx.TxOptions, f func(pgx.Tx) (int64, error)) (tracker.Record, error) {
	var rec tracker.Record
	err := s.inTx(ctx, op, opts, func(tx pgx.Tx) error {
		id, err := f(tx)
		if err != nil {
			return err
		}
		b := &pgx.Batch{}
		b.Queue(`SELECT `+ticketColumns+` FROM tracker_tickets WHERE id = $1`, id).Query(func(rows pgx.Rows) (err error) {
			rec.Ticket, err = pgx.CollectOneRow(rows, scanTicket)
			return err
		})
		b.Queue(`SELECT `+eventColumns+` FROM tracker_events e WHERE e.ticket = $1 ORDER BY e.id`, id).Query(func(rows pgx.Rows) (err error) {
			rec.Events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (e tracker.Event, err error) {
				into, done := eventInto(&e)
				err = row.Scan(into...)
				done()
				return e, err
			})
			return err
		})
		b.Queue(`SELECT `+fileColumns+` FROM tracker_files WHERE ticket = $1 AND removed IS NULL
			ORDER BY added, id COLLATE "C"`, id).Query(func(rows pgx.Rows) (err error) {
			rec.Files, err = pgx.CollectRows(rows, scanFile)
			return err
		})
		b.Queue(linksOf, id).Query(func(rows pgx.Rows) (err error) {
			rec.Links, err = pgx.CollectRows(rows, scanTicket)
			return err
		})
		return tx.SendBatch(ctx, b).Close()
	})
	if err != nil {
		return tracker.Record{}, err
	}
	return rec, nil
}

// trackerArgs collects the arguments of a statement put together in pieces.
type trackerArgs []any

// add returns the placeholder for v.
func (a *trackerArgs) add(v any) string {
	*a = append(*a, v)
	return "$" + strconv.Itoa(len(*a))
}

// states is the condition that a ticket is in one of refs. It is one
// comparison per kind, which the indexes ending in state can answer.
func (a *trackerArgs) states(refs []tracker.StateRef) string {
	var or []string
	for _, k := range tracker.Kinds() {
		var keys []string
		for _, r := range refs {
			if r.Kind == k {
				keys = append(keys, r.State)
			}
		}
		if keys != nil {
			or = append(or, fmt.Sprintf(`kind = %s AND state = ANY(%s)`, a.add(k), a.add(keys)))
		}
	}
	if or == nil {
		return `false`
	}
	return `(` + strings.Join(or, ` OR `) + `)`
}

// planned has PostgreSQL plan the statement for these arguments every time. As
// a named statement it could settle for one plan for all arguments, and for a
// manager's inbox that plan reads the whole table.
func planned(args []any) []any { return append([]any{pgx.QueryExecModeCacheDescribe}, args...) }

// likeLiteral escapes what LIKE gives a meaning.
var likeLiteral = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// List implements tracker.Repository.
func (s *TrackerStore) List(ctx context.Context, f tracker.Filter) ([]tracker.Ticket, error) {
	if f.Limit <= 0 {
		return nil, nil
	}
	sql, args, err := listSQL(f)
	if err != nil {
		return nil, err
	}
	return all(ctx, s, "list tickets", scanTicket, sql, planned(args)...)
}

// matches is the condition that a ticket is one of f, After aside.
func (a *trackerArgs) matches(f tracker.Filter) string {
	var found []string // what Number is an exception to
	for _, w := range f.Words {
		// COLLATE "C": only ASCII letters match in either case, whatever the
		// locale of the database.
		p := a.add(`%` + likeLiteral.Replace(w) + `%`)
		found = append(found, fmt.Sprintf(`(title COLLATE "C" ILIKE %s OR body COLLATE "C" ILIKE %[1]s)`, p))
	}
	if f.States != nil {
		found = append(found, a.states(f.States))
	}
	where := []string{`true`}
	if len(found) > 0 {
		cond := strings.Join(found, ` AND `)
		if f.Number != 0 {
			cond = fmt.Sprintf(`(%s OR id = %s)`, cond, a.add(f.Number))
		}
		where = append(where, cond)
	}
	for _, eq := range []struct{ column, value string }{
		{"kind", string(f.Kind)}, {"rank", f.Rank}, {"assignee", f.Assignee}, {"reporter", f.Reporter}, {"milestone", f.Milestone},
	} {
		if eq.value != "" {
			where = append(where, eq.column+` = `+a.add(eq.value))
		}
	}
	if f.Open {
		where = append(where, `closed IS NULL`)
	}
	if f.Holder != nil {
		where = append(where, fmt.Sprintf(`coalesce(CASE WHEN %s THEN reviewer ELSE assignee END, '') = %s`, a.states(f.Holder.Reviewing), a.add(f.Holder.Person)))
	}
	if f.DueFrom != "" {
		where = append(where, `due >= `+a.add(f.DueFrom)+`::text::date`)
	}
	if f.DueBefore != "" {
		where = append(where, `due < `+a.add(f.DueBefore)+`::text::date`)
	}
	if f.Ranks != nil {
		where = append(where, `rank = ANY(`+a.add(f.Ranks)+`)`)
	}
	return strings.Join(where, ` AND `)
}

func listSQL(f tracker.Filter) (string, []any, error) {
	var a trackerArgs
	where, order := a.matches(f), ``
	var place, at string
	if f.Order != nil {
		var err error
		if place, at, err = a.place(*f.Order, f.After); err != nil {
			return "", nil, err
		}
		order = place + `, `
	}
	if f.After != nil {
		after := fmt.Sprintf(`(updated, id) < (%s, %s)`, a.add(f.After.Updated), a.add(f.After.ID))
		if f.Order != nil {
			after = fmt.Sprintf(`(%s > %s OR %[1]s = %[2]s AND %s)`, place, at, after)
		}
		where += ` AND ` + after
	}
	return `SELECT ` + ticketBrief + ` FROM tracker_tickets WHERE ` + where +
		` ORDER BY ` + order + `updated DESC, id DESC LIMIT ` + a.add(f.Limit), a, nil
}

// Inbox implements tracker.Repository.
func (s *TrackerStore) Inbox(ctx context.Context, q tracker.Inbox) ([]tracker.Ticket, error) {
	sql, args, err := inboxSQL(q)
	if err != nil || sql == "" {
		return nil, err
	}
	return all(ctx, s, "read inbox", scanTicket, sql, planned(args)...)
}

// inboxSQL returns no statement when q can hold nothing. Every alternative
// names its states, so that each is a lookup in an index.
func inboxSQL(q tracker.Inbox) (string, []any, error) {
	var a trackerArgs
	var or []string
	if q.Person != "" && len(q.States) > 0 {
		person, states := a.add(q.Person), a.states(q.States)
		for _, seat := range []string{"reporter", "assignee", "reviewer"} {
			or = append(or, fmt.Sprintf(`%s = %s AND %s`, seat, person, states))
		}
	}
	if len(q.All) > 0 {
		or = append(or, a.states(q.All))
	}
	vacant := map[tracker.Seat][]tracker.StateRef{}
	for _, v := range q.Vacant {
		vacant[v.Seat] = append(vacant[v.Seat], v.StateRef)
	}
	for _, seat := range tracker.Seats() {
		if vacant[seat] == nil {
			continue
		}
		if seat != tracker.SeatReporter && seat != tracker.SeatAssignee && seat != tracker.SeatReviewer {
			return "", nil, fmt.Errorf("store: tracker: read inbox: %q is not a seat of a ticket", seat)
		}
		or = append(or, fmt.Sprintf(`%s AND (%s IS NULL OR %[2]s IN (SELECT subject FROM tracker_people WHERE NOT active))`,
			a.states(vacant[seat]), seat))
	}
	if or == nil {
		return "", nil, nil
	}
	return `SELECT ` + ticketBrief + ` FROM tracker_tickets WHERE ` + strings.Join(or, ` OR `), a, nil
}

// Writing tickets

// tell adds e to the ticket's history and notifies to. It returns the event's
// ID.
func tell(ctx context.Context, tx pgx.Tx, ticket int64, e tracker.Event, to []tracker.Recipient) (id int64, err error) {
	changes := []byte(`{}`)
	if len(e.Changes) > 0 {
		if changes, err = json.Marshal(e.Changes); err != nil {
			return 0, err
		}
	}
	mentions := []byte(`[]`)
	if len(e.Mentions) > 0 {
		if mentions, err = json.Marshal(e.Mentions); err != nil {
			return 0, err
		}
	}
	kind, newer := e.Kind, tracker.EventKind("")
	if kind == tracker.Linked || kind == tracker.Unlinked {
		kind, newer = tracker.Edited, kind
	}
	people, reasons, mentioned := make([]string, len(to)), make([]string, len(to)), make([]bool, len(to))
	for i, r := range to {
		if mentioned[i] = r.Reason == tracker.ReasonMention; mentioned[i] {
			r.Reason = tracker.ReasonWatch
			if e.Kind == tracker.Commented {
				r.Reason = tracker.ReasonComment
			}
		}
		people[i], reasons[i] = r.Person, string(r.Reason)
	}
	err = tx.QueryRow(ctx, `WITH e AS (
			INSERT INTO tracker_events (ticket, at, actor, kind, action, from_state, to_state, note, changes, newer_kind, mentions, link)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, nullif($12::bigint, 0)) RETURNING id
		), n AS (
			INSERT INTO tracker_notices (person, event, reason, mentioned)
			SELECT r.person, e.id, r.reason, r.mentioned FROM e, unnest($13::text[], $14::text[], $15::bool[]) AS r (person, reason, mentioned)
		)
		SELECT id FROM e`,
		ticket, e.At, e.Actor, kind, e.Action, e.From, e.To, e.Note, changes, newer, mentions, e.Link, people, reasons, mentioned).Scan(&id)
	return id, err
}

// touch moves the ticket's Updated up to at, never back, and locks its row.
// Then nobody can close or reopen the ticket until the transaction ends, so
// what it says about that stays true.
func touch(ctx context.Context, tx pgx.Tx, ticket int64, at time.Time) (closed bool, err error) {
	err = tx.QueryRow(ctx, `UPDATE tracker_tickets SET updated = greatest(updated, $2) WHERE id = $1 RETURNING closed IS NOT NULL`, ticket, at).Scan(&closed)
	return closed, err
}

// touchOpen is touch for what a closed ticket does not take.
func touchOpen(ctx context.Context, tx pgx.Tx, ticket int64, at time.Time) error {
	closed, err := touch(ctx, tx, ticket, at)
	if err == nil && closed {
		return tracker.ErrForbidden
	}
	return err
}

// Create implements tracker.Repository. Of several with the same key at once
// one inserts the row; the others wait for it and then find it.
func (s *TrackerStore) Create(ctx context.Context, t tracker.Ticket, key string, e tracker.Event, to []tracker.Recipient) (tracker.Record, error) {
	return s.record(ctx, "open ticket", pgx.TxOptions{}, func(tx pgx.Tx) (id int64, err error) {
		err = tx.QueryRow(ctx, `INSERT INTO tracker_tickets (rev, kind, state, title, body, steps, actual, expected, acceptance,
				rank, priority, project, milestone, found_version, fixed_version, due, assignee, reviewer,
				reporter, source, source_ref, created, updated, closed, open_key)
			VALUES (1, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, nullif($15, '')::date, nullif($16, ''), nullif($17, ''),
				$18, $19, $20, $21, $22, $23, $24)
			ON CONFLICT (reporter, open_key) WHERE open_key <> '' DO NOTHING RETURNING id`,
			t.Kind, t.State, t.Title, t.Body, t.Steps, t.Actual, t.Expected, t.Acceptance,
			t.Rank, t.Priority, t.Project, t.Milestone, t.FoundVersion, t.FixedVersion, t.Due, t.Assignee, t.Reviewer,
			t.Reporter, t.Source, t.SourceRef, t.Created, t.Updated, orNull(t.Closed), key).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM tracker_tickets WHERE reporter = $1 AND open_key = $2 AND open_key <> ''`, t.Reporter, key).Scan(&id)
			return id, err
		}
		if err == nil {
			_, err = tell(ctx, tx, id, e, to)
		}
		return id, err
	})
}

// Update implements tracker.Repository. Of several writers holding the same
// Rev one updates the row; the others wait for it, look at the condition
// again and match nothing.
func (s *TrackerStore) Update(ctx context.Context, t tracker.Ticket, e tracker.Event, to []tracker.Recipient) (tracker.Record, error) {
	return s.record(ctx, "change ticket", pgx.TxOptions{}, func(tx pgx.Tx) (int64, error) {
		tag, err := tx.Exec(ctx, `UPDATE tracker_tickets SET rev = rev + 1, state = $3, title = $4, body = $5, steps = $6, actual = $7,
				expected = $8, acceptance = $9, rank = $10, priority = $11, project = $12, milestone = $13, found_version = $14,
				fixed_version = $15, due = nullif($16, '')::date, assignee = nullif($17, ''), reviewer = nullif($18, ''),
				updated = greatest(updated, $19), closed = $20
			WHERE id = $1 AND rev = $2`,
			t.ID, t.Rev, t.State, t.Title, t.Body, t.Steps, t.Actual, t.Expected, t.Acceptance, t.Rank, t.Priority, t.Project,
			t.Milestone, t.FoundVersion, t.FixedVersion, t.Due, t.Assignee, t.Reviewer, t.Updated, orNull(t.Closed))
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 0 {
			// Only to name the reason: tickets are never deleted.
			var there bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tracker_tickets WHERE id = $1)`, t.ID).Scan(&there); err != nil {
				return 0, err
			}
			if !there {
				return 0, tracker.ErrNotFound
			}
			return 0, tracker.ErrConflict
		}
		_, err = tell(ctx, tx, t.ID, e, to)
		return t.ID, err
	})
}

// Comment implements tracker.Repository.
func (s *TrackerStore) Comment(ctx context.Context, e tracker.Event, to []tracker.Recipient) (tracker.Event, error) {
	err := s.inTx(ctx, "comment", pgx.TxOptions{}, func(tx pgx.Tx) (err error) {
		if _, err = touch(ctx, tx, e.Ticket, e.At); err == nil {
			e.ID, err = tell(ctx, tx, e.Ticket, e, to)
		}
		return err
	})
	if err != nil {
		return tracker.Event{}, err
	}
	return e, nil
}

// Files

// AddFile implements tracker.Repository. The ticket's row is locked before
// the files are counted, so nobody else can add one or close the ticket in
// between.
func (s *TrackerStore) AddFile(ctx context.Context, f tracker.File, raw []byte, max int, e tracker.Event) error {
	return s.inTx(ctx, "add file", pgx.TxOptions{}, func(tx pgx.Tx) error {
		if err := touchOpen(ctx, tx, f.Ticket, e.At); err != nil {
			return err
		}
		var there int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tracker_files WHERE ticket = $1 AND removed IS NULL`, f.Ticket).Scan(&there); err != nil {
			return err
		}
		if there >= max {
			return tracker.ErrTooManyFiles
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tracker_files (id, ticket, name, type, size, raw, added_by, added, removed)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			f.ID, f.Ticket, f.Name, f.Type, f.Size, raw, f.AddedBy, f.Added, orNull(f.Removed)); err != nil {
			return err
		}
		_, err := tell(ctx, tx, f.Ticket, e, nil)
		return err
	})
}

// RemoveFile implements tracker.Repository.
func (s *TrackerStore) RemoveFile(ctx context.Context, id string, e tracker.Event) error {
	if !storable(id) {
		return tracker.ErrNotFound
	}
	return s.inTx(ctx, "remove file", pgx.TxOptions{}, func(tx pgx.Tx) error {
		var ticket int64
		if err := tx.QueryRow(ctx, `SELECT ticket FROM tracker_files WHERE id = $1 AND removed IS NULL`, id).Scan(&ticket); err != nil {
			return err
		}
		if err := touchOpen(ctx, tx, ticket, e.At); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE tracker_files SET removed = $2 WHERE id = $1 AND removed IS NULL`, id, e.At)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return tracker.ErrNotFound
		}
		_, err = tell(ctx, tx, ticket, e, nil)
		return err
	})
}

// File implements tracker.Repository.
func (s *TrackerStore) File(ctx context.Context, id string) (tracker.File, error) {
	if !storable(id) {
		return tracker.File{}, tracker.ErrNotFound
	}
	return one(ctx, s, "read file", scanFile, `SELECT `+fileColumns+` FROM tracker_files WHERE id = $1`, id)
}

// FileBytes implements tracker.Repository.
func (s *TrackerStore) FileBytes(ctx context.Context, id string) ([]byte, error) {
	if !storable(id) {
		return nil, tracker.ErrNotFound
	}
	return one(ctx, s, "read file bytes", pgx.RowTo[[]byte], `SELECT raw FROM tracker_files WHERE id = $1`, id)
}

// Notices

// Notices implements tracker.Repository.
func (s *TrackerStore) Notices(ctx context.Context, person string, limit int) ([]tracker.StoredNotice, error) {
	return all(ctx, s, "list notices", func(row pgx.CollectableRow) (n tracker.StoredNotice, err error) {
		var about struct {
			author, day *string
			at          *time.Time
		}
		into, done := eventInto(&n.Event)
		err = row.Scan(append([]any{&n.ID, &n.Reason, &n.Read, &n.Kind, &n.Title, &about.author, &about.day, &about.at}, into...)...)
		if about.author != nil {
			n.Event, n.Daily = tracker.Event{}, &tracker.DailyNotice{Author: *about.author, Day: *about.day, At: about.at.UTC()}
			return n, err
		}
		done()
		return n, err
	}, `SELECT n.id, `+noticeReason+`, n.read IS NOT NULL, coalesce(t.kind, ''), coalesce(t.title, ''), d.person, to_char(d.day, 'YYYY-MM-DD'), n.at, `+eventColumns+`
		FROM (SELECT * FROM tracker_notices WHERE person = $1 ORDER BY id DESC LIMIT $2) n
		LEFT JOIN tracker_events e ON e.id = n.event LEFT JOIN tracker_tickets t ON t.id = e.ticket
		LEFT JOIN tracker_dailies d ON d.id = n.daily
		ORDER BY n.id DESC`, person, max(limit, 0))
}

// Unread implements tracker.Repository.
func (s *TrackerStore) Unread(ctx context.Context, person string) (int, error) {
	return one(ctx, s, "count notices", pgx.RowTo[int], `SELECT count(*) FROM tracker_notices WHERE person = $1 AND read IS NULL`, person)
}

// ReadNotices implements tracker.Repository.
func (s *TrackerStore) ReadNotices(ctx context.Context, person string, from, upTo int64, at time.Time) error {
	return s.inTx(ctx, "mark notices", pgx.TxOptions{}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE tracker_notices SET read = $4
			WHERE person = $1 AND id BETWEEN $2 AND $3 AND read IS NULL`, person, from, upTo, at)
		return err
	})
}
