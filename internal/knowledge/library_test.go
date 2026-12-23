package knowledge_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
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

	recorder = knowledge.Recorder{Subject: "tester", Name: "測試者"}
)

func upload(doc, group, text string) knowledge.Upload {
	return knowledge.Upload{Doc: doc, At: at, Title: "標題", Author: "作者", Name: "n.md", Raw: []byte(text), Text: text,
		Sharing: knowledge.Sharing{Group: group, Source: "other", SharedBy: "someone", SharedOn: "2026-12-18"}}
}

// seed creates a granted document holding text, shared with group.
func seed(t *testing.T, lib knowledge.Library, id, group, text string) {
	t.Helper()
	for _, c := range []knowledge.Change{
		{Doc: id, Action: knowledge.Grant, At: at},
		{Doc: id, Action: knowledge.Capture, Epoch: 1, At: at, Title: "標題", Author: "作者", Name: "n.md", Raw: []byte(text), Text: text,
			Sharing: knowledge.Sharing{Group: group, Source: "nas", SharedBy: "someone", SharedOn: "2026-12-18"}, Recorder: recorder},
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
	recorderFields := map[string]func(r *knowledge.Recorder, s string){
		"Subject": func(r *knowledge.Recorder, s string) { r.Subject = s },
		"Name":    func(r *knowledge.Recorder, s string) { r.Name = s },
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
				Sharing: knowledge.Sharing{Group: "x", Source: "nas", SharedOn: "2026-12-18"}, Recorder: recorder}
			cu := knowledge.Upload{Title: c.Title, Text: c.Text, Sharing: c.Sharing}
			set(&cu, s)
			c.Title, c.Author, c.Name, c.Text, c.Sharing = cu.Title, cu.Author, cu.Name, cu.Text, cu.Sharing
			if err := lib.Apply(ctx, c); !errors.Is(err, knowledge.ErrInvalid) {
				t.Errorf("apply %s with %s: %v", field, kind, err)
			}
		}
		for field, set := range recorderFields {
			r := recorder
			set(&r, s)
			c := knowledge.Change{Doc: "hero", Action: knowledge.Capture, Epoch: 1, At: at, Title: "t", Raw: []byte("ok"), Text: "ok",
				Sharing: knowledge.Sharing{Group: "x", Source: "nas", SharedOn: "2026-12-18"}, Recorder: r}
			if err := lib.Apply(ctx, c); !errors.Is(err, knowledge.ErrInvalid) {
				t.Errorf("apply recorder %s with %s: %v", field, kind, err)
			}
			v := admin
			if field == "Subject" {
				v.Subject = s
			} else {
				v.Name = s
			}
			if _, err := lib.Upload(ctx, v, upload("", "x", "ok")); !errors.Is(err, knowledge.ErrInvalid) {
				t.Errorf("upload viewer %s with %s: %v", field, kind, err)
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
	if err := lib.SetSharedBy(ctx, admin, "hero", sharings(t, lib, admin, "hero")[0].ID(), "other"); !errors.Is(err, knowledge.ErrConflict) {
		t.Errorf("correction that never wins: %v", err)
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

// sharingsOf returns the sharings an administrator sees on doc.
func sharingsOf(t *testing.T, lib knowledge.Library, doc string) []knowledge.Sharing {
	t.Helper()
	page, err := lib.Open(ctx, admin, doc, 0)
	if err != nil {
		t.Fatal(err)
	}
	return page.Sharings
}

func TestRecorderIsSetByTheLibrary(t *testing.T) {
	lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
	forged := knowledge.Recorder{Subject: "forged", Name: "冒名"}
	share := knowledge.Sharing{Group: "x", Source: "nas", SharedBy: "someone", SharedOn: "2026-12-18", RecordedBy: forged}
	capture := func(rec knowledge.Recorder) knowledge.Change {
		return knowledge.Change{Doc: "hero", Action: knowledge.Capture, Epoch: 1, At: at, Title: "標題", Raw: []byte("spec"), Text: "spec", Sharing: share, Recorder: rec}
	}
	if err := lib.Apply(ctx, knowledge.Change{Doc: "hero", Action: knowledge.Grant, At: at}); err != nil {
		t.Fatal(err)
	}
	// The same sharing recorded by two people is two records, ordered by subject.
	for _, rec := range []knowledge.Recorder{{Subject: "zed", Name: "Z"}, {Subject: "amy", Name: "A"}, {Subject: "zed", Name: "Z"}} {
		if err := lib.Apply(ctx, capture(rec)); err != nil {
			t.Fatal(err)
		}
	}
	u := upload("hero", "x", "spec")
	u.Sharing = share
	u.Sharing.Source = "drive"
	if _, err := lib.Upload(ctx, knowledge.Viewer{Subject: "bob", Name: "鮑伯", Groups: []string{"x"}}, u); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range sharingsOf(t, lib, "hero") {
		got = append(got, s.Source+"/"+s.RecordedBy.Subject+"/"+s.RecordedBy.Name)
	}
	if want := []string{"drive/bob/鮑伯", "nas/amy/A", "nas/zed/Z"}; !slices.Equal(got, want) {
		t.Errorf("sharings %v, want %v", got, want)
	}
	res := docs(t, lib, inX, knowledge.Query{})
	for _, m := range res.Docs[0].Matches {
		if m.Sharing.RecordedBy == forged {
			t.Errorf("search kept the caller's recorder: %+v", m.Sharing)
		}
	}
}

func TestSourcesAndRecordersAreValidated(t *testing.T) {
	repo := knowledge.NewMemoryRepository()
	lib := knowledge.NewLibrary(repo)
	seed(t, lib, "hero", "x", "spec")
	before := rev(t, repo, "hero")
	for _, bad := range []string{"", "upload", "Discord", "NAS", " nas", "nas "} {
		c := knowledge.Change{Doc: "hero", Action: knowledge.Capture, Epoch: 1, At: at, Title: "t", Raw: []byte("new"), Text: "new",
			Sharing: knowledge.Sharing{Group: "x", Source: bad, SharedOn: "2026-12-18"}, Recorder: recorder}
		if err := lib.Apply(ctx, c); !errors.Is(err, knowledge.ErrInvalid) {
			t.Errorf("apply source %q: %v", bad, err)
		}
		u := upload("hero", "x", "new")
		u.Sharing.Source = bad
		if r, err := lib.Upload(ctx, admin, u); !errors.Is(err, knowledge.ErrInvalid) || r != (knowledge.Receipt{}) {
			t.Errorf("upload source %q: %+v %v", bad, r, err)
		}
	}
	// Invalid input wins over a stale epoch, a revoked document and a missing one.
	c := knowledge.Change{Doc: "ghost", Action: knowledge.Capture, Epoch: 9, At: at, Title: "t", Raw: []byte("x"),
		Sharing: knowledge.Sharing{Group: "x", Source: "upload", SharedOn: "2026-12-18"}, Recorder: recorder}
	if err := lib.Apply(ctx, c); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("stale and malformed: %v", err)
	}
	c = knowledge.Change{Doc: "hero", Action: knowledge.Capture, Epoch: 1, At: at, Title: "t", Raw: []byte("new"), Text: "new",
		Sharing: knowledge.Sharing{Group: "x", Source: "nas", SharedOn: "2026-12-18"}}
	if err := lib.Apply(ctx, c); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("apply without a recorder: %v", err)
	}
	c.Recorder = knowledge.Recorder{Name: "沒有編號"}
	if err := lib.Apply(ctx, c); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("apply with a recorder name only: %v", err)
	}
	if _, err := lib.Upload(ctx, knowledge.Viewer{Groups: []string{"x"}}, upload("hero", "x", "new")); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("upload by a viewer without a subject: %v", err)
	}
	if after := rev(t, repo, "hero"); after != before || stored(t, repo) != 1 {
		t.Errorf("a refused input changed something: rev %d to %d, %d documents", before, after, stored(t, repo))
	}
	// A query's source is case-insensitive, and still has to be a known one.
	for q, want := range map[string]int{"nas": 1, "NAS": 1, "Nas": 1, "drive": 0} {
		if got := docs(t, lib, admin, knowledge.Query{Source: q}); len(got.Docs) != want {
			t.Errorf("query source %q: %d documents, want %d", q, len(got.Docs), want)
		}
	}
	for _, bad := range []string{"upload", " nas", "nas "} {
		if _, err := lib.Search(ctx, admin, knowledge.Query{Source: bad}); !errors.Is(err, knowledge.ErrInvalid) {
			t.Errorf("query source %q: %v", bad, err)
		}
	}
}

func TestUploadComparesWithWhatTheUploaderCanOpen(t *testing.T) {
	lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
	seed(t, lib, "hero", "y", "one") // v1, shared with y
	next := knowledge.Change{Doc: "hero", Action: knowledge.Capture, Epoch: 1, At: at, Title: "標題", Author: "作者", Name: "n.md",
		Raw: []byte("two"), Text: "two", Recorder: recorder,
		Sharing: knowledge.Sharing{Group: "x", Source: "nas", SharedBy: "someone", SharedOn: "2026-12-18"}}
	if err := lib.Apply(ctx, next); err != nil { // v2, shared with x only: the latest of all
		t.Fatal(err)
	}
	// y cannot open v2, so "two" is new content to y: it must not learn that v2 holds it.
	r, err := lib.Upload(ctx, inY, upload("hero", "y", "two"))
	if err != nil || r != (knowledge.Receipt{Doc: "hero", Version: 3, Created: true}) {
		t.Fatalf("y uploads the content of a version it cannot open: %+v %v", r, err)
	}
	// An administrator compares with the latest of all, which is now v3.
	if r, err = lib.Upload(ctx, admin, upload("hero", "y", "two")); err != nil || r != (knowledge.Receipt{Doc: "hero", Version: 3}) {
		t.Errorf("administrator, same as the latest: %+v %v", r, err)
	}
	// A document nobody sees yet is compared with nothing.
	if err := lib.Apply(ctx, knowledge.Change{Doc: "empty", Action: knowledge.Grant, At: at}); err != nil {
		t.Fatal(err)
	}
	if r, err = lib.Upload(ctx, admin, upload("empty", "y", "two")); err != nil || r != (knowledge.Receipt{Doc: "empty", Version: 1, Created: true}) {
		t.Errorf("first version of a granted empty document: %+v %v", r, err)
	}
}

// allocated returns the bytes allocated while f runs.
func allocated(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

func TestSearchCostDoesNotGrowWithSharings(t *testing.T) {
	// One large version pinned by one sharing or by 40: searching works out the
	// version once, so the bytes allocated stay about the same. Bytes, not
	// time, so the test does not depend on the machine.
	const size = 4 << 20
	text := strings.Repeat("Alpha Beta Gamma 營地 升星需求\n", size/40) + " needle"
	build := func(sharings int) knowledge.Library {
		lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
		for i := 0; i < sharings; i++ {
			if i == 0 {
				if err := lib.Apply(ctx, knowledge.Change{Doc: "big", Action: knowledge.Grant, At: at}); err != nil {
					t.Fatal(err)
				}
			}
			c := knowledge.Change{Doc: "big", Action: knowledge.Capture, Epoch: 1, At: at, Title: "標題", Author: "作者", Name: "n.md",
				Raw: []byte("raw"), Text: text, Recorder: recorder,
				Sharing: knowledge.Sharing{Group: "x", Source: "nas", Channel: fmt.Sprintf("頻道%02d", i), SharedBy: "someone", SharedOn: "2026-12-18"}}
			if err := lib.Apply(ctx, c); err != nil {
				t.Fatal(err)
			}
		}
		return lib
	}
	one, many := build(1), build(40)
	for _, terms := range []string{"absent-term", "needle", "alpha 升星"} {
		var w1, w40 knowledge.Results
		cost1 := allocated(func() { w1 = docs(t, one, inX, knowledge.Query{Terms: terms}) })
		cost40 := allocated(func() { w40 = docs(t, many, inX, knowledge.Query{Terms: terms}) })
		wantMatches := 0
		if terms != "absent-term" {
			wantMatches = 1
		}
		if len(w1.Docs) != wantMatches || (wantMatches == 1 && (len(w1.Docs[0].Matches) != 1 || len(w40.Docs[0].Matches) != 40)) || (wantMatches == 0 && len(w40.Docs) != 0) {
			t.Fatalf("%q: results %+v and %+v", terms, w1, w40)
		}
		t.Logf("%q: %d bytes for 1 sharing, %d for 40", terms, cost1, cost40)
		if cost40 > cost1*3/2+(1<<20) {
			t.Errorf("%q: 40 sharings allocate %d bytes, 1 sharing %d: cost follows the sharings", terms, cost40, cost1)
		}
		if cost40 > 6*size {
			t.Errorf("%q: %d bytes for a %d byte text", terms, cost40, size)
		}
	}
}

func sharings(t *testing.T, lib knowledge.Library, v knowledge.Viewer, doc string) []knowledge.Sharing {
	t.Helper()
	p, err := lib.Open(ctx, v, doc, 0)
	if err != nil {
		t.Fatal(err)
	}
	return p.Sharings
}

// Someone uploads for a colleague and says afterwards who it came from.
func TestSetSharedBy(t *testing.T) {
	repo := knowledge.NewMemoryRepository()
	lib := knowledge.NewLibrary(repo)
	r, err := lib.Upload(ctx, inX, upload("", "x", "spec"))
	if err != nil {
		t.Fatal(err)
	}
	other := knowledge.Viewer{Subject: "in-x-too", Groups: []string{"x"}}
	before := sharings(t, lib, inX, r.Doc)[0]
	started := rev(t, repo, r.Doc)
	for name, c := range map[string]struct {
		v                  knowledge.Viewer
		doc, sharing, name string
		want               error
	}{
		"someone who sees it but did not record it": {other, r.Doc, before.ID(), "小芳", knowledge.ErrForbidden},
		"another group":                        {inY, r.Doc, before.ID(), "小芳", knowledge.ErrNotFound},
		"the recorder, no longer in the group": {knowledge.Viewer{Subject: inX.Subject, Groups: []string{"y"}}, r.Doc, before.ID(), "小芳", knowledge.ErrNotFound},
		"nobody":                               {knowledge.Viewer{Groups: []string{"x"}}, r.Doc, before.ID(), "小芳", knowledge.ErrInvalid},
		"an unknown sharing":                   {inX, r.Doc, strings.Repeat("0", 32), "小芳", knowledge.ErrNotFound},
		"an unknown sharing, administrator":    {admin, r.Doc, "", "小芳", knowledge.ErrNotFound},
		"an unknown document":                  {admin, "nope", before.ID(), "小芳", knowledge.ErrNotFound},
		"a malformed document":                 {admin, "no pe", before.ID(), "小芳", knowledge.ErrInvalid},
		"a blank name":                         {inX, r.Doc, before.ID(), " \t", knowledge.ErrInvalid},
		"a name with NUL":                      {inX, r.Doc, before.ID(), "a\x00b", knowledge.ErrInvalid},
		"a name that is not UTF-8":             {inX, r.Doc, before.ID(), "a\xffb", knowledge.ErrInvalid},
	} {
		if err := lib.SetSharedBy(ctx, c.v, c.doc, c.sharing, c.name); !errors.Is(err, c.want) {
			t.Errorf("%s: want %v, got %v", name, c.want, err)
		}
	}
	if err := lib.SetSharedBy(ctx, inX, r.Doc, before.ID(), before.SharedBy); err != nil {
		t.Errorf("repeating the current name: %v", err)
	}
	if rev(t, repo, r.Doc) != started {
		t.Fatal("a refused or repeated correction was saved")
	}

	if err := lib.SetSharedBy(ctx, inX, r.Doc, before.ID(), "小芳"); err != nil {
		t.Fatal(err)
	}
	want := before
	want.SharedBy = "小芳"
	if got := sharings(t, lib, other, r.Doc); len(got) != 1 || got[0] != want {
		t.Errorf("only SharedBy changes:\n got %+v\nwant %+v", got, want)
	}
	if n := len(docs(t, lib, other, knowledge.Query{SharedBy: "小芳"}).Docs); n != 1 {
		t.Errorf("search by the corrected name: %d documents", n)
	}
	if n := len(docs(t, lib, other, knowledge.Query{SharedBy: before.SharedBy}).Docs); n != 0 {
		t.Errorf("search by the old name: %d documents", n)
	}
	// The page the first correction was based on is outdated now.
	if err := lib.SetSharedBy(ctx, admin, r.Doc, before.ID(), "小明"); !errors.Is(err, knowledge.ErrNotFound) {
		t.Errorf("a correction based on an outdated page: %v", err)
	}
	if err := lib.SetSharedBy(ctx, admin, r.Doc, want.ID(), "小明"); err != nil {
		t.Errorf("administrator: %v", err)
	}
	if got := sharings(t, lib, inX, r.Doc)[0]; got.SharedBy != "小明" || got.RecordedBy != before.RecordedBy {
		t.Errorf("an administrator's correction keeps the recorder: %+v", got)
	}
}

// Uploading the same thing again under the old name and correcting it too
// leaves one sharing, whichever of the two is corrected.
func TestCorrectionsThatMeetAreMerged(t *testing.T) {
	for _, earlier := range []bool{true, false} {
		lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
		first := upload("", "x", "spec")
		r, err := lib.Upload(ctx, inX, first)
		if err != nil {
			t.Fatal(err)
		}
		second := first
		second.Doc, second.At, second.Sharing.SharedBy = r.Doc, at.Add(time.Hour), "小芳"
		if _, err := lib.Upload(ctx, inX, second); err != nil {
			t.Fatal(err)
		}
		third := second
		third.Sharing.Channel = "elsewhere"
		if _, err := lib.Upload(ctx, inX, third); err != nil {
			t.Fatal(err)
		}
		from, to := "someone", "小芳"
		if !earlier {
			from, to = to, from
		}
		for _, s := range sharings(t, lib, inX, r.Doc) {
			if s.SharedBy == from && s.Channel == "" {
				if err := lib.SetSharedBy(ctx, inX, r.Doc, s.ID(), to); err != nil {
					t.Fatal(err)
				}
			}
		}
		got := sharings(t, lib, inX, r.Doc)
		if len(got) != 2 || got[0].SharedBy != to || got[0].Channel != "" || !got[0].Recorded.Equal(at) || got[1].Channel != "elsewhere" {
			t.Errorf("correcting %s to %s: %+v", from, to, got)
		}
	}
}

// Two sharings of a document that differ in any one field have different IDs.
func TestSharingIDCoversEveryFieldButRecorded(t *testing.T) {
	base := knowledge.Sharing{Group: "g", Source: "nas", Channel: "c", SharedBy: "b", SharedOn: "2026-12-18", URL: "u", Version: 1,
		RecordedBy: knowledge.Recorder{Subject: "s", Name: "n"}}
	seen := map[string]string{base.ID(): "base"}
	fields := reflect.TypeFor[knowledge.Sharing]()
	for i := range fields.NumField() {
		name := fields.Field(i).Name
		s := base
		switch f := reflect.ValueOf(&s).Elem().Field(i); name {
		case "Recorded":
			s.Recorded = at
			if s.ID() != base.ID() {
				t.Error("Recorded changes the ID")
			}
			continue
		case "RecordedBy":
			s.RecordedBy.Name = "x"
			if seen[s.ID()] != "" {
				t.Error("RecordedBy.Name does not change the ID")
			}
			s = base
			s.RecordedBy.Subject = "x"
		case "Version":
			f.SetInt(2)
		default:
			f.SetString("x")
		}
		if was, dup := seen[s.ID()]; dup {
			t.Errorf("%s has the same ID as %s", name, was)
		}
		seen[s.ID()] = name
	}
	a, b := base, base
	a.Channel, a.SharedBy = "ab", "c"
	b.Channel, b.SharedBy = "a", "bc"
	if a.ID() == b.ID() {
		t.Error("the boundary between fields does not count")
	}
}
