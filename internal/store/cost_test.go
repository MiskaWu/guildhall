package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/knowledge"
	"guildhall/internal/store"
)

// BenchmarkSearchCost measures what Repository.Candidates costs on a store of
// realistic size, so a change to the search SQL can be judged by numbers:
//
//	GUILDHALL_PG_DSN=... go test -run '^$' -bench SearchCost -benchtime 1x ./internal/store/
//
// The data is synthetic: 1,000 documents of 3 versions of about 50 KB of
// Zipf-distributed words each, every document shared with three groups out of
// five (one version per group), plus one 8 MiB document shared 40 times. It
// reports, per query, the time of the first batch of 100, how many documents
// and bytes of text came back, and the time to read every batch of the query.
func BenchmarkSearchCost(b *testing.B) {
	dsn := os.Getenv(dsnEnv)
	if dsn == "" {
		b.Skipf("%s is not set", dsnEnv)
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer admin.Close(ctx)
	schema := fmt.Sprintf("cost%d", os.Getpid())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		b.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	cfg, err := store.PoolConfig(dsn, store.WithStatementTimeout(0))
	if err != nil {
		b.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ", public"
	cfg.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		b.Fatal(err)
	}
	defer pool.Close()
	if err := store.Migrate(ctx, pool); err != nil {
		b.Fatal(err)
	}
	repo := store.New(pool)

	started := time.Now()
	loadCostData(b, repo)
	b.Logf("loaded in %.1fs", time.Since(started).Seconds())
	if _, err := pool.Exec(ctx, `ANALYZE`); err != nil {
		b.Fatal(err)
	}
	var size string
	if err := pool.QueryRow(ctx, `SELECT pg_size_pretty(pg_total_relation_size('versions'))`).Scan(&size); err != nil {
		b.Fatal(err)
	}
	b.Logf("versions table with indexes: %s", size)

	g0 := knowledge.Viewer{Subject: "u", Groups: []string{"g0"}}
	both := knowledge.Viewer{Subject: "u", Groups: []string{"g0", "g1"}}
	root := knowledge.Viewer{Subject: "a", Admin: true}
	var many []string // a person in fifty groups, five of which hold the data
	for i := 0; i < 50; i++ {
		many = append(many, fmt.Sprintf("g%d", i))
	}
	manyGroups := knowledge.Viewer{Subject: "u", Groups: many}
	for _, c := range []struct {
		name string
		v    knowledge.Viewer
		q    knowledge.Query
	}{
		{"rare term, one group", g0, knowledge.Query{Terms: "zzrareword"}},
		{"rare term, two groups", both, knowledge.Query{Terms: "zzrareword"}},
		{"term only in the 8 MiB document, one group", g0, knowledge.Query{Terms: "zzbigdoc"}},
		{"term only in the 8 MiB document, admin", root, knowledge.Query{Terms: "zzbigdoc"}},
		{"term nowhere", g0, knowledge.Query{Terms: "zzabsent"}},
		{"two terms, one rare", g0, knowledge.Query{Terms: "zzrareword " + commonWord(0)}},
		{"common term (in every document)", g0, knowledge.Query{Terms: commonWord(0)}},
		{"mid-frequency term", g0, knowledge.Query{Terms: commonWord(300)}},
		{"short term (2 letters)", g0, knowledge.Query{Terms: "zq"}},
		{"upper-case term", g0, knowledge.Query{Terms: strings.ToUpper("zzrareword")}},
		{"no terms, source filter", g0, knowledge.Query{Source: "nas"}},
		{"rare term, fifty groups", manyGroups, knowledge.Query{Terms: "zzrareword"}},
		{"rare term, admin", root, knowledge.Query{Terms: "zzrareword"}},
		{"common term, fifty groups", manyGroups, knowledge.Query{Terms: commonWord(0)}},
		{"common term, admin", root, knowledge.Query{Terms: commonWord(0)}},
		{"short term (2 letters), fifty groups", manyGroups, knowledge.Query{Terms: "zq"}},
		{"short term (2 letters), admin", root, knowledge.Query{Terms: "zq"}},
		{"term nowhere, admin", root, knowledge.Query{Terms: "zzabsent"}},
	} {
		b.Run(c.name, func(b *testing.B) {
			t := time.Now()
			docs, bytes, first := readAll(b, repo, c.v, c.q)
			b.Logf("%-46s first batch %7.0f ms | all batches %7.0f ms, %4d docs, %6.1f MB of text",
				c.name, ms(first), ms(time.Since(t)), docs, float64(bytes)/1e6)
		})
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// readAll reads every batch of 100 candidates of a query and returns how long
// the first one took.
func readAll(b *testing.B, repo *store.Repository, v knowledge.Viewer, q knowledge.Query) (docs, textBytes int, first time.Duration) {
	after := ""
	for i := 0; ; i++ {
		t := time.Now()
		batch, err := repo.Candidates(context.Background(), v, q, after, 100)
		if err != nil {
			b.Fatal(err)
		}
		if i == 0 {
			first = time.Since(t)
		}
		for _, d := range batch {
			docs++
			for _, ver := range d.Versions {
				textBytes += len(ver.Text)
			}
		}
		if len(batch) < 100 {
			return
		}
		after = batch[len(batch)-1].ID
	}
}

const vocabSize = 20000

func commonWord(rank int) string { return fmt.Sprintf("v%05dx", rank) }

func loadCostData(b *testing.B, repo *store.Repository) {
	rng := rand.New(rand.NewSource(1))
	zipf := rand.NewZipf(rng, 1.1, 8, vocabSize-1)
	text := func(size int, extra string) string {
		var s strings.Builder
		for s.Len() < size {
			s.WriteString(commonWord(int(zipf.Uint64())))
			s.WriteByte(' ')
		}
		s.WriteString(extra)
		return s.String()
	}
	ver := func(n int, title, body string) knowledge.Version {
		raw := []byte(fmt.Sprintf("raw %s %d", title, n))
		sum := sha256.Sum256(raw)
		return knowledge.Version{N: n, Digest: hex.EncodeToString(sum[:]), Title: title, Author: "author",
			Name: "file.md", Text: body, Captured: t0.Add(time.Duration(n) * time.Hour), Raw: raw}
	}
	ctx := context.Background()
	for i := 0; i < 1000; i++ {
		d := knowledge.Document{ID: fmt.Sprintf("doc-%04d", i), Epoch: 1, Allowed: true, Checked: t0}
		for n := 1; n <= 3; n++ {
			extra := ""
			if i == 500 && n == 1 {
				extra = " zzrareword"
			}
			d.Versions = append(d.Versions, ver(n, fmt.Sprintf("Title %d v%d", i, n), text(50_000, extra)))
			d.Sharings = append(d.Sharings, knowledge.Sharing{Group: fmt.Sprintf("g%d", (i+n-1)%5),
				Source: []string{"discord", "nas", "drive"}[(i+n)%3], Channel: "design", SharedBy: "alice",
				SharedOn: fmt.Sprintf("2026-%02d-%02d", 1+i%12, 1+n), URL: "https://example.test/x", Version: n, Recorded: t0})
		}
		if err := repo.Save(ctx, d); err != nil {
			b.Fatal(err)
		}
	}
	big := knowledge.Document{ID: "doc-big", Epoch: 1, Allowed: true, Checked: t0,
		Versions: []knowledge.Version{ver(1, "The big one", text(8<<20, " zzbigdoc"))}}
	for k := 0; k < 40; k++ {
		big.Sharings = append(big.Sharings, knowledge.Sharing{Group: fmt.Sprintf("g%d", k%5), Source: "nas",
			Channel: "design", SharedBy: "alice", SharedOn: fmt.Sprintf("2026-03-%02d", 1+k%28), URL: "https://example.test/big",
			Version: 1, Recorded: t0})
	}
	if err := repo.Save(ctx, big); err != nil {
		b.Fatal(err)
	}
}
