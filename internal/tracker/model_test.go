package tracker_test

import (
	"flag"
	"sync/atomic"
	"testing"
	"time"

	"guildhall/internal/tracker"
	"guildhall/internal/tracker/trackertest"
)

// TestRules checks the service over an in-memory repository against the
// independent model in trackertest. tools/checks/tracker.mjs relies on the
// name, and on -failfast, which by itself does not stop parallel tests.
func TestRules(t *testing.T) {
	failfast := flag.Lookup("test.failfast").Value.String() == "true"
	var failed atomic.Bool
	trackertest.RunModel(t, func(t *testing.T, now func() time.Time) tracker.Service {
		t.Parallel()
		if failfast && failed.Load() {
			t.SkipNow()
		}
		t.Cleanup(func() {
			if t.Failed() {
				failed.Store(true)
			}
		})
		svc, err := tracker.NewService(t.Context(), tracker.NewMemory(), tracker.DefaultFlow(), tracker.WithClock(now))
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}, trackertest.Size{Walks: 100})
}
