package store_test

import (
	"testing"

	"guildhall/internal/tracker/trackertest"
)

// The team overview over PostgreSQL, against the same model as in memory.
func TestTrackerOverview(t *testing.T) {
	trackertest.RunOverview(t, func(t *testing.T) trackertest.OverviewStore {
		repo, _ := newRepo(t)
		return repo.Tracker()
	})
}
