package store_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/knowledge"
	"guildhall/internal/store"
)

const dsnEnv = "GUILDHALL_PG_DSN"

var schemaSeq struct {
	sync.Mutex
	n int
}

// newPool returns a pool whose search_path is a fresh schema of its own, so
// tests never see each other's tables. It skips when no database is given;
// tools/checks/store.mjs makes sure the skip never goes unnoticed.
func newPool(t *testing.T, opts ...store.Option) *pgxpool.Pool {
	t.Helper()
	return newPoolWith(t, nil, opts...)
}

// newPoolWith is newPool with a last change to the pool's configuration.
func newPoolWith(t *testing.T, tweak func(*pgxpool.Config), opts ...store.Option) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv(dsnEnv)
	if dsn == "" {
		t.Skipf("%s is not set: no PostgreSQL to test against", dsnEnv)
	}
	ctx := context.Background()
	schemaSeq.Lock()
	schemaSeq.n++
	schema := fmt.Sprintf("t%d_%d", os.Getpid(), schemaSeq.n)
	schemaSeq.Unlock()

	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	cfg, err := store.PoolConfig(dsn, opts...)
	if err != nil {
		t.Fatal(err)
	}
	// public: where pg_trgm lives, which the migrations expect on the search path.
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ", public"
	cfg.MaxConns = 16
	if tweak != nil {
		tweak(cfg)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
		admin.Close(ctx)
	})
	return pool
}

func newRepo(t *testing.T, opts ...store.Option) (*store.Repository, *pgxpool.Pool) {
	t.Helper()
	return newRepoWith(t, nil, opts...)
}

func newRepoWith(t *testing.T, tweak func(*pgxpool.Config), opts ...store.Option) (*store.Repository, *pgxpool.Pool) {
	t.Helper()
	pool := newPoolWith(t, tweak, opts...)
	if err := store.Migrate(context.Background(), pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return store.New(pool), pool
}

var t0 = time.Date(2026, 12, 18, 9, 30, 0, 123456000, time.UTC) // microsecond precision, as stored

func version(n int, title, text string, raw []byte) knowledge.Version {
	sum := sha256.Sum256(raw)
	return knowledge.Version{N: n, Digest: hex.EncodeToString(sum[:]), Title: title, Author: "企劃甲",
		Name: "spec.md", Text: text, Captured: t0.Add(time.Duration(n) * time.Hour), Raw: raw}
}

func sharing(group, source, by, on string, v int) knowledge.Sharing {
	return knowledge.Sharing{Group: group, Source: source, Channel: "玩法設計", SharedBy: by,
		SharedOn: on, URL: "https://chat.example/m/" + by, Version: v, Recorded: t0,
		RecordedBy: knowledge.Recorder{Subject: "rec:" + by, Name: "收錄者 " + by}}
}

// stripped is what Load must return for a document saved as d: no version
// texts, no bytes.
func stripped(d knowledge.Document, rev uint64) knowledge.Document {
	d = withText(d, rev)
	for i := range d.Versions {
		d.Versions[i].Text = ""
	}
	return d
}

// withText is what Candidates must return: version texts, no bytes.
func withText(d knowledge.Document, rev uint64) knowledge.Document {
	d.Rev = rev
	d.Versions = slices.Clone(d.Versions)
	for i := range d.Versions {
		d.Versions[i].Raw = nil
	}
	return d
}

func sample() knowledge.Document {
	return knowledge.Document{
		ID: "hero", Epoch: 3, Allowed: true, Missing: true, Restored: true, Checked: t0,
		Versions: []knowledge.Version{
			version(1, "角色升星設計", "HERO_07 需要 8 枚碎片", []byte("raw one")),
			version(2, "角色升星設計 v2", "HERO_07 需要 12 枚碎片", []byte("raw two")),
		},
		Sharings: []knowledge.Sharing{
			sharing("x", "discord", "小明", "2026-11-18", 1),
			sharing("y", "nas", "小芳", "2026-12-02", 2),
			sharing("x", "discord", "小明", "2026-11-18", 1), // same fields: order and duplicates are kept as given
		},
	}
}

func TestMigrateConcurrently(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	errs := make(chan error, 6)
	for i := 0; i < cap(errs); i++ {
		go func() { errs <- store.Migrate(ctx, pool) }()
	}
	for i := 0; i < cap(errs); i++ {
		if err := <-errs; err != nil {
			t.Errorf("concurrent migrate: %v", err)
		}
	}
}

func TestLoadUnknownDocument(t *testing.T) {
	repo, _ := newRepo(t)
	got, err := repo.Load(context.Background(), "nope")
	if err != nil {
		t.Fatal(err)
	}
	if want := (knowledge.Document{ID: "nope"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("Load of an unsaved document = %+v; want only ID", got)
	}
}

func TestRoundTripKeepsEverythingButRaw(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	d := sample()
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Load(ctx, "hero")
	if err != nil {
		t.Fatal(err)
	}
	if want := stripped(d, 1); !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip\n got %+v\nwant %+v", got, want)
	}
	for _, v := range got.Versions {
		if v.Raw != nil {
			t.Fatalf("Load returned the original bytes of version %d", v.N)
		}
	}
	for n, want := range map[int]string{1: "raw one", 2: "raw two"} {
		raw, err := repo.Raw(ctx, "hero", n)
		if err != nil || string(raw) != want {
			t.Fatalf("Raw(%d) = %q, %v; want %q", n, raw, err, want)
		}
	}
	for n, want := range map[int]string{1: "HERO_07 需要 8 枚碎片", 2: "HERO_07 需要 12 枚碎片"} {
		if text, err := repo.Text(ctx, "hero", n); err != nil || text != want {
			t.Fatalf("Text(%d) = %q, %v; want %q", n, text, err, want)
		}
	}
	for _, missing := range []struct {
		id string
		n  int
	}{{"hero", 3}, {"hero", 0}, {"ghost", 1}} {
		if _, err := repo.Text(ctx, missing.id, missing.n); !errors.Is(err, knowledge.ErrNotFound) {
			t.Fatalf("Text(%s, %d) = %v; want ErrNotFound", missing.id, missing.n, err)
		}
	}
}

func TestZeroTimesRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	if err := repo.Save(ctx, knowledge.Document{ID: "fresh"}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Load(ctx, "fresh")
	if err != nil {
		t.Fatal(err)
	}
	if want := (knowledge.Document{ID: "fresh", Rev: 1}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v; want %+v (Checked must stay zero)", got, want)
	}
}

func TestSaveIncrementsRevAndRejectsStaleRev(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	d := sample()
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, d); !errors.Is(err, knowledge.ErrConflict) { // Rev 0 again: the document exists
		t.Fatalf("second save with Rev 0: %v; want ErrConflict", err)
	}

	loaded, _ := repo.Load(ctx, "hero")
	loaded.Epoch = 4
	loaded.Versions = append(loaded.Versions, version(3, "角色升星設計 v3", "new text", []byte("raw three")))
	loaded.Sharings = append(loaded.Sharings, sharing("z", "upload", "阿宏", "2026-12-18", 3))
	stale := loaded
	stale.Rev = 7
	if err := repo.Save(ctx, stale); !errors.Is(err, knowledge.ErrConflict) {
		t.Fatalf("save with Rev 7 on stored Rev 1: %v; want ErrConflict", err)
	}
	// The failed save must have written nothing at all.
	after, _ := repo.Load(ctx, "hero")
	if want := stripped(d, 1); !reflect.DeepEqual(after, want) {
		t.Fatalf("a conflicting save changed the document:\n got %+v\nwant %+v", after, want)
	}
	if _, err := repo.Raw(ctx, "hero", 3); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("Raw(3) after a conflicting save: %v; want ErrNotFound", err)
	}

	if err := repo.Save(ctx, loaded); err != nil {
		t.Fatalf("save with the current Rev: %v", err)
	}
	after, _ = repo.Load(ctx, "hero")
	if after.Rev != 2 || after.Epoch != 4 || len(after.Versions) != 3 || len(after.Sharings) != 4 {
		t.Fatalf("after the second save: %+v", after)
	}
	missing := knowledge.Document{ID: "ghost", Rev: 1}
	if err := repo.Save(ctx, missing); !errors.Is(err, knowledge.ErrConflict) {
		t.Fatalf("save of a never stored document with Rev 1: %v; want ErrConflict", err)
	}
}

func TestOnlyOneConcurrentWriterWins(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	for _, startRev := range []uint64{0, 1} { // racing to create, then racing to update
		const writers = 12
		base, _ := repo.Load(ctx, "race")
		if base.Rev != startRev {
			t.Fatalf("setup: Rev = %d, want %d", base.Rev, startRev)
		}
		next := len(base.Versions) + 1
		var ready, done sync.WaitGroup
		start := make(chan struct{})
		results := make([]error, writers)
		ready.Add(writers)
		done.Add(writers)
		for i := 0; i < writers; i++ {
			d := base
			d.Versions = append(slices.Clone(base.Versions),
				version(next, fmt.Sprintf("writer %d", i), "text", []byte(fmt.Sprintf("raw of writer %d", i))))
			d.Sharings = append(slices.Clone(base.Sharings), sharing("x", "upload", fmt.Sprintf("w%d", i), "2026-12-18", next))
			go func() {
				defer done.Done()
				ready.Done()
				<-start
				results[i] = repo.Save(ctx, d)
			}()
		}
		ready.Wait()
		close(start)
		done.Wait()

		wins := 0
		for i, err := range results {
			switch {
			case err == nil:
				wins++
			case !errors.Is(err, knowledge.ErrConflict):
				t.Fatalf("writer %d: %v; want nil or ErrConflict", i, err)
			}
		}
		if wins != 1 {
			t.Fatalf("Rev %d: %d writers succeeded, want exactly 1", startRev, wins)
		}
		got, _ := repo.Load(ctx, "race")
		if got.Rev != startRev+1 || len(got.Versions) != next || len(got.Sharings) != next {
			t.Fatalf("after the race: Rev %d, %d versions, %d sharings; want one writer's change only",
				got.Rev, len(got.Versions), len(got.Sharings))
		}
		// The stored bytes belong to the same writer as the stored version.
		raw, err := repo.Raw(ctx, "race", next)
		if err != nil || !strings.HasPrefix(string(raw), "raw of writer ") ||
			got.Versions[next-1].Title != "writer "+strings.TrimPrefix(string(raw), "raw of writer ") {
			t.Fatalf("version %d bytes %q do not match its title %q (%v)", next, raw, got.Versions[next-1].Title, err)
		}
	}
}

func TestRawIsWrittenOnlyWithNewVersions(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	d := knowledge.Document{ID: "d", Allowed: true,
		Versions: []knowledge.Version{version(1, "t", "one", []byte("first"))},
		Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-01", 1)}}
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}

	// Save the loaded document again, adding version 2: version 1 has Raw nil and must keep its bytes.
	next, _ := repo.Load(ctx, "d")
	next.Versions = append(next.Versions, version(2, "t", "two", []byte("second")))
	if err := repo.Save(ctx, next); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[int]string{1: "first", 2: "second"} {
		if raw, err := repo.Raw(ctx, "d", n); err != nil || string(raw) != want {
			t.Fatalf("Raw(%d) = %q, %v; want %q", n, raw, err, want)
		}
	}

	// A change with no new version (a Grant, say) must leave every byte alone.
	again, _ := repo.Load(ctx, "d")
	again.Allowed, again.Epoch = false, 1
	if err := repo.Save(ctx, again); err != nil {
		t.Fatal(err)
	}
	if raw, _ := repo.Raw(ctx, "d", 1); string(raw) != "first" {
		t.Fatalf("Raw(1) after a save without new versions = %q", raw)
	}

	// A version that was never stored and carries no bytes is a bug in the caller, not data to drop.
	broken, _ := repo.Load(ctx, "d")
	broken.Versions = append(broken.Versions, knowledge.Version{N: 3, Title: "no bytes"})
	if err := repo.Save(ctx, broken); err == nil || errors.Is(err, knowledge.ErrConflict) {
		t.Fatalf("save with an unstored version lacking Raw: %v; want a plain error", err)
	}
	if got, _ := repo.Load(ctx, "d"); got.Rev != again.Rev+1 || len(got.Versions) != 2 {
		t.Fatalf("the failed save was not rolled back: Rev %d, %d versions", got.Rev, len(got.Versions))
	}
	if _, err := repo.Raw(ctx, "d", 9); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("Raw of a missing version: %v; want ErrNotFound", err)
	}
	if _, err := repo.Raw(ctx, "other", 1); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("Raw of a missing document: %v; want ErrNotFound", err)
	}
}

func TestFailedSaveRollsBackEverything(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	d := sample()
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}
	loaded, _ := repo.Load(ctx, "hero")
	loaded.Allowed = false
	loaded.Versions = append(loaded.Versions, version(3, "v3", "text", []byte("third")))
	loaded.Sharings = append(loaded.Sharings, sharing("x", "nas", "a", "2026-12-18", 99)) // pins a version that does not exist
	if err := repo.Save(ctx, loaded); err == nil || errors.Is(err, knowledge.ErrConflict) {
		t.Fatalf("save pinning a missing version: %v; want a plain error", err)
	}
	if got, _ := repo.Load(ctx, "hero"); !reflect.DeepEqual(got, stripped(d, 1)) {
		t.Fatalf("a failed save left changes behind: %+v", got)
	}
	if _, err := repo.Raw(ctx, "hero", 3); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("Raw(3) after a failed save: %v; want ErrNotFound", err)
	}
}

func TestLargestRawRoundTrips(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	raw := bytes.Repeat([]byte{0, 1, 2, 255}, knowledge.MaxBytes/4)
	d := knowledge.Document{ID: "big", Versions: []knowledge.Version{version(1, "t", "text", raw)},
		Sharings: []knowledge.Sharing{sharing("x", "upload", "a", "2026-12-18", 1)}}
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Raw(ctx, "big", 1)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("8 MiB original came back as %d bytes, %v", len(got), err)
	}
}

// ---- Candidates ----

func corpus() []knowledge.Document {
	doc := func(id string, allowed bool, vs []knowledge.Version, ss []knowledge.Sharing) knowledge.Document {
		return knowledge.Document{ID: id, Allowed: allowed, Checked: t0, Versions: vs, Sharings: ss}
	}
	v := func(n int, title, author, text string) knowledge.Version {
		x := version(n, title, text, []byte(title+text))
		x.Author = author
		return x
	}
	sh := func(group, source, channel, by, on string, ver int) knowledge.Sharing {
		return knowledge.Sharing{Group: group, Source: source, Channel: channel, SharedBy: by, SharedOn: on, Version: ver, Recorded: t0,
			RecordedBy: knowledge.Recorder{Subject: "rec:" + by, Name: "收錄者"}}
	}
	return []knowledge.Document{
		doc("hero", true, []knowledge.Version{v(1, "角色升星設計", "企劃甲", "HERO_07 需要 8 枚碎片")},
			[]knowledge.Sharing{sh("x", "discord", "玩法設計", "小明", "2026-11-18", 1)}),
		doc("alpha", true, []knowledge.Version{v(1, "Alpha plan", "Ann", "alpha only"), v(2, "Alpha plan", "Ann", "Beta ſtone and Ünite")},
			[]knowledge.Sharing{sh("y", "nas", "企劃目錄", "小芳", "2026-12-02", 1), sh("x", "upload", "", "\u212Aelvin", "2026-12-10", 2)}),
		doc("revoked", false, []knowledge.Version{v(1, "Alpha revoked", "Bob", "alpha secret")},
			[]knowledge.Sharing{sh("x", "discord", "玩法設計", "小明", "2026-11-18", 1)}),
		doc("turkish", true, []knowledge.Version{v(1, "İstanbul ısı", "Zed", "gece")},
			[]knowledge.Sharing{sh("z", "DISCORD", "General", "Ömer", "2026-12-15", 1)}),
		doc("bare", true, []knowledge.Version{v(1, "Bare", "Cy", "no sharings yet")}, nil),
		doc("ſource", true, []knowledge.Version{v(1, "Fold", "Dee", "text")},
			[]knowledge.Sharing{sh("x", "ſtream", "ſhow", "kelvin", "2026-12-12", 1)}),
	}
}

func seed(t *testing.T, repo *store.Repository) []knowledge.Document {
	t.Helper()
	docs := corpus()
	for _, d := range docs {
		if err := repo.Save(context.Background(), d); err != nil {
			t.Fatalf("seed %s: %v", d.ID, err)
		}
	}
	return docs
}

// batchSize is small on purpose: the corpus needs several batches per query.
const batchSize = 3

// readBatches pages through Candidates the way Library does, checks what each
// batch must satisfy, and returns the batches.
func readBatches(t *testing.T, repo *store.Repository, v knowledge.Viewer, q knowledge.Query, limit int) [][]knowledge.Document {
	t.Helper()
	var batches [][]knowledge.Document
	after := ""
	for {
		docs, err := repo.Candidates(context.Background(), v, q, after, limit)
		if err != nil {
			t.Fatalf("Candidates(%+v, %+v, %q, %d): %v", v, q, after, limit, err)
		}
		if len(docs) > limit {
			t.Fatalf("Candidates returned %d documents for limit %d", len(docs), limit)
		}
		prev := after
		for _, d := range docs {
			if d.ID <= prev { // Go compares strings bytewise, as COLLATE "C" does
				t.Fatalf("Candidates not ascending after %q: %q follows %q", after, d.ID, prev)
			}
			prev = d.ID
			for _, version := range d.Versions {
				if version.Raw != nil {
					t.Fatalf("Candidates returned the original bytes of %s v%d", d.ID, version.N)
				}
			}
		}
		if len(docs) == 0 {
			return batches
		}
		batches = append(batches, docs)
		if len(docs) < limit {
			return batches
		}
		after = docs[len(docs)-1].ID
	}
}

func candidateIDs(t *testing.T, repo *store.Repository, v knowledge.Viewer, q knowledge.Query) []string {
	t.Helper()
	var ids []string
	for _, batch := range readBatches(t, repo, v, q, batchSize) {
		for _, d := range batch {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

// couldMatch is the widest reading of the rules in port.go: case-insensitive
// comparison by lower-casing, upper-casing or folding, each on its own, so any
// Library that follows the documented rules can only be narrower than this.
func couldMatch(d knowledge.Document, v knowledge.Viewer, q knowledge.Query) bool {
	if !d.Allowed {
		return false
	}
	same := func(a, b string) bool {
		return strings.EqualFold(a, b) || strings.ToLower(a) == strings.ToLower(b) || strings.ToUpper(a) == strings.ToUpper(b)
	}
	has := func(hay, term string) bool {
		return strings.Contains(strings.ToLower(hay), strings.ToLower(term)) ||
			strings.Contains(strings.ToUpper(hay), strings.ToUpper(term))
	}
	for _, s := range d.Sharings {
		if !v.Admin && !slices.Contains(v.Groups, s.Group) {
			continue
		}
		if q.Source != "" && !same(s.Source, q.Source) || q.Channel != "" && !same(s.Channel, q.Channel) ||
			q.SharedBy != "" && !same(s.SharedBy, q.SharedBy) ||
			q.From != "" && s.SharedOn < q.From || q.To != "" && s.SharedOn > q.To {
			continue
		}
		ver := d.Versions[s.Version-1]
		ok := true
		for _, term := range strings.Fields(q.Terms) {
			if !has(d.ID, term) && !has(ver.Title, term) && !has(ver.Author, term) && !has(ver.Name, term) && !has(ver.Text, term) {
				ok = false
			}
		}
		if ok {
			return true
		}
	}
	return false
}

var viewers = []knowledge.Viewer{
	{Subject: "x", Groups: []string{"x"}},
	{Subject: "y", Groups: []string{"y"}},
	{Subject: "xy", Groups: []string{"y", "x"}},
	{Subject: "z", Groups: []string{"z"}},
	{Subject: "nobody"},
	{Subject: "admin", Admin: true},
}

func TestCandidatesNeverMissAMatch(t *testing.T) {
	repo, _ := newRepo(t)
	docs := seed(t, repo)

	pick := func(r *rand.Rand, options ...string) string { return options[r.Intn(len(options))] }
	var queries []knowledge.Query
	queries = append(queries, knowledge.Query{})
	for _, term := range []string{"hero_07", "HERO", "alpha", "ALPHA PLAN", "beta", "stone", "ſtone", "ünite", "UNITE", "istanbul", "ISI", "ısı", "gece", "fold", "kelvin", "碎片", "no sharings", "zzz", "alpha beta"} {
		queries = append(queries, knowledge.Query{Terms: term})
	}
	for _, s := range []string{"discord", "DISCORD", "Nas", "upload", "s", "stream", "ſtream", "nope"} {
		queries = append(queries, knowledge.Query{Source: s})
	}
	for _, s := range []string{"小明", "kelvin", "KELVIN", "k", "ömer", "ÖMER", "nobody"} {
		queries = append(queries, knowledge.Query{SharedBy: s})
	}
	for _, s := range []string{"玩法設計", "general", "show", "ſhow"} {
		queries = append(queries, knowledge.Query{Channel: s})
	}
	queries = append(queries, knowledge.Query{From: "2026-12-01"}, knowledge.Query{To: "2026-11-30"},
		knowledge.Query{From: "2026-12-02", To: "2026-12-10"}, knowledge.Query{From: "2027-01-01"})
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 40; i++ {
		queries = append(queries, knowledge.Query{
			Terms:    pick(r, "", "", "alpha", "beta", "HERO", "ünite", "gece", "istanbul", "text"),
			Source:   pick(r, "", "", "discord", "NAS", "upload", "s", "ſtream"),
			Channel:  pick(r, "", "", "玩法設計", "general", "show"),
			SharedBy: pick(r, "", "", "小明", "k", "ömer", "kelvin"),
			From:     pick(r, "", "", "2026-12-01", "2026-12-10"),
			To:       pick(r, "", "", "2026-12-11", "2026-11-30"),
		})
	}

	expectedSomething := 0
	for _, v := range viewers {
		for _, q := range queries {
			got := candidateIDs(t, repo, v, q)
			for _, d := range docs {
				if couldMatch(d, v, q) {
					expectedSomething++
					if !slices.Contains(got, d.ID) {
						t.Fatalf("Candidates missed %q for viewer %+v, query %+v (got %v)", d.ID, v, q, got)
					}
				}
			}
		}
	}
	if expectedSomething < 100 {
		t.Fatalf("only %d expected hits across the queries: the test is too weak to mean anything", expectedSomething)
	}
}

func TestCandidatesNarrowDownTheStore(t *testing.T) {
	repo, _ := newRepo(t)
	seed(t, repo)
	cases := []struct {
		name string
		v    knowledge.Viewer
		q    knowledge.Query
		want []string
	}{
		{"granted documents with a sharing in the viewer's groups", viewers[0], knowledge.Query{}, []string{"alpha", "ſource", "hero"}},
		{"a group only sees its own sharings", viewers[1], knowledge.Query{}, []string{"alpha"}},
		{"a viewer without groups sees nothing", viewers[4], knowledge.Query{}, nil},
		{"administrators skip the group filter, never the revoke", viewers[5], knowledge.Query{}, []string{"alpha", "hero", "turkish", "ſource"}},
		// "ſtream" folds to "stream", so a query holding an s cannot rule that document out.
		{"source is case-insensitive", viewers[5], knowledge.Query{Source: "discord"}, []string{"hero", "turkish", "ſource"}},
		{"a source without s, i or k has no such exception", viewers[5], knowledge.Query{Source: "upload"}, []string{"alpha"}},
		{"terms apply to the version a sharing pinned", viewers[1], knowledge.Query{Terms: "beta"}, nil},
		{"terms find the pinned version", viewers[0], knowledge.Query{Terms: "beta"}, []string{"alpha"}},
		{"date bounds", viewers[5], knowledge.Query{From: "2026-12-11", To: "2026-12-12"}, []string{"ſource"}},
		{"non-ASCII terms are left to the Library", viewers[0], knowledge.Query{Terms: "不存在"}, []string{"alpha", "hero", "ſource"}},
	}
	for _, c := range cases {
		got := candidateIDs(t, repo, c.v, c.q)
		slices.Sort(got)
		want := slices.Clone(c.want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", c.name, got, want)
		}
	}
}

func TestCandidatesReturnWholeDocuments(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	docs := seed(t, repo)
	got, err := repo.Candidates(ctx, viewers[5], knowledge.Query{Terms: "beta"}, "", 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("Candidates = %v, %v", got, err)
	}
	if want := withText(docs[1], 1); !reflect.DeepEqual(got[0], want) {
		t.Fatalf("candidate must be the full document with version texts and without bytes:\n got %+v\nwant %+v", got[0], want)
	}
	if limited, _ := repo.Candidates(ctx, viewers[5], knowledge.Query{}, "", 0); len(limited) != 0 {
		t.Fatalf("limit 0 returned %d documents", len(limited))
	}
}

// False positives take room in a batch. This corpus is built so that every
// batch before the real matches holds nothing but false positives: a reader
// that stopped at the first batch, or at the first short one, would see
// nothing; paging by the cursor finds every real match.
func TestCandidatesPagingSurvivesFalsePositives(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	save := func(id, text string) {
		d := knowledge.Document{ID: id, Allowed: true, Checked: t0,
			Versions: []knowledge.Version{version(1, "Filler", text, []byte(id))},
			Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
		if err := repo.Save(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	// The second term has a non-ASCII letter, which SQL does not test: a
	// document with "xi" alone passes SQL and is no real match.
	for i := 0; i < 40; i++ {
		save(fmt.Sprintf("fp%02d", i), "an xi alone")
	}
	real := []string{"zz1", "zz2", "zz3"}
	for _, id := range real {
		save(id, "an XI inside ÜNÏ")
	}
	save("zz4", "unrelated") // after the real ones, filtered out by SQL
	viewer, query := knowledge.Viewer{Subject: "x", Groups: []string{"x"}}, knowledge.Query{Terms: "xi ünï"}

	for _, limit := range []int{1, 2, 7, 10, 43, 44, 1000} {
		batches := readBatches(t, repo, viewer, query, limit)
		seen := map[string]bool{}
		falsePositives := 0
		for bi, batch := range batches {
			for _, d := range batch {
				seen[d.ID] = true
				if strings.HasPrefix(d.ID, "fp") {
					falsePositives++
				} else if bi == 0 && limit < 40 {
					t.Fatalf("limit %d: a real match in the first batch; the corpus no longer fills it with false positives", limit)
				}
			}
		}
		for _, id := range real {
			if !seen[id] {
				t.Errorf("limit %d: paging missed %s (saw %d batches)", limit, id, len(batches))
			}
		}
		if falsePositives != 40 {
			t.Errorf("limit %d: %d false positives came back, want 40 (the test is meaningless otherwise)", limit, falsePositives)
		}
	}

	// And the first batch alone is all noise, which is the point of the cursor.
	first, err := repo.Candidates(ctx, viewer, query, "", 10)
	if err != nil || len(first) != 10 || !strings.HasPrefix(first[9].ID, "fp") {
		t.Fatalf("first batch = %d documents, %v", len(first), err)
	}
	if next, _ := repo.Candidates(ctx, viewer, query, "fp39", 10); len(next) != 3 || next[0].ID != "zz1" {
		t.Fatalf("batch after fp39 = %v; want zz1..zz3", next)
	}
}

// What Candidates reads follows what the viewer may read: the text of every
// version a visible sharing pins, nothing of the others.
func TestCandidatesLoadOnlyTheVersionsTheViewerSees(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	d := knowledge.Document{ID: "multi", Allowed: true, Checked: t0,
		Versions: []knowledge.Version{
			version(1, "One", "text of one", []byte("1")),
			version(2, "Two", "text of two", []byte("2")),
			version(3, "Three", "text of three", []byte("3")),
			version(4, "Four", "text of four, pinned by nobody", []byte("4")),
		},
		Sharings: []knowledge.Sharing{
			sharing("a", "nas", "ann", "2026-12-01", 1),
			sharing("b", "nas", "bob", "2026-12-02", 2),
			sharing("a", "nas", "ann", "2026-12-03", 3),
			sharing("b", "nas", "bob", "2026-12-04", 3),
		}}
	if err := repo.Save(ctx, d); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		v    knowledge.Viewer
		want map[int]bool // versions whose text must be there; the others must be empty
	}{
		{"a", knowledge.Viewer{Groups: []string{"a"}}, map[int]bool{1: true, 3: true}},
		{"b", knowledge.Viewer{Groups: []string{"b"}}, map[int]bool{2: true, 3: true}},
		{"both", knowledge.Viewer{Groups: []string{"a", "b"}}, map[int]bool{1: true, 2: true, 3: true}},
		{"admin", knowledge.Viewer{Admin: true}, map[int]bool{1: true, 2: true, 3: true}},
	} {
		docs, err := repo.Candidates(ctx, c.v, knowledge.Query{}, "", 10)
		if err != nil || len(docs) != 1 {
			t.Fatalf("%s: Candidates = %v, %v", c.name, docs, err)
		}
		got := docs[0]
		if len(got.Versions) != 4 || len(got.Sharings) != 4 {
			t.Fatalf("%s: the document must come whole: %d versions, %d sharings", c.name, len(got.Versions), len(got.Sharings))
		}
		for _, v := range got.Versions {
			if want := d.Versions[v.N-1].Text; c.want[v.N] && v.Text != want {
				t.Errorf("%s: version %d text = %q; want %q", c.name, v.N, v.Text, want)
			} else if !c.want[v.N] && v.Text != "" {
				t.Errorf("%s: version %d text = %q; the viewer sees no sharing that pins it", c.name, v.N, v.Text)
			}
		}
	}
	// Load never carries text, and Text reads any version.
	if got, err := repo.Load(ctx, "multi"); err != nil || got.Versions[0].Text != "" {
		t.Fatalf("Load = %+v, %v; want no text", got, err)
	}
}

// A term is a literal piece of text: the characters LIKE treats as wildcards
// or as its escape character match only themselves.
func TestCandidatesTermsAreLiteral(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	save := func(id, text string) {
		d := knowledge.Document{ID: id, Allowed: true, Checked: t0,
			Versions: []knowledge.Version{version(1, "Filler", text, []byte(id))},
			Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
		if err := repo.Save(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	save("with", `growth of 100% in a_b year, path c:\dir\file`)
	save("without", `growth of 100 percent in aXb year, path c dir file`)
	viewer := knowledge.Viewer{Subject: "u", Groups: []string{"x"}}
	for term, want := range map[string][]string{
		"100%": {"with"}, "a_b": {"with"}, `c:\dir`: {"with"}, `\dir\file`: {"with"}, "%": {"with"}, "_": {"with"}, `\`: {"with"},
		"100": {"with", "without"}, "year,": {"with", "without"}, "a%b": nil, "a_": {"with"}, `\_`: nil, "100%%": nil,
	} {
		got := candidateIDs(t, repo, viewer, knowledge.Query{Terms: term})
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("term %q: candidates %v; want %v", term, got, want)
		}
	}
}

// On a store this small the planner would read every version rather than use
// the trigram index (version texts are stored out of line, so the table looks
// tiny to it); Candidates must not leave that to chance, because on a big
// store reading every version is the slow path this index exists to avoid.
func TestSearchForAWordUsesTheTrigramIndex(t *testing.T) {
	ctx := context.Background()
	// One connection, so that the statistics of the search are this session's
	// and can be flushed on demand.
	repo, pool := newRepoWith(t, func(cfg *pgxpool.Config) { cfg.MaxConns = 1 })
	for i := 0; i < 30; i++ {
		text := fmt.Sprintf("filler number %d with some words", i)
		if i == 17 {
			text += " zzrareword"
		}
		d := knowledge.Document{ID: fmt.Sprintf("d%02d", i), Allowed: true, Checked: t0,
			Versions: []knowledge.Version{version(1, "Filler", text, []byte("x"))},
			Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
		if err := repo.Save(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `ANALYZE`); err != nil {
		t.Fatal(err)
	}
	scans := func() int64 {
		if _, err := pool.Exec(ctx, `SELECT pg_stat_force_next_flush()`); err != nil {
			t.Fatal(err)
		}
		var n int64
		if err := pool.QueryRow(ctx, `SELECT coalesce(sum(idx_scan), 0) FROM pg_stat_user_indexes
			WHERE schemaname = current_schema() AND indexrelname = 'versions_hay_trgm'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := scans(); n != 0 {
		t.Fatalf("the index was scanned %d times before any search", n)
	}
	docs, err := repo.Candidates(ctx, knowledge.Viewer{Groups: []string{"x"}}, knowledge.Query{Terms: "zzrareword"}, "", 10)
	if err != nil || len(docs) != 1 || docs[0].ID != "d17" {
		t.Fatalf("Candidates = %v, %v", docs, err)
	}
	if n := scans(); n == 0 {
		t.Fatal("a search for a rare word did not use the trigram index")
	}
}
