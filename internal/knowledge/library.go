package knowledge

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrDenied refuses a source's Capture or Missing whose document is not
// granted or whose epoch is stale.
var ErrDenied = errors.New("unavailable or expired grant")

// maxAttempts bounds how often a write re-reads and retries after ErrConflict.
const maxAttempts = 8

// minBatch is the fewest candidates one Repository.Candidates call asks for.
const minBatch = 32

type library struct{ repo Repository }

// NewLibrary returns a Library holding every rule of port.go; the Repository
// only stores and fetches documents.
func NewLibrary(r Repository) Library { return &library{repo: r} }

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// ---- validation ----

func cleanText(ss ...string) error {
	for _, s := range ss {
		if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return invalid("strings must be valid UTF-8 without NUL")
		}
	}
	return nil
}

// capturing is what a Capture and an Upload have in common.
type capturing struct {
	At                        time.Time
	Title, Author, Name, Text string
	Raw                       []byte
	Sharing                   Sharing
}

func (c capturing) validate() error {
	s := c.Sharing
	if err := cleanText(c.Title, c.Author, c.Name, c.Text, s.Group, s.Source, s.Channel, s.SharedBy, s.SharedOn, s.URL); err != nil {
		return err
	}
	if len(c.Raw) == 0 || len(c.Raw) > MaxBytes {
		return invalid("capture needs 1 byte to %d MiB of content", MaxBytes>>20)
	}
	if len(c.Text) > MaxText {
		return invalid("text exceeds %d MiB", MaxText>>20)
	}
	if strings.TrimSpace(c.Title) == "" {
		return invalid("capture needs a title")
	}
	if strings.TrimSpace(s.Group) == "" || strings.TrimSpace(s.Source) == "" {
		return invalid("capture needs a sharing group and source")
	}
	if _, err := time.Parse(time.DateOnly, s.SharedOn); err != nil {
		return invalid("share date: %v", err)
	}
	return nil
}

func validateChange(c Change) error {
	if !ValidID(c.Doc) {
		return invalid("malformed document id")
	}
	cp := capturing{c.At, c.Title, c.Author, c.Name, c.Text, c.Raw, c.Sharing}
	switch c.Action {
	case Grant, Revoke, Missing:
		s := c.Sharing
		return cleanText(c.Title, c.Author, c.Name, c.Text, s.Group, s.Source, s.Channel, s.SharedBy, s.SharedOn, s.URL)
	case Capture:
		return cp.validate()
	}
	return invalid("unknown action %q", c.Action)
}

func validateUpload(u Upload) (capturing, error) {
	cp := capturing{u.At, u.Title, u.Author, u.Name, u.Text, u.Raw, u.Sharing}
	if u.Doc != "" && !ValidID(u.Doc) {
		return cp, invalid("malformed document id")
	}
	return cp, cp.validate()
}

func validateQuery(q Query) error {
	if err := cleanText(q.Terms, q.Source, q.Channel, q.SharedBy, q.From, q.To); err != nil {
		return err
	}
	for _, date := range []string{q.From, q.To} {
		if date != "" {
			if _, err := time.Parse(time.DateOnly, date); err != nil {
				return invalid("date: %v", err)
			}
		}
	}
	if q.From != "" && q.To != "" && q.From > q.To {
		return invalid("date interval is reversed")
	}
	if q.Limit < 0 {
		return invalid("limit must not be negative")
	}
	return nil
}

// ---- writes ----

// update loads the document, lets edit change it, and saves; on ErrConflict it
// reads again and retries, up to maxAttempts times. edit reports whether it
// changed anything; an unchanged document is not saved.
func (l *library) update(ctx context.Context, id string, edit func(d *Document) (bool, error)) error {
	for range maxAttempts {
		if err := ctx.Err(); err != nil {
			return err
		}
		d, err := l.repo.Load(ctx, id)
		if err != nil {
			return err
		}
		changed, err := edit(&d)
		if err != nil || !changed {
			return err
		}
		if err = l.repo.Save(ctx, d); !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return fmt.Errorf("gave up after %d attempts: %w", maxAttempts, ErrConflict)
}

func (l *library) Apply(ctx context.Context, c Change) error {
	if err := validateChange(c); err != nil {
		return err
	}
	return l.update(ctx, c.Doc, func(d *Document) (bool, error) {
		switch c.Action {
		case Grant, Revoke:
			return setAccess(d, c.Action == Grant), nil
		}
		// Capture and Missing: the source's work must still match the grant.
		if !d.Allowed {
			return false, ErrDenied
		}
		if d.Epoch != c.Epoch {
			return false, ErrDenied
		}
		d.Checked = c.At
		if c.Action == Missing {
			d.Missing = true
		} else {
			capture(d, capturing{c.At, c.Title, c.Author, c.Name, c.Text, c.Raw, c.Sharing})
		}
		return true, nil
	})
}

// setAccess grants or revokes d and reports whether that changed it.
func setAccess(d *Document, allowed bool) bool {
	if d.Allowed == allowed {
		return false
	}
	d.Epoch++
	d.Allowed = allowed
	if allowed && len(d.Versions) > 0 {
		d.Restored = true
	}
	return true
}

// capture records c on d and returns the version its sharing pinned and
// whether that version is new.
func capture(d *Document, c capturing) (int, bool) {
	sum := sha256.Sum256(c.Raw)
	digest := hex.EncodeToString(sum[:])
	n := len(d.Versions)
	created := n == 0 || d.Versions[n-1].Digest != digest || d.Versions[n-1].Title != c.Title || d.Versions[n-1].Author != c.Author
	if created {
		n++
		d.Versions = append(d.Versions, Version{N: n, Digest: digest, Title: c.Title, Author: c.Author,
			Name: c.Name, Text: c.Text, Captured: c.At, Raw: bytes.Clone(c.Raw)})
	}
	s := c.Sharing
	s.Version, s.Recorded = n, c.At
	if !slices.ContainsFunc(d.Sharings, func(o Sharing) bool { o.Recorded = s.Recorded; return o == s }) {
		d.Sharings = append(d.Sharings, s)
	}
	d.Missing, d.Restored = false, false
	d.Checked = c.At
	return n, created
}

// sees reports whether v sees the document at all.
func sees(d Document, v Viewer) bool {
	return d.Allowed && (v.Admin || len(visibleSharings(d, v)) > 0)
}

func (l *library) Upload(ctx context.Context, v Viewer, u Upload) (Receipt, error) {
	cp, err := validateUpload(u)
	if err != nil {
		return Receipt{}, err
	}
	if !v.Admin && !slices.Contains(v.Groups, u.Sharing.Group) {
		return Receipt{}, ErrForbidden
	}
	if u.Doc == "" {
		return l.create(ctx, cp)
	}
	var receipt Receipt
	err = l.update(ctx, u.Doc, func(d *Document) (bool, error) {
		if d.Rev == 0 {
			return false, ErrNotFound
		}
		if !sees(*d, v) {
			return false, ErrNotFound
		}
		n, created := capture(d, cp)
		receipt = Receipt{Doc: d.ID, Version: n, Created: created}
		return true, nil
	})
	if err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}

// create stores a new document, granted and captured in one save, under an
// unguessable ID. A collision (ErrConflict on Rev 0) draws a new ID.
func (l *library) create(ctx context.Context, cp capturing) (Receipt, error) {
	for range maxAttempts {
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		d := Document{ID: "doc-" + strings.ToLower(rand.Text()), Epoch: 1, Allowed: true}
		n, created := capture(&d, cp)
		if err := l.repo.Save(ctx, d); !errors.Is(err, ErrConflict) {
			if err != nil {
				return Receipt{}, err
			}
			return Receipt{Doc: d.ID, Version: n, Created: created}, nil
		}
	}
	return Receipt{}, fmt.Errorf("gave up after %d attempts: %w", maxAttempts, ErrConflict)
}

func (l *library) SetAccess(ctx context.Context, v Viewer, doc string, allowed bool) error {
	if !v.Admin {
		return ErrForbidden
	}
	if !ValidID(doc) {
		return invalid("malformed document id")
	}
	return l.update(ctx, doc, func(d *Document) (bool, error) {
		if d.Rev == 0 {
			return false, ErrNotFound
		}
		return setAccess(d, allowed), nil
	})
}

// ---- reads ----

// visibleSharings returns the sharings v sees, in Match order.
func visibleSharings(d Document, v Viewer) []Sharing {
	if !d.Allowed {
		return nil
	}
	var out []Sharing
	for _, s := range d.Sharings {
		if v.Admin || slices.Contains(v.Groups, s.Group) {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b Sharing) int {
		return cmp.Or(-cmp.Compare(a.SharedOn, b.SharedOn), -cmp.Compare(a.Version, b.Version),
			cmp.Compare(a.Group, b.Group), cmp.Compare(a.Source, b.Source), cmp.Compare(a.Channel, b.Channel),
			cmp.Compare(a.SharedBy, b.SharedBy), cmp.Compare(a.URL, b.URL))
	})
	return out
}

// versionsOf lists the distinct versions pinned by seen, ascending.
func versionsOf(seen []Sharing) []int {
	var ns []int
	for _, s := range seen {
		if !slices.Contains(ns, s.Version) {
			ns = append(ns, s.Version)
		}
	}
	slices.Sort(ns)
	return ns
}

func pinned(d Document, n int) (Version, bool) {
	if n < 1 || n > len(d.Versions) {
		return Version{}, false
	}
	return d.Versions[n-1], true
}

func filtered(s Sharing, q Query) bool {
	return (q.Source == "" || strings.EqualFold(q.Source, s.Source)) &&
		(q.Channel == "" || strings.EqualFold(q.Channel, s.Channel)) &&
		(q.SharedBy == "" || strings.EqualFold(q.SharedBy, s.SharedBy)) &&
		(q.From == "" || s.SharedOn >= q.From) && (q.To == "" || s.SharedOn <= q.To)
}

// matchDoc applies every rule of Search to one candidate.
func matchDoc(d Document, v Viewer, q Query, terms []string) (Result, bool, error) {
	seen := visibleSharings(d, v)
	var matches []Match
	for _, s := range seen {
		if !filtered(s, q) {
			continue
		}
		ver, ok := pinned(d, s.Version)
		if !ok {
			return Result{}, false, fmt.Errorf("document %s: sharing pins missing version %d", d.ID, s.Version)
		}
		corpus := strings.ToLower(strings.Join([]string{d.ID, ver.Title, ver.Author, ver.Name, ver.Text}, "\n"))
		if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(corpus, term) }) {
			continue
		}
		matches = append(matches, Match{Sharing: s, Title: ver.Title, Author: ver.Author, Snippet: snippet(ver.Text, terms)})
	}
	if len(matches) == 0 {
		return Result{}, false, nil
	}
	opens := versionsOf(seen)
	return Result{Doc: d.ID, Latest: opens[len(opens)-1], Missing: d.Missing,
		Restored: d.Restored, Checked: d.Checked, Matches: matches}, true, nil
}

func (l *library) Search(ctx context.Context, v Viewer, q Query) (Results, error) {
	if err := validateQuery(q); err != nil {
		return Results{}, err
	}
	limit := q.Limit
	if limit == 0 || limit > MaxResults {
		limit = MaxResults
	}
	batch := max(2*limit, minBatch)
	terms := strings.Fields(strings.ToLower(q.Terms))
	var found []Result
	after := ""
	for len(found) <= limit {
		if err := ctx.Err(); err != nil {
			return Results{}, err
		}
		docs, err := l.repo.Candidates(ctx, v, q, after, batch)
		if err != nil {
			return Results{}, err
		}
		for _, d := range docs {
			if d.ID <= after {
				return Results{}, fmt.Errorf("candidates out of order at %q", d.ID)
			}
			after = d.ID
			r, ok, err := matchDoc(d, v, q, terms)
			if err != nil {
				return Results{}, err
			}
			if ok {
				found = append(found, r)
				if len(found) > limit {
					break
				}
			}
		}
		if len(docs) < batch {
			break
		}
	}
	res := Results{Truncated: len(found) > limit}
	res.Docs = found[:min(len(found), limit)]
	return res, nil
}

func snippet(text string, terms []string) string {
	line := strings.Join(strings.Fields(text), " ")
	lower := strings.ToLower(line)
	start := 0
	for _, term := range terms {
		if i := strings.Index(lower, term); i >= 0 {
			start = max(0, utf8.RuneCountInString(lower[:i])-24)
			break
		}
	}
	runes := []rune(line)
	start = min(start, len(runes))
	return string(runes[start:min(start+96, len(runes))])
}

// resolve finds the version v may open: the given one, or the latest for 0.
// Anything else, including a document v may not see, is ErrNotFound. The
// returned version carries no text.
func (l *library) resolve(ctx context.Context, v Viewer, doc string, version int) (Document, []Sharing, Version, error) {
	if !ValidID(doc) {
		return Document{}, nil, Version{}, ErrNotFound
	}
	d, err := l.repo.Load(ctx, doc)
	if err != nil {
		return Document{}, nil, Version{}, err
	}
	seen := visibleSharings(d, v)
	opens := versionsOf(seen)
	if version == 0 && len(opens) > 0 {
		version = opens[len(opens)-1]
	}
	ver, ok := pinned(d, version)
	if !ok || !slices.Contains(opens, version) {
		return Document{}, nil, Version{}, ErrNotFound
	}
	ver.Text, ver.Raw = "", nil
	return d, seen, ver, nil
}

func (l *library) Open(ctx context.Context, v Viewer, doc string, version int) (Page, error) {
	d, seen, ver, err := l.resolve(ctx, v, doc, version)
	if err != nil {
		return Page{}, err
	}
	if ver.Text, err = l.repo.Text(ctx, d.ID, ver.N); err != nil {
		return Page{}, err
	}
	return Page{Doc: d.ID, Version: ver, Versions: versionsOf(seen), Sharings: seen,
		Missing: d.Missing, Restored: d.Restored, Checked: d.Checked}, nil
}

func (l *library) Raw(ctx context.Context, v Viewer, doc string, version int) (Version, []byte, error) {
	d, _, ver, err := l.resolve(ctx, v, doc, version)
	if err != nil {
		return Version{}, nil, err
	}
	raw, err := l.repo.Raw(ctx, d.ID, ver.N)
	if err != nil {
		return Version{}, nil, err
	}
	// A revoke saved while the bytes were being read must be honored.
	now, err := l.repo.Load(ctx, d.ID)
	if err != nil {
		return Version{}, nil, err
	}
	if !slices.Contains(versionsOf(visibleSharings(now, v)), ver.N) {
		return Version{}, nil, ErrNotFound
	}
	return ver, raw, nil
}
