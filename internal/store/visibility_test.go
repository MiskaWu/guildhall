package store_test

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/knowledge"
	"guildhall/internal/store"
)

// A search must not read what the viewer cannot see, and how long it takes
// must not depend on it. Measuring time shows that only on a big enough store,
// through noise; this test shows the cause, without a clock and whichever plan
// the planner picks. Only versions that somebody must not see are big enough
// to be stored out of line; every version a viewer may see is small and sits
// in its row. So a search that opens even one block of the out-of-line storage
// of versions (the database counts them) has read a hidden text. The counter is
// first shown to move when a hidden text is read on purpose.
//
// Hidden here is each of: a version no sharing of the viewer's groups pins in a
// document the viewer otherwise sees; a document of other groups; a withdrawn
// document, for an administrator too.
func TestSearchNeverReadsWhatTheViewerCannotSee(t *testing.T) {
	ctx := context.Background()
	// One connection, so that the statistics of the searches are this session's
	// and can be flushed on demand.
	repo, pool := newRepoWith(t, func(cfg *pgxpool.Config) { cfg.MaxConns = 1 })
	// Text kept out of line and uncompressed whatever its content, so that
	// repetitive filler is still stored out of line. The default (compress, then
	// out of line) reads alike.
	if _, err := pool.Exec(ctx, `ALTER TABLE versions ALTER COLUMN body SET STORAGE EXTERNAL, ALTER COLUMN hay SET STORAGE EXTERNAL`); err != nil {
		t.Fatal(err)
	}

	big := strings.Repeat("lorem ipsum dolor sit amet ", 800) // 21 KB: stored out of line
	type pin struct {
		n     int
		group string
		text  string
	}
	type fixture struct {
		id      string
		allowed bool
		pins    []pin
		oldSig  bool // written as a build from before signatures would have: no sig
	}
	fixtures := []fixture{
		// A visible document with a version the viewer cannot see (n = 2, group y).
		{id: "A", allowed: true, pins: []pin{{1, "x", "alphaone lorem"}, {2, "y", "alphatwo " + big}}},
		// A document of another group.
		{id: "B", allowed: true, pins: []pin{{1, "y", "bravo " + big}}},
		// A withdrawn document of the viewer's group.
		{id: "C", allowed: false, pins: []pin{{1, "x", "charlie " + big}}},
		// Visible, with no signature.
		{id: "D", allowed: true, pins: []pin{{1, "x", "deltaold lorem ipsum"}}, oldSig: true},
		// Hidden, with no signature.
		{id: "E", allowed: true, pins: []pin{{1, "y", "echoold " + big}}, oldSig: true},
		// Visible, with a signature.
		{id: "F", allowed: true, pins: []pin{{1, "x", "foxtrot ALPHAONE ipsum dolor"}}},
		// Withdrawn, of a group the viewer of "groups x and z" is in.
		{id: "G", allowed: false, pins: []pin{{1, "z", "golf " + big}}},
	}
	for _, f := range fixtures {
		d := knowledge.Document{ID: f.id, Allowed: f.allowed, Checked: t0}
		for _, p := range f.pins {
			d.Versions = append(d.Versions, version(p.n, "Filler "+f.id, p.text, []byte(f.id+fmt.Sprint(p.n))))
			d.Sharings = append(d.Sharings, sharing(p.group, "nas", "a", "2026-12-18", p.n))
		}
		if err := repo.Save(ctx, d); err != nil {
			t.Fatal(err)
		}
		if f.oldSig {
			if _, err := pool.Exec(ctx, `UPDATE versions SET sig = NULL WHERE doc = $1`, f.id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := pool.Exec(ctx, `ANALYZE versions`); err != nil {
		t.Fatal(err)
	}

	outOfLineReads := func() int64 {
		t.Helper()
		if _, err := pool.Exec(ctx, `SELECT pg_stat_force_next_flush()`); err != nil {
			t.Fatal(err)
		}
		var n int64
		if err := pool.QueryRow(ctx, `SELECT coalesce(toast_blks_read, 0) + coalesce(toast_blks_hit, 0) + coalesce(tidx_blks_read, 0) + coalesce(tidx_blks_hit, 0)
			FROM pg_statio_user_tables WHERE schemaname = current_schema() AND relname = 'versions'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// The control: reading a hidden text on purpose moves the counter, and only
	// that does (the visible ones are in their rows).
	before := outOfLineReads()
	var n int
	if err := pool.QueryRow(ctx, `SELECT length(hay) FROM versions WHERE doc = 'F'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if got := outOfLineReads(); got != before {
		t.Fatalf("reading a small text moved the out-of-line counter (%d to %d): the fixture is wrong", before, got)
	}
	if err := pool.QueryRow(ctx, `SELECT length(hay) FROM versions WHERE doc = 'B'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if got := outOfLineReads(); got <= before {
		t.Fatalf("reading a big text did not move the out-of-line counter (%d to %d): the test cannot see what it looks for", before, got)
	}

	hidden := map[[2]any]bool{{"A", 2}: true, {"B", 1}: true, {"C", 1}: true, {"E", 1}: true, {"G", 1}: true}
	visible := func(v knowledge.Viewer, f fixture, p pin) bool {
		if !f.allowed {
			return false
		}
		return v.Admin || slices.Contains(v.Groups, p.group)
	}
	// What a search may return: the documents with a visible version whose
	// text holds every term of the query.
	removed := map[string]bool{}
	reference := func(v knowledge.Viewer, terms string) []string {
		var out []string
		for _, f := range fixtures {
			if removed[f.id] {
				continue
			}
			for _, p := range f.pins {
				if !visible(v, f, p) {
					continue
				}
				hay := store.HayOf(f.id, "Filler "+f.id, "企劃甲", "spec.md", p.text)
				ok := true
				for _, term := range strings.Fields(strings.ToLower(terms)) {
					ok = ok && strings.Contains(hay, term)
				}
				if ok {
					out = append(out, f.id)
					break
				}
			}
		}
		return out
	}
	search := func(v knowledge.Viewer, terms string) []string {
		t.Helper()
		var got []string
		after := ""
		for { // small batches, so the cursor is used too
			batch, err := repo.Candidates(ctx, v, knowledge.Query{Terms: terms}, after, 2)
			if err != nil {
				t.Fatalf("searching %q: %v", terms, err)
			}
			for _, d := range batch {
				got = append(got, d.ID)
				for _, ver := range d.Versions {
					if ver.Text != "" && hidden[[2]any{d.ID, ver.N}] && !v.Admin {
						t.Errorf("searching %q: the text of the hidden version %s/%d came back", terms, d.ID, ver.N)
					}
				}
			}
			if len(batch) < 2 {
				return got
			}
			after = batch[len(batch)-1].ID
		}
	}

	// Nobody of these groups sees any big text: no search of theirs may open one.
	viewers := map[string]knowledge.Viewer{
		"group x":        {Subject: "u", Groups: []string{"x"}},
		"groups x and z": {Subject: "u", Groups: []string{"x", "z"}},
		"group w":        {Subject: "u", Groups: []string{"w"}},
		"no groups":      {Subject: "u"},
	}
	queries := []string{
		"alphaone", "alphatwo", "bravo", "charlie", "deltaold", "echoold", "foxtrot", "golf", "ALPHAONE", // long terms
		"al", "a", "ch", "o", "zz", "br", "ec", "ol", // short terms: no signature, read from the text
		"lorem", "ipsum dolor", "amet lorem sit", // in the big texts too
		"alphaone foxtrot", "foxtrot alphaone", "deltaold foxtrot", "lorem alphaone", "al alphaone", // several terms
		"nowhere", "qq9", "q",
	}
	for name, v := range viewers {
		for _, terms := range queries {
			before := outOfLineReads()
			got := search(v, terms)
			if after := outOfLineReads(); after != before {
				t.Errorf("%s searching %q opened the out-of-line storage of versions %d times: a text the viewer cannot see was read", name, terms, after-before)
			}
			if want := reference(v, terms); !slices.Equal(got, want) {
				t.Errorf("%s searching %q: candidates %v; want %v", name, terms, got, want)
			}
		}
		before := outOfLineReads()
		search(v, "")
		if after := outOfLineReads(); after != before {
			t.Errorf("%s browsing opened the out-of-line storage of versions", name)
		}
		// The other conditions of a query.
		before = outOfLineReads()
		if _, err := repo.Candidates(ctx, v, knowledge.Query{Terms: "al", Source: "nas", From: "2026-12-01", To: "2026-12-31", SharedBy: "A", Channel: "玩法設計"}, "", 10); err != nil {
			t.Fatal(err)
		}
		if after := outOfLineReads(); after != before {
			t.Errorf("%s searching with filters opened the out-of-line storage of versions", name)
		}
	}

	// An administrator sees every document that is not withdrawn, and a big
	// version they see has a signature big enough to be out of line, which a
	// search of theirs must read: so what an administrator's search reads cannot
	// be told apart from a withdrawn text while such documents exist. Remove
	// them; what is left is small, except for the withdrawn documents, which are
	// invisible to an administrator too, so nothing an administrator searches
	// for may open the out-of-line storage.
	if _, err := pool.Exec(ctx, `DELETE FROM documents WHERE id IN ('A', 'B', 'E')`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"A", "B", "E"} {
		removed[id] = true
	}
	admin := knowledge.Viewer{Subject: "a", Admin: true}
	for _, terms := range append([]string{"charlie golf", "charl", "gol", "lorem ipsum"}, queries...) {
		before := outOfLineReads()
		got := search(admin, terms)
		if after := outOfLineReads(); after != before {
			t.Errorf("administrator searching %q opened the out-of-line storage of versions: a withdrawn text was read", terms)
		}
		if want := reference(admin, terms); !slices.Equal(got, want) {
			t.Errorf("administrator searching %q: candidates %v; want %v", terms, got, want)
		}
	}
}

// The signature is the Go side of a promise made in SQL: a filter that may say
// yes too often and never no to a version that holds the term. These tests hold
// the two halves of it to the database.
func TestSearchTextAndSignatureMatchTheDatabase(t *testing.T) {
	ctx := context.Background()
	repo, pool := newRepo(t)
	texts := []string{
		"", "plain lower case", "UPPER and MiXeD Case", "İstanbul ıspanak ſun Kelvin sign: \u212a (U+212A) \u212a\u212a",
		"日本語のテキスト、中文與한국어 😀 emoji", "line one\nline two\ttabbed", "control\x01chars", strings.Repeat("a", 5000),
		"\u00c0\u00e0 non-ASCII letters keep their case: Ä ä Ñ ñ",
	}
	for i, text := range texts {
		d := knowledge.Document{ID: fmt.Sprintf("D%d-ÄK", i), Allowed: true, Checked: t0,
			Versions: []knowledge.Version{version(1, "Tïtle K İ", text, []byte{byte(i)})},
			Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
		d.Versions[0].Author, d.Versions[0].Name = "Äuthor K", "FILE İ.md"
		if err := repo.Save(ctx, d); err != nil {
			t.Fatalf("text %q: %v", text, err)
		}
		v := d.Versions[0]
		var hay string
		var sig []byte
		if err := pool.QueryRow(ctx, `SELECT hay, sig FROM versions WHERE doc = $1`, d.ID).Scan(&hay, &sig); err != nil {
			t.Fatal(err)
		}
		if want := store.HayOf(d.ID, v.Title, v.Author, v.Name, v.Text); hay != want {
			t.Errorf("text %q: the database has hay %q; Go computes %q", text, hay, want)
		}
		if want := store.Signature(hay); string(sig) != string(want) {
			t.Errorf("text %q: the stored signature is not the signature of the stored hay", text)
		}
	}
}

// No false negatives: every piece of the text of a version, taken as a search
// term, is a candidate. Random pieces of random text, short and long, in the
// signature's size classes.
func TestSearchNeverMissesAPieceOfTheText(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	rng := rand.New(rand.NewSource(7))
	alphabet := []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 -_.,:;/%\\'\"é日İK\u212a\u017f\u0131")
	type doc struct{ id, text string }
	var docs []doc
	for i, size := range []int{5, 100, 3000, 40_000, 300_000} {
		var b strings.Builder
		for b.Len() < size {
			b.WriteRune(alphabet[rng.Intn(len(alphabet))])
		}
		d := knowledge.Document{ID: fmt.Sprintf("doc%d", i), Allowed: true, Checked: t0,
			Versions: []knowledge.Version{version(1, "T", b.String(), []byte{byte(i)})},
			Sharings: []knowledge.Sharing{sharing("x", "nas", "a", "2026-12-18", 1)}}
		if err := repo.Save(ctx, d); err != nil {
			t.Fatal(err)
		}
		docs = append(docs, doc{d.ID, b.String()})
	}
	viewer := knowledge.Viewer{Subject: "u", Groups: []string{"x"}}
	checked := 0
	for _, d := range docs {
		hay := store.HayOf(d.id, "T", "企劃甲", "spec.md", d.text)
		for range 60 {
			start := rng.Intn(len(hay))
			end := min(len(hay), start+1+rng.Intn(12))
			piece := hay[start:end]
			if !utf8Valid(piece) || strings.ContainsAny(piece, " \t\n") || piece == "" {
				continue
			}
			var ascii bool = true
			for i := 0; i < len(piece); i++ {
				ascii = ascii && piece[i] < 0x80
			}
			if !ascii {
				continue // a term with a non-ASCII rune is not filtered in SQL at all
			}
			if got := candidateIDs(t, repo, viewer, knowledge.Query{Terms: piece}); !slices.Contains(got, d.id) {
				t.Fatalf("term %q is in the text of %s (%d bytes) and was not a candidate: %v", piece, d.id, len(hay), got)
			}
			checked++
		}
	}
	if checked < 100 {
		t.Fatalf("only %d pieces were checked", checked)
	}
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "") == s }
