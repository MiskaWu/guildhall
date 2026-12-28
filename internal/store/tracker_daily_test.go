package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/tracker"
	"guildhall/internal/tracker/trackertest"
)

func TestTrackerDailyRepositoryConformance(t *testing.T) {
	trackertest.RunDailyRepository(t, func(t *testing.T) trackertest.DailyRepository {
		repo, _ := newRepo(t)
		return repo.Tracker()
	})
}

// The rules of the daily reports over PostgreSQL, against the same model.
func TestTrackerDailyRules(t *testing.T) {
	trackertest.RunDaily(t, func(t *testing.T, now func() time.Time) (tracker.Service, tracker.DailyService) {
		repo, _ := newRepoWith(t, func(c *pgxpool.Config) { c.MaxConns = 4 })
		s, flow := repo.Tracker(), tracker.DefaultFlow()
		svc, err := tracker.NewService(t.Context(), s, flow, tracker.WithClock(now))
		if err != nil {
			t.Fatal(err)
		}
		return svc, tracker.NewDailyService(s, flow, tracker.WithClock(now))
	}, 6)
}

// Rule 47: when the notice cannot be stored, neither is the report.
func TestTrackerDailyIsWholeOrNotAtAll(t *testing.T) {
	ctx := context.Background()
	s, pool, _ := newTracker(t)
	before := trackerDump(t, pool)
	d := tracker.Daily{Author: "alice", Day: "2026-03-02", Submitted: t0, Updated: t0, DailyValues: tracker.DailyValues{Attendance: tracker.Present, Health: tracker.Blocked, Blockers: "x"}}
	if _, err := s.SaveDaily(ctx, d, "nobody"); err == nil {
		t.Error("a notice to nobody known was stored")
	}
	bad := d
	bad.Plan = "a\x00b"
	if _, err := s.SaveDaily(ctx, bad, "bob"); err == nil {
		t.Error("text the database cannot hold was stored")
	} else {
		noTrackerSQL(t, "SaveDaily", err)
	}
	if after := trackerDump(t, pool); after != before {
		t.Fatalf("a refused save left something behind:\n%s", after)
	}
	if _, err := s.SaveDaily(ctx, d, "bob"); err != nil {
		t.Fatal(err)
	}
	if after := trackerDump(t, pool); !strings.Contains(after, "blocked") || !strings.Contains(after, "help") {
		t.Errorf("the report or its notice is not in the dump:\n%s", after)
	}
}

// What v0.6.0 runs, against the tables as they are now: its notices are still
// accepted and read, and one about a daily report does not break its list.
func TestTrackerOlderBuildReadsNoticesAfterDailies(t *testing.T) {
	ctx := context.Background()
	s, pool, k := newTracker(t)
	d := tracker.Daily{Author: "alice", Day: "2026-03-02", Submitted: t0, Updated: t0, DailyValues: tracker.DailyValues{Attendance: tracker.Present, Health: tracker.Blocked, Blockers: "x"}}
	if _, err := s.SaveDaily(ctx, d, "bob"); err != nil {
		t.Fatal(err)
	}
	var event int64
	if err := pool.QueryRow(ctx, `INSERT INTO tracker_events (ticket, at, actor, kind) VALUES ($1, $2, 'alice', 'commented') RETURNING id`, k.ID, t0).Scan(&event); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO tracker_notices (person, event, reason) VALUES ('bob', $1, 'comment')`, event); err != nil {
		t.Fatalf("the older build cannot notify any more: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT * FROM tracker_notices WHERE person = 'bob' ORDER BY id DESC LIMIT 50) n
		JOIN tracker_events e ON e.id = n.event JOIN tracker_tickets t ON t.id = e.ticket`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the older build reads %d notices, %v; want the one about the ticket", n, err)
	}
}
