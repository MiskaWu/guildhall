package knowledge_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"guildhall/internal/knowledge"
)

// These tests cover what the single-document model cannot: creating
// documents, many documents, and races between Repository calls.

var (
	ctx = context.Background()
	at  = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

	inX   = knowledge.Viewer{Subject: "in-x", Groups: []string{"x"}}
	inY   = knowledge.Viewer{Subject: "in-y", Groups: []string{"y"}}
	admin = knowledge.Viewer{Subject: "admin", Admin: true}
)

func upload(doc, group, text string) knowledge.Upload {
	return knowledge.Upload{Doc: doc, At: at, Title: "標題", Author: "作者", Name: "n.md", Raw: []byte(text), Text: text,
		Sharing: knowledge.Sharing{Group: group, Source: "upload", SharedBy: "someone", SharedOn: "2026-12-18"}}
}

// seed creates a granted document holding text, shared with group.
func seed(t *testing.T, lib knowledge.Library, id, group, text string) {
	t.Helper()
	for _, c := range []knowledge.Change{
		{Doc: id, Action: knowledge.Grant, At: at},
		{Doc: id, Action: knowledge.Capture, Epoch: 1, At: at, Title: "標題", Author: "作者", Name: "n.md", Raw: []byte(text), Text: text,
			Sharing: knowledge.Sharing{Group: group, Source: "nas", SharedBy: "someone", SharedOn: "2026-12-18"}},
	} {
		if err := lib.Apply(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
}

func rev(t *testing.T, repo knowledge.Repository, id string) uint64 {
	t.Helper()
	d, err := repo.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return d.Rev
}

func stored(t *testing.T, repo knowledge.Repository) int {
	t.Helper()
	ds, err := repo.Candidates(ctx, admin, knowledge.Query{}, "", 100000)
	if err != nil {
		t.Fatal(err)
	}
	return len(ds)
}

func docs(t *testing.T, lib knowledge.Library, v knowledge.Viewer, q knowledge.Query) knowledge.Results {
	t.Helper()
	res, err := lib.Search(ctx, v, q)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestUploadCreatesDocument(t *testing.T) {
	repo := knowledge.NewMemoryRepository()
	lib := knowledge.NewLibrary(repo)
	r, err := lib.Upload(ctx, inX, upload("", "x", "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	if !knowledge.ValidID(r.Doc) || !strings.HasPrefix(r.Doc, "doc-") || len(r.Doc) < 30 || r.Version != 1 || !r.Created {
		t.Fatalf("receipt %+v", r)
	}
	ids := map[string]bool{r.Doc: true}
	for i := 0; i < 200; i++ {
		n, err := lib.Upload(ctx, inX, upload("", "x", "beta"))
		if err != nil || !knowledge.ValidID(n.Doc) || ids[n.Doc] {
			t.Fatalf("upload %d: %+v %v", i, n, err)
		}
		ids[n.Doc] = true
	}
	page, err := lib.Open(ctx, inX, r.Doc, 0)
	if err != nil || page.Version.Text != "alpha" || page.Version.N != 1 || len(page.Sharings) != 1 || page.Sharings[0].Group != "x" {
		t.Fatalf("open: %+v %v", page, err)
	}
	if got := docs(t, lib, inX, knowledge.Query{Terms: "alpha"}); len(got.Docs) != 1 || got.Docs[0].Doc != r.Doc {
		t.Errorf("group x must find it: %+v", got)
	}
	if got := docs(t, lib, inY, knowledge.Query{}); len(got.Docs) != 0 {
		t.Errorf("group y must not see group x's document: %+v", got)
	}
	if _, err = lib.Open(ctx, inY, r.Doc, 0); !errors.Is(err, knowledge.ErrNotFound) {
		t.Errorf("group y open: %v", err)
	}
	if got := docs(t, lib, admin, knowledge.Query{Terms: "alpha"}); len(got.Docs) != 1 {
		t.Errorf("admin: %+v", got)
	}
	// Same content again pins the same version; changed content adds one.
	if again, err := lib.Upload(ctx, inX, upload(r.Doc, "x", "alpha")); err != nil || again != (knowledge.Receipt{Doc: r.Doc, Version: 1}) {
		t.Errorf("same content: %+v %v", again, err)
	}
	if next, err := lib.Upload(ctx, inX, upload(r.Doc, "x", "alpha two")); err != nil || next != (knowledge.Receipt{Doc: r.Doc, Version: 2, Created: true}) {
		t.Errorf("new content: %+v %v", next, err)
	}
}

func TestUploadForbidden(t *testing.T) {
	repo := knowledge.NewMemoryRepository()
	lib := knowledge.NewLibrary(repo)
	seed(t, lib, "hero", "x", "spec")
	before := rev(t, repo, "hero")
	for _, c := range []struct {
		name string
		v    knowledge.Viewer
		u    knowledge.Upload
	}{
		{"new document, other group", inX, upload("", "y", "a")},
		{"existing document, other group", inX, upload("hero", "y", "a")},
		{"nonexistent document, other group", inX, upload("nope", "y", "a")},
		{"viewer without groups", knowledge.Viewer{Subject: "n"}, upload("", "x", "a")},
	} {
		if r, err := lib.Upload(ctx, c.v, c.u); !errors.Is(err, knowledge.ErrForbidden) || r != (knowledge.Receipt{}) {
			t.Errorf("%s: %+v %v", c.name, r, err)
		}
	}
	if rev(t, repo, "hero") != before || stored(t, repo) != 1 || rev(t, repo, "nope") != 0 {
		t.Error("a forbidden upload changed the repository")
	}
	if _, err := lib.Upload(ctx, admin, upload("", "anything", "a")); err != nil {
		t.Errorf("administrators may upload for any group: %v", err)
	}
}

func TestUploadToExistingNeedsVisibility(t *testing.T) {
	repo := knowledge.NewMemoryRepository()
	lib := knowledge.NewLibrary(repo)
	seed(t, lib, "hero", "y", "spec")
	seed(t, lib, "gone", "x", "spec")
	if err := lib.SetAccess(ctx, admin, "gone", false); err != nil {
		t.Fatal(err)
	}
	before := map[string]uint64{"hero": rev(t, repo, "hero"), "gone": rev(t, repo, "gone")}
	for _, c := range []struct {
		name string
		doc  string
		v    knowledge.Viewer
	}{
		{"granted but shared with another group", "hero", inX},
		{"revoked", "gone", inX},
		{"never stored", "nope", inX},
	} {
		if r, err := lib.Upload(ctx, c.v, upload(c.doc, "x", "new text")); !errors.Is(err, knowledge.ErrNotFound) || r != (knowledge.Receipt{}) {
			t.Errorf("%s: %+v %v", c.name, r, err)
		}
	}
	if rev(t, repo, "hero") != before["hero"] || rev(t, repo, "gone") != before["gone"] || rev(t, repo, "nope") != 0 || stored(t, repo) != 2 {
		t.Error("a refused upload changed the repository")
	}
	if _, err := lib.Upload(ctx, inX, upload("not valid!", "x", "a")); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("malformed id on a write: %v", err)
	}
}

func TestSetAccess(t *testing.T) {
	repo := knowledge.NewMemoryRepository()
	lib := knowledge.NewLibrary(repo)
	seed(t, lib, "hero", "x", "spec")
	if err := lib.SetAccess(ctx, inX, "hero", false); !errors.Is(err, knowledge.ErrForbidden) {
		t.Errorf("non-admin: %v", err)
	}
	if err := lib.SetAccess(ctx, inX, "nope", false); !errors.Is(err, knowledge.ErrForbidden) {
		t.Errorf("non-admin on a missing document: %v", err)
	}
	if err := lib.SetAccess(ctx, admin, "nope", true); !errors.Is(err, knowledge.ErrNotFound) || rev(t, repo, "nope") != 0 || stored(t, repo) != 1 {
		t.Errorf("never stored: %v", err)
	}
	if err := lib.SetAccess(ctx, admin, "no pe", true); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("malformed id: %v", err)
	}
	if err := lib.SetAccess(ctx, admin, "hero", true); err != nil {
		t.Fatal(err)
	}
	if rev(t, repo, "hero") != 2 {
		t.Error("granting a granted document must change nothing")
	}
	if err := lib.SetAccess(ctx, admin, "hero", false); err != nil {
		t.Fatal(err)
	}
	if got := docs(t, lib, admin, knowledge.Query{}); len(got.Docs) != 0 {
		t.Errorf("revoked document visible: %+v", got)
	}
	if _, err := lib.Open(ctx, admin, "hero", 1); !errors.Is(err, knowledge.ErrNotFound) {
		t.Errorf("open revoked: %v", err)
	}
	if err := lib.SetAccess(ctx, admin, "hero", true); err != nil {
		t.Fatalf("a withdrawn document can be granted again: %v", err)
	}
	got := docs(t, lib, inX, knowledge.Query{})
	if len(got.Docs) != 1 || !got.Docs[0].Restored || got.Docs[0].Missing {
		t.Errorf("restored document: %+v", got)
	}
	// The source's work scheduled before the revoke is stale now.
	stale := knowledge.Change{Doc: "hero", Action: knowledge.Missing, Epoch: 1, At: at}
	if err := lib.Apply(ctx, stale); !errors.Is(err, knowledge.ErrDenied) {
		t.Errorf("stale epoch after restore: %v", err)
	}
}

// countingRepo counts Candidates calls.
type countingRepo struct {
	knowledge.Repository
	calls int
}

func (c *countingRepo) Candidates(ctx context.Context, v knowledge.Viewer, q knowledge.Query, after string, limit int) ([]knowledge.Document, error) {
	c.calls++
	return c.Repository.Candidates(ctx, v, q, after, limit)
}

func TestSearchLimitAndFalsePositives(t *testing.T) {
	repo := &countingRepo{Repository: knowledge.NewMemoryRepository()}
	lib := knowledge.NewLibrary(repo)
	// 150 documents the viewer may not see sort before the 130 they may.
	for i := 0; i < 150; i++ {
		seed(t, lib, fmt.Sprintf("a%03d", i), "y", "needle")
	}
	for i := 0; i < 130; i++ {
		text := "plain"
		if i < 5 {
			text = "needle"
		}
		seed(t, lib, fmt.Sprintf("b%03d", i), "x", text)
	}
	ids := func(r knowledge.Results) []string {
		var out []string
		for _, d := range r.Docs {
			out = append(out, d.Doc)
		}
		return out
	}
	want := func(from, to int) []string {
		var out []string
		for i := from; i < to; i++ {
			out = append(out, fmt.Sprintf("b%03d", i))
		}
		return out
	}
	for _, c := range []struct {
		name      string
		q         knowledge.Query
		docs      []string
		truncated bool
	}{
		{"limit 0 means MaxResults", knowledge.Query{}, want(0, 100), true},
		{"limit over MaxResults means MaxResults", knowledge.Query{Limit: 1000}, want(0, 100), true},
		{"small limit", knowledge.Query{Limit: 10}, want(0, 10), true},
		{"limit of one", knowledge.Query{Limit: 1}, want(0, 1), true},
		{"exactly as many as match", knowledge.Query{Terms: "needle", Limit: 5}, want(0, 5), false},
		{"one fewer than match", knowledge.Query{Terms: "needle", Limit: 4}, want(0, 4), true},
		{"fewer than the limit", knowledge.Query{Terms: "needle", Limit: 50}, want(0, 5), false},
		{"nothing matches", knowledge.Query{Terms: "absent"}, nil, false},
	} {
		repo.calls = 0
		got, err := lib.Search(ctx, inX, c.q)
		if err != nil || !slices.Equal(ids(got), c.docs) || got.Truncated != c.truncated {
			t.Errorf("%s: got %d docs %v truncated=%v err=%v", c.name, len(got.Docs), ids(got), got.Truncated, err)
		}
		if repo.calls < 2 {
			t.Errorf("%s: the false positives must be paged past, got %d candidate calls", c.name, repo.calls)
		}
	}
	if got, err := lib.Search(ctx, admin, knowledge.Query{Limit: 3}); err != nil || len(got.Docs) != 3 || !got.Truncated || got.Docs[0].Doc != "a000" {
		t.Errorf("admin: %+v %v", got, err)
	}
	if _, err := lib.Search(ctx, inX, knowledge.Query{Limit: -1}); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("negative limit: %v", err)
	}
}

// hookRepo runs after on every Raw call, after the bytes were read.
type hookRepo struct {
	knowledge.Repository
	after func()
}

func (h *hookRepo) Raw(ctx context.Context, id string, n int) ([]byte, error) {
	raw, err := h.Repository.Raw(ctx, id, n)
	if h.after != nil {
		h.after()
	}
	return raw, err
}

func TestRawHonorsRevokeDuringRead(t *testing.T) {
	repo := &hookRepo{Repository: knowledge.NewMemoryRepository()}
	lib := knowledge.NewLibrary(repo)
	seed(t, lib, "hero", "x", "spec")
	meta, raw, err := lib.Raw(ctx, inX, "hero", 0)
	if err != nil || string(raw) != "spec" || meta.N != 1 || meta.Text != "" || meta.Raw != nil {
		t.Fatalf("before the race: %+v %q %v", meta, raw, err)
	}
	repo.after = func() {
		repo.after = nil
		if err := lib.SetAccess(ctx, admin, "hero", false); err != nil {
			t.Error(err)
		}
	}
	meta, raw, err = lib.Raw(ctx, inX, "hero", 1)
	if !errors.Is(err, knowledge.ErrNotFound) || raw != nil || meta.N != 0 || meta.Title != "" {
		t.Errorf("a revoke landed while reading: %+v %q %v", meta, raw, err)
	}
}

func TestInvalidInput(t *testing.T) {
	lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
	seed(t, lib, "hero", "x", "spec")
	bad := map[string]string{"NUL": "a\x00b", "invalid UTF-8": "a\xffb", "truncated UTF-8": "\xe4\xb8"}
	uploadFields := map[string]func(u *knowledge.Upload, s string){
		"Title":    func(u *knowledge.Upload, s string) { u.Title = s },
		"Author":   func(u *knowledge.Upload, s string) { u.Author = s },
		"Name":     func(u *knowledge.Upload, s string) { u.Name = s },
		"Text":     func(u *knowledge.Upload, s string) { u.Text = s },
		"Group":    func(u *knowledge.Upload, s string) { u.Sharing.Group = s },
		"Source":   func(u *knowledge.Upload, s string) { u.Sharing.Source = s },
		"Channel":  func(u *knowledge.Upload, s string) { u.Sharing.Channel = s },
		"SharedBy": func(u *knowledge.Upload, s string) { u.Sharing.SharedBy = s },
		"URL":      func(u *knowledge.Upload, s string) { u.Sharing.URL = s },
	}
	queryFields := map[string]func(q *knowledge.Query, s string){
		"Terms":    func(q *knowledge.Query, s string) { q.Terms = s },
		"Source":   func(q *knowledge.Query, s string) { q.Source = s },
		"Channel":  func(q *knowledge.Query, s string) { q.Channel = s },
		"SharedBy": func(q *knowledge.Query, s string) { q.SharedBy = s },
		"From":     func(q *knowledge.Query, s string) { q.From = s },
		"To":       func(q *knowledge.Query, s string) { q.To = s },
	}
	for kind, s := range bad {
		for field, set := range uploadFields {
			u := upload("", "x", "ok")
			set(&u, s)
			if _, err := lib.Upload(ctx, admin, u); !errors.Is(err, knowledge.ErrInvalid) {
				t.Errorf("upload %s with %s: %v", field, kind, err)
			}
			c := knowledge.Change{Doc: "hero", Action: knowledge.Capture, Epoch: 1, At: at, Title: "t", Raw: []byte("ok"), Text: "ok",
				Sharing: knowledge.Sharing{Group: "x", Source: "nas", SharedOn: "2026-12-18"}}
			cu := knowledge.Upload{Title: c.Title, Text: c.Text, Sharing: c.Sharing}
			set(&cu, s)
			c.Title, c.Author, c.Name, c.Text, c.Sharing = cu.Title, cu.Author, cu.Name, cu.Text, cu.Sharing
			if err := lib.Apply(ctx, c); !errors.Is(err, knowledge.ErrInvalid) {
				t.Errorf("apply %s with %s: %v", field, kind, err)
			}
		}
		for field, set := range queryFields {
			var q knowledge.Query
			set(&q, s)
			if _, err := lib.Search(ctx, admin, q); !errors.Is(err, knowledge.ErrInvalid) {
				t.Errorf("search %s with %s: %v", field, kind, err)
			}
		}
	}
	// Binary original bytes are fine; only the strings are checked.
	u := upload("", "x", "ok")
	u.Raw = []byte{0, 1, 2, 255}
	if _, err := lib.Upload(ctx, admin, u); err != nil {
		t.Errorf("NUL in the original bytes: %v", err)
	}
	// MaxText is the most a version's text may hold.
	u = upload("", "x", "ok")
	u.Text = strings.Repeat("a", knowledge.MaxText)
	if _, err := lib.Upload(ctx, admin, u); err != nil {
		t.Errorf("text of MaxText bytes: %v", err)
	}
	u.Text += "a"
	if _, err := lib.Upload(ctx, admin, u); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("text over MaxText: %v", err)
	}
	// Document IDs: ErrInvalid in writes, ErrNotFound in reads.
	for _, id := range []string{"has space", "-leading", "a/b", "new\nline", "x\x00", "\xff", strings.Repeat("a", 201)} {
		if err := lib.Apply(ctx, knowledge.Change{Doc: id, Action: knowledge.Grant}); !errors.Is(err, knowledge.ErrInvalid) {
			t.Errorf("apply id %q: %v", id, err)
		}
		if _, err := lib.Upload(ctx, admin, upload(id, "x", "ok")); !errors.Is(err, knowledge.ErrInvalid) {
			t.Errorf("upload id %q: %v", id, err)
		}
		if _, err := lib.Open(ctx, admin, id, 0); !errors.Is(err, knowledge.ErrNotFound) {
			t.Errorf("open id %q: %v", id, err)
		}
		if _, _, err := lib.Raw(ctx, admin, id, 0); !errors.Is(err, knowledge.ErrNotFound) {
			t.Errorf("raw id %q: %v", id, err)
		}
	}
	if err := lib.Apply(ctx, knowledge.Change{Doc: "hero", Action: "explode"}); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("unknown action: %v", err)
	}
}

// flaky refuses the first Save calls with ErrConflict and records what it saw.
type flaky struct {
	knowledge.Repository
	conflicts int
	saved     []string // IDs of Rev 0 saves
}

func (f *flaky) Save(ctx context.Context, d knowledge.Document) error {
	if d.Rev == 0 {
		f.saved = append(f.saved, d.ID)
	}
	if f.conflicts > 0 {
		f.conflicts--
		return knowledge.ErrConflict
	}
	return f.Repository.Save(ctx, d)
}

func TestConflictsAreRetried(t *testing.T) {
	repo := &flaky{Repository: knowledge.NewMemoryRepository()}
	lib := knowledge.NewLibrary(repo)
	seed(t, lib, "hero", "x", "spec")
	repo.saved = nil

	repo.conflicts = 3
	if err := lib.Apply(ctx, knowledge.Change{Doc: "hero", Action: knowledge.Missing, Epoch: 1, At: at}); err != nil {
		t.Errorf("apply after three conflicts: %v", err)
	}
	repo.conflicts = 1000
	if err := lib.Apply(ctx, knowledge.Change{Doc: "hero", Action: knowledge.Revoke}); !errors.Is(err, knowledge.ErrConflict) {
		t.Errorf("apply that never wins: %v", err)
	}
	if err := lib.SetAccess(ctx, admin, "hero", false); !errors.Is(err, knowledge.ErrConflict) {
		t.Errorf("set access that never wins: %v", err)
	}
	repo.conflicts = 2
	if r, err := lib.Upload(ctx, inX, upload("hero", "x", "more")); err != nil || r.Version != 2 {
		t.Errorf("upload to an existing document after conflicts: %+v %v", r, err)
	}
	repo.conflicts, repo.saved = 2, nil
	r, err := lib.Upload(ctx, inX, upload("", "x", "fresh"))
	if err != nil || len(repo.saved) != 3 || r.Doc != repo.saved[2] || repo.saved[0] == repo.saved[1] || repo.saved[1] == repo.saved[2] {
		t.Errorf("a new document must try a new ID after each conflict: %+v %v %v", r, err, repo.saved)
	}
	repo.conflicts = 1000
	if _, err = lib.Upload(ctx, inX, upload("", "x", "never")); !errors.Is(err, knowledge.ErrConflict) {
		t.Errorf("upload that never wins: %v", err)
	}
}
