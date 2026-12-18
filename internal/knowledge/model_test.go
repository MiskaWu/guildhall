package knowledge

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// Oracle reconstructs expected observations from the complete history.
// It does not call Apply, Read, Search, or compute any hashes.
func authorized(history string) bool {
	return strings.LastIndexByte(history, 'G') > strings.LastIndexByte(history, 'R')
}
func expected(history string) (versions string, status string, epoch uint64) {
	last := -1
	for i, event := range history {
		open := authorized(history[:i])
		if (event == 'G' && !open) || (event == 'R' && open) {
			epoch++
		}
		if open && (event == 'A' || event == 'B') {
			if !strings.HasSuffix(versions, string(event)) {
				versions += string(event)
			}
			last = i
		}
	}
	if !authorized(history) || last < 0 {
		return versions, "hidden", epoch
	}
	if strings.ContainsAny(history[last+1:], "MR") {
		return versions, "stale", epoch
	}
	return versions, "ready", epoch
}
func replay(t *testing.T, path string) {
	t.Helper()
	c := Catalog{}
	for i, event := range path {
		prev := path[:i]
		_, _, token := expected(prev)
		action, ok := map[rune]string{'G': "grant", 'R': "revoke", 'A': "capture", 'B': "capture", 'M': "missing", 'L': "capture"}[event]
		if !ok {
			t.Fatalf("unknown step %q", event)
		}
		if event == 'L' {
			token = 0
			if c["d"].Epoch > 2 {
				token = c["d"].Epoch - 2
			}
		}
		e := Event{ID: "d", Action: action, Epoch: token, Title: "升星", Date: "2026-12-18", Source: "discord"}
		err := c.Apply(e, Revision{Raw: []byte(string(event)), Text: string(event)}, time.Unix(int64(i), 0))
		history := path[:i+1]
		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("GUILDHALL_TRACE=%s at %s: %s", path, history, fmt.Sprintf(format, args...))
		}
		denied := event == 'L' || (strings.ContainsRune("ABM", event) && !authorized(prev))
		if (denied && !errors.Is(err, ErrDenied)) || (!denied && err != nil) {
			fail("denied=%v got %v", denied, err)
		}
		versions, status, epoch := expected(history)
		record := c["d"]
		if record.Epoch != epoch || record.Allowed != authorized(history) || len(record.Versions) != len(versions) {
			fail("want epoch=%d allowed=%v versions=%q, got epoch=%d allowed=%v n=%d", epoch, authorized(history), versions, record.Epoch, record.Allowed, len(record.Versions))
		}
		hits := c.Search(Filter{Q: "升星"})
		if status == "hidden" {
			if len(hits) != 0 {
				fail("hidden document leaked through search")
			}
		} else if len(hits) != 1 || hits[0].Status != status || hits[0].Version != len(versions) || hits[0].Snippet != versions[len(versions)-1:] {
			fail("want status=%s history=%q got %+v", status, versions, hits)
		}
		for n := 0; n <= len(versions)+1; n++ {
			rev, visible := c.Read("d", n)
			want := status != "hidden" && n <= len(versions)
			if visible != want || (!want && (len(rev.Raw) > 0 || rev.Title != "")) {
				fail("v%d want visible=%v got %v", n, want, visible)
			}
			if want {
				pos := n
				if n == 0 {
					pos = len(versions)
				}
				if !bytes.Equal(rev.Raw, []byte(versions[pos-1:pos])) {
					fail("wrong content at v%d", n)
				}
			}
		}
	}
}
func TestModel(t *testing.T) {
	if path := os.Getenv("GUILDHALL_TRACE"); path != "" {
		replay(t, path)
		return
	}
	const alphabet = "GRABML"
	count := 0
	// Increasing length ensures that the first counterexample is shortest in this alphabet.
	var walk func(string, int)
	walk = func(prefix string, left int) {
		if left == 0 {
			replay(t, prefix)
			count++
			return
		}
		for _, symbol := range alphabet {
			walk(prefix+string(symbol), left-1)
		}
	}
	for size := 1; size <= 6; size++ {
		walk("", size)
	}
	if count != 55986 {
		t.Fatal(count)
	}
	t.Logf("verified %d nonempty histories through length 6", count)
}
