package tracker_test

import (
	"testing"
	"time"

	"guildhall/internal/tracker"
	"guildhall/internal/tracker/trackertest"
)

// TestDailyRules checks the daily reports over an in-memory repository against
// the independent model. tools/checks/tracker.mjs relies on the name.
func TestDailyRules(t *testing.T) {
	trackertest.RunDaily(t, func(t *testing.T, now func() time.Time) (tracker.Service, tracker.DailyService) {
		repo, flow := tracker.NewMemory(), tracker.DefaultFlow()
		svc, err := tracker.NewService(t.Context(), repo, flow, tracker.WithClock(now))
		if err != nil {
			t.Fatal(err)
		}
		return svc, tracker.NewDailyService(repo, flow, tracker.WithClock(now))
	}, 60)
}

func TestDailyRepositoryInMemory(t *testing.T) {
	trackertest.RunDailyRepository(t, func(*testing.T) trackertest.DailyRepository { return tracker.NewMemory() })
}
