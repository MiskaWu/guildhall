package store_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"guildhall/internal/store"
	"guildhall/internal/tracker"
)

// Rule 24, for the write that is about two tickets: when either event cannot
// be stored, neither is the link nor anything about the other ticket.
func TestTrackerLinksAreWholeOrNotAtAll(t *testing.T) {
	ctx := context.Background()
	s, pool, k := newTracker(t)
	made, err := s.Create(ctx, tracker.Ticket{Kind: tracker.Task, State: "todo", Reporter: "bob", Created: t0, Updated: t0}, "",
		tracker.Event{At: t0, Actor: "bob", Kind: tracker.Created, To: "todo"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	event := func(kind tracker.EventKind, of, other int64) tracker.Event {
		e := trackerEvent(k)
		e.Ticket, e.Kind, e.Link = of, kind, other
		return e
	}
	a, b := k.ID, made.Ticket.ID
	for _, op := range []struct {
		kind tracker.EventKind
		call func(e, back tracker.Event) (tracker.Record, error)
	}{
		{tracker.Linked, func(e, back tracker.Event) (tracker.Record, error) { return s.Link(ctx, e, back, 9) }},
		{tracker.Unlinked, func(e, back tracker.Event) (tracker.Record, error) { return s.Unlink(ctx, e, back) }},
	} {
		before := trackerDump(t, pool)
		for what, spoil := range map[string]func(*tracker.Event){
			"an event by nobody known":    func(e *tracker.Event) { e.Actor = "nobody" },
			"a note that cannot be kept":  func(e *tracker.Event) { e.Note = "a\x00b" },
			"an event of an unknown kind": func(e *tracker.Event) { e.Kind = "whim" },
		} {
			for side := range 2 {
				pair := [2]tracker.Event{event(op.kind, a, b), event(op.kind, b, a)}
				spoil(&pair[side])
				if _, err := op.call(pair[0], pair[1]); err == nil {
					t.Errorf("%s with %s on side %d succeeded", op.kind, what, side)
				}
				if after := trackerDump(t, pool); after != before {
					t.Fatalf("%s with %s on side %d left something behind:\n%s\nbefore:\n%s", op.kind, what, side, after, before)
				}
			}
		}
		if _, err := op.call(event(op.kind, a, b), event(op.kind, b, a)); err != nil {
			t.Fatalf("%s: %v", op.kind, err)
		}
	}
}

// Going back from the build that brought mentions and links (0012) to the one
// before it: that build starts, says so once, finds nothing of a kind it does
// not know, and writes as it always did; the way forward reads both.
func TestBuildBeforeMentionsOnItsDatabase(t *testing.T) {
	ctx := context.Background()
	s, pool, k := newTracker(t)
	other, err := s.Create(ctx, tracker.Ticket{Kind: tracker.Task, State: "todo", Values: tracker.Values{Title: "the other"}, Reporter: "bob", Created: t0, Updated: t0}, "",
		tracker.Event{At: t0, Actor: "bob", Kind: tracker.Created, To: "todo"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	link, back := trackerEvent(k), trackerEvent(k)
	link.Kind, link.Link, link.Note = tracker.Linked, other.Ticket.ID, "the other"
	back.Kind, back.Ticket, back.Link, back.Note = tracker.Linked, other.Ticket.ID, k.ID, k.Title
	if _, err := s.Link(ctx, link, back, 9); err != nil {
		t.Fatal(err)
	}
	comment := trackerEvent(k)
	comment.Note, comment.Mentions = "@alice", []tracker.Mention{{At: 0, Len: 6, Person: "alice"}}
	told := []tracker.Recipient{{Person: "alice", Reason: tracker.ReasonMention}}
	if _, err := s.Comment(ctx, comment, told); err != nil {
		t.Fatal(err)
	}
	move := comment
	move.Kind, move.From, move.To = tracker.Moved, "todo", "doing"
	if _, err := s.Update(ctx, k, move, told); err != nil {
		t.Fatal(err)
	}

	var w warnings
	if err := store.MigrateFS(ctx, pool, files(t, 11, nil), w.add); err != nil {
		t.Fatalf("the build before 0012: %v", err)
	}
	if len(w) == 0 || !strings.Contains(w[0], "0012_tracker_mentions_links") {
		t.Fatalf("warnings = %q; want 0012_tracker_mentions_links first", w)
	}
	// What that build selects: only kinds and reasons it has a text for.
	texts := func(sql string) (out []string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := texts(`SELECT array_agg(kind ORDER BY id) FROM tracker_events WHERE ticket = 1`); !slices.Equal(got, []string{"created", "file_added", "edited", "commented", "moved"}) {
		t.Errorf("the kinds it reads: %q", got)
	}
	if got := texts(`SELECT array_agg(reason ORDER BY id) FROM tracker_notices`); !slices.Equal(got, []string{"comment", "watch"}) {
		t.Errorf("the reasons it reads: %q", got)
	}
	// Its own statement, word for word.
	if _, err := pool.Exec(ctx, `WITH e AS (
			INSERT INTO tracker_events (ticket, at, actor, kind, action, from_state, to_state, note, changes)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id
		), n AS (
			INSERT INTO tracker_notices (person, event, reason)
			SELECT r.person, e.id, r.reason FROM e, unnest($10::text[], $11::text[]) AS r (person, reason)
		)
		SELECT id FROM e`,
		k.ID, t0, "bob", "commented", "", "", "", "@alice", []byte(`{}`), []string{"alice"}, []string{"comment"}); err != nil {
		t.Fatalf("the build before 0012 cannot write: %v", err)
	}

	rec, err := s.Load(ctx, k.ID)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []tracker.EventKind
	for _, e := range rec.Events {
		kinds = append(kinds, e.Kind)
	}
	if !slices.Equal(kinds, []tracker.EventKind{tracker.Created, tracker.FileAdded, tracker.Linked, tracker.Commented, tracker.Moved, tracker.Commented}) {
		t.Errorf("the kinds this build reads: %q", kinds)
	}
	if n := len(rec.Events); len(rec.Events[n-1].Mentions) != 0 || len(rec.Events[n-2].Mentions) != 1 || len(rec.Links) != 1 {
		t.Errorf("this build reads %+v", rec)
	}
	list, err := s.Notices(ctx, "alice", 9)
	if err != nil || len(list) != 3 || list[0].Reason != tracker.ReasonComment || list[1].Reason != tracker.ReasonMention || list[2].Reason != tracker.ReasonMention {
		t.Errorf("the notices this build reads: %+v, %v", list, err)
	}
}
