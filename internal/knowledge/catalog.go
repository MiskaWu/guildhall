// Package knowledge implements the offline Knowledge module for Guildhall. The local operator is the only principal.
package knowledge

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type Event struct {
	ID, Action                                                string
	Epoch                                                     uint64
	Title, Author, Source, SharedBy, Channel, Date, URL, File string
}
type Share struct{ Source, SharedBy, Channel, Date, URL string }
type Revision struct {
	Digest, Title, Author, Name, Text, Captured string
	Raw                                         []byte
}
type Record struct {
	Epoch            uint64
	Allowed, Missing bool
	Versions         []Revision
	Shares           []Share
	Checked          string
}
type Catalog map[string]Record
type Filter struct{ Q, Source, SharedBy, Channel, From, To string }
type Hit struct {
	ID, Title, Author, Status, Snippet, Checked string
	Version                                     int
	Shares                                      []Share
}

// Epoch fences completions of work scheduled under an older grant.
// Re-granting authorizes the whole retained history, including old versions.
func (c Catalog) Apply(e Event, rev Revision, now time.Time) error {
	if strings.TrimSpace(e.ID) == "" {
		return fmt.Errorf("document id required")
	}
	r := c[e.ID]
	switch e.Action {
	case "grant", "revoke":
		allowed := e.Action == "grant"
		if r.Allowed == allowed {
			return nil
		}
		r.Epoch++
		r.Allowed = allowed
		if len(r.Versions) > 0 {
			r.Missing = true
		}
	case "capture", "missing":
		if !r.Allowed || r.Epoch != e.Epoch {
			return ErrDenied
		}
		r.Checked = now.UTC().Format(time.RFC3339Nano)
		r.Missing = e.Action == "missing"
		if !r.Missing {
			if len(rev.Raw) == 0 || strings.TrimSpace(e.Title) == "" || e.Source == "" {
				return fmt.Errorf("capture needs content, title, source")
			}
			if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
				return fmt.Errorf("invalid share date: %w", err)
			}
			rev.Digest = fmt.Sprintf("%x", sha256.Sum256(rev.Raw))
			rev.Title, rev.Author, rev.Captured = e.Title, e.Author, r.Checked
			n := len(r.Versions)
			if n == 0 || r.Versions[n-1].Digest != rev.Digest || r.Versions[n-1].Title != e.Title || r.Versions[n-1].Author != e.Author {
				rev.Raw = append([]byte(nil), rev.Raw...)
				r.Versions = append(r.Versions, rev)
			}
			share := Share{e.Source, e.SharedBy, e.Channel, e.Date, e.URL}
			seen := false
			for _, s := range r.Shares {
				if s == share {
					seen = true
					break
				}
			}
			if !seen {
				r.Shares = append(r.Shares, share)
			}
		}
	default:
		return fmt.Errorf("unknown event %q", e.Action)
	}
	c[e.ID] = r
	return nil
}

var ErrDenied = errors.New("unavailable or expired grant")

func (c Catalog) Read(id string, version int) (Revision, bool) {
	r := c[id]
	if !r.Allowed || version < 0 || version > len(r.Versions) || len(r.Versions) == 0 {
		return Revision{}, false
	}
	if version == 0 {
		version = len(r.Versions)
	}
	return r.Versions[version-1], true
}

func (c Catalog) Search(f Filter) []Hit {
	hits := []Hit{}
	terms := strings.Fields(strings.ToLower(f.Q))
	for id, r := range c {
		v, ok := c.Read(id, 0)
		if !ok {
			continue
		}
		matches := []Share{}
		for _, s := range r.Shares {
			if (f.Source == "" || strings.EqualFold(f.Source, s.Source)) &&
				(f.Channel == "" || strings.EqualFold(f.Channel, s.Channel)) &&
				(f.SharedBy == "" || strings.EqualFold(f.SharedBy, s.SharedBy)) &&
				(f.From == "" || s.Date >= f.From) && (f.To == "" || s.Date <= f.To) {
				matches = append(matches, s)
			}
		}
		if len(matches) == 0 {
			continue
		}
		corpus := strings.ToLower(strings.Join([]string{id, v.Title, v.Author, v.Name, v.Text}, "\n"))
		ok = true
		for _, term := range terms {
			if !strings.Contains(corpus, term) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		status := "ready"
		if r.Missing {
			status = "stale"
		}
		hits = append(hits, Hit{id, v.Title, v.Author, status, snippet(v.Text, terms), r.Checked, len(r.Versions), matches})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].ID < hits[j].ID })
	return hits
}

func snippet(body string, terms []string) string {
	line := strings.Join(strings.Fields(body), " ")
	lower := strings.ToLower(line)
	offset := 0
	for _, term := range terms {
		if i := strings.Index(lower, term); i >= 0 {
			offset = max(0, len([]rune(lower[:i]))-24)
			break
		}
	}
	chars := []rune(line)
	return string(chars[offset:min(offset+96, len(chars))])
}
