package tracker_test

import (
	"testing"

	"guildhall/internal/tracker"
	"guildhall/internal/tracker/trackertest"
)

// TestOverview checks the team overview over the in-memory repository against
// the model in trackertest. tools/checks/overview.mjs relies on the name.
func TestOverview(t *testing.T) {
	trackertest.RunOverview(t, func(*testing.T) trackertest.OverviewStore { return tracker.NewMemory() })
}
