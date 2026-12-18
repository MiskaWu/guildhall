package knowledge

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
)

type memoryRepo struct {
	mu    sync.Mutex
	docs  map[string]Document // versions carry neither Text nor Raw
	texts map[string]map[int]string
	raws  map[string]map[int][]byte
}

// NewMemoryRepository returns an empty Repository kept in memory. It is safe
// for concurrent use and hands out copies only, so callers never alias its state.
func NewMemoryRepository() Repository {
	return &memoryRepo{docs: map[string]Document{}, texts: map[string]map[int]string{}, raws: map[string]map[int][]byte{}}
}

// clone copies d without any Text or Raw.
func clone(d Document) Document {
	d.Versions = slices.Clone(d.Versions)
	for i := range d.Versions {
		d.Versions[i].Text, d.Versions[i].Raw = "", nil
	}
	d.Sharings = slices.Clone(d.Sharings)
	return d
}

func (m *memoryRepo) Load(ctx context.Context, id string) (Document, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.docs[id]
	if !ok {
		return Document{ID: id}, nil
	}
	return clone(d), nil
}

func (m *memoryRepo) Text(ctx context.Context, id string, n int) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	text, ok := m.texts[id][n]
	if !ok {
		return "", ErrNotFound
	}
	return text, nil
}

func (m *memoryRepo) Save(ctx context.Context, d Document) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.docs[d.ID].Rev != d.Rev {
		return ErrConflict
	}
	texts, raws := maps.Clone(m.texts[d.ID]), maps.Clone(m.raws[d.ID])
	if texts == nil {
		texts, raws = map[int]string{}, map[int][]byte{}
	}
	for _, v := range d.Versions {
		if v.Raw != nil {
			texts[v.N], raws[v.N] = v.Text, bytes.Clone(v.Raw)
		}
	}
	for _, v := range d.Versions {
		if _, ok := raws[v.N]; !ok {
			return fmt.Errorf("document %s: version %d has no bytes", d.ID, v.N)
		}
	}
	stored := clone(d)
	stored.Rev = d.Rev + 1
	m.docs[d.ID], m.texts[d.ID], m.raws[d.ID] = stored, texts, raws
	return nil
}

// Candidates returns the next documents by ID, whatever q asks: the library
// applies all rules itself. Only v's visible versions carry their text.
func (m *memoryRepo) Candidates(ctx context.Context, v Viewer, q Query, after string, limit int) ([]Document, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := slices.Sorted(maps.Keys(m.docs))
	from, found := slices.BinarySearchFunc(ids, after, cmp.Compare)
	if found {
		from++
	}
	ids = ids[from:min(len(ids), from+max(limit, 0))]
	out := make([]Document, 0, len(ids))
	for _, id := range ids {
		d := clone(m.docs[id])
		// Only the texts of versions a sharing of v's pins are loaded, as
		// Repository.Candidates allows, so a library that reads any other
		// version's text sees an empty one.
		for _, s := range d.Sharings {
			if d.Allowed && (v.Admin || slices.Contains(v.Groups, s.Group)) {
				d.Versions[s.Version-1].Text = m.texts[id][s.Version]
			}
		}
		out = append(out, d)
	}
	return out, nil
}

func (m *memoryRepo) Raw(ctx context.Context, id string, n int) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, ok := m.raws[id][n]
	if !ok {
		return nil, ErrNotFound
	}
	return bytes.Clone(raw), nil
}
