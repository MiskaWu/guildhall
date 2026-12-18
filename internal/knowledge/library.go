package knowledge

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrDenied refuses a Capture or Missing whose document is not granted or
// whose epoch is stale.
var ErrDenied = errors.New("unavailable or expired grant")

// maxAttempts bounds how often Apply re-reads and retries after ErrConflict.
const maxAttempts = 8

type library struct{ repo Repository }

// NewLibrary returns a Library holding every rule of port.go; the Repository
// only stores and fetches documents.
func NewLibrary(r Repository) Library { return &library{repo: r} }

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func (l *library) Apply(ctx context.Context, c Change) error {
	if err := validateChange(c); err != nil {
		return err
	}
	for range maxAttempts {
		if err := ctx.Err(); err != nil {
			return err
		}
		d, err := l.repo.Load(ctx, c.Doc)
		if err != nil {
			return err
		}
		changed, err := fold(&d, c)
		if err != nil || !changed {
			return err
		}
		if err = l.repo.Save(ctx, d); !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return fmt.Errorf("gave up after %d attempts: %w", maxAttempts, ErrConflict)
}

func validateChange(c Change) error {
	if strings.TrimSpace(c.Doc) == "" {
		return invalid("document id required")
	}
	switch c.Action {
	case Grant, Revoke, Missing:
		return nil
	case Capture:
		if len(c.Raw) == 0 || len(c.Raw) > MaxBytes {
			return invalid("capture needs 1 byte to %d MiB of content", MaxBytes>>20)
		}
		if strings.TrimSpace(c.Title) == "" {
			return invalid("capture needs a title")
		}
		s := c.Sharing
		if strings.TrimSpace(s.Group) == "" || strings.TrimSpace(s.Source) == "" {
			return invalid("capture needs a sharing group and source")
		}
		if _, err := time.Parse(time.DateOnly, s.SharedOn); err != nil {
			return invalid("share date: %v", err)
		}
		return nil
	}
	return invalid("unknown action %q", c.Action)
}

// fold applies c to d and reports whether d changed.
func fold(d *Document, c Change) (bool, error) {
	switch c.Action {
	case Grant:
		if d.Allowed {
			return false, nil
		}
		d.Epoch++
		d.Allowed = true
		if len(d.Versions) > 0 {
			d.Restored = true
		}
	case Revoke:
		if !d.Allowed {
			return false, nil
		}
		d.Epoch++
		d.Allowed = false
	default: // Capture, Missing
		if !d.Allowed || d.Epoch != c.Epoch {
			return false, ErrDenied
		}
		d.Checked = c.At
		if c.Action == Missing {
			d.Missing = true
		} else {
			capture(d, c)
		}
	}
	return true, nil
}

func capture(d *Document, c Change) {
	sum := sha256.Sum256(c.Raw)
	digest := hex.EncodeToString(sum[:])
	n := len(d.Versions)
	if n == 0 || d.Versions[n-1].Digest != digest || d.Versions[n-1].Title != c.Title || d.Versions[n-1].Author != c.Author {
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
}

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

func validateQuery(q Query) error {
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
	return nil
}

func filtered(s Sharing, q Query) bool {
	return (q.Source == "" || strings.EqualFold(q.Source, s.Source)) &&
		(q.Channel == "" || strings.EqualFold(q.Channel, s.Channel)) &&
		(q.SharedBy == "" || strings.EqualFold(q.SharedBy, s.SharedBy)) &&
		(q.From == "" || s.SharedOn >= q.From) && (q.To == "" || s.SharedOn <= q.To)
}

func (l *library) Search(ctx context.Context, v Viewer, q Query) ([]Result, error) {
	if err := validateQuery(q); err != nil {
		return nil, err
	}
	docs, err := l.repo.Candidates(ctx, v, q)
	if err != nil {
		return nil, err
	}
	terms := strings.Fields(strings.ToLower(q.Terms))
	var out []Result
	for _, d := range docs {
		seen := visibleSharings(d, v)
		var matches []Match
		for _, s := range seen {
			if !filtered(s, q) {
				continue
			}
			ver, ok := pinned(d, s.Version)
			if !ok {
				return nil, fmt.Errorf("document %s: sharing pins missing version %d", d.ID, s.Version)
			}
			corpus := strings.ToLower(strings.Join([]string{d.ID, ver.Title, ver.Author, ver.Name, ver.Text}, "\n"))
			if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(corpus, term) }) {
				continue
			}
			matches = append(matches, Match{Sharing: s, Title: ver.Title, Author: ver.Author, Snippet: snippet(ver.Text, terms)})
		}
		if len(matches) == 0 {
			continue
		}
		opens := versionsOf(seen)
		out = append(out, Result{Doc: d.ID, Latest: opens[len(opens)-1], Missing: d.Missing,
			Restored: d.Restored, Checked: d.Checked, Matches: matches})
	}
	slices.SortFunc(out, func(a, b Result) int { return cmp.Compare(a.Doc, b.Doc) })
	return out, nil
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
// Anything else, including a document v may not see, is ErrNotFound.
func (l *library) resolve(ctx context.Context, v Viewer, doc string, version int) (Document, []Sharing, Version, error) {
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
	ver.Raw = nil
	return d, seen, ver, nil
}

func (l *library) Open(ctx context.Context, v Viewer, doc string, version int) (Page, error) {
	d, seen, ver, err := l.resolve(ctx, v, doc, version)
	if err != nil {
		return Page{}, err
	}
	return Page{Doc: d.ID, Version: ver, Versions: versionsOf(seen), Sharings: seen,
		Missing: d.Missing, Restored: d.Restored, Checked: d.Checked}, nil
}

func (l *library) Raw(ctx context.Context, v Viewer, doc string, version int) ([]byte, error) {
	d, _, ver, err := l.resolve(ctx, v, doc, version)
	if err != nil {
		return nil, err
	}
	return l.repo.Raw(ctx, d.ID, ver.N)
}
