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
	mu   sync.Mutex
	docs map[string]Document
	raws map[string]map[int][]byte
}

// NewMemoryRepository returns an empty Repository kept in memory. It is safe
// for concurrent use and hands out copies only, so callers never alias its state.
func NewMemoryRepository() Repository {
	return &memoryRepo{docs: map[string]Document{}, raws: map[string]map[int][]byte{}}
}

// clone copies d without any Raw bytes.
func clone(d Document) Document {
	d.Versions = slices.Clone(d.Versions)
	for i := range d.Versions {
		d.Versions[i].Raw = nil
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

func (m *memoryRepo) Save(ctx context.Context, d Document) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.docs[d.ID].Rev != d.Rev {
		return ErrConflict
	}
	raws := maps.Clone(m.raws[d.ID])
	if raws == nil {
		raws = map[int][]byte{}
	}
	for _, v := range d.Versions {
		if v.Raw != nil {
			raws[v.N] = bytes.Clone(v.Raw)
		}
	}
	for _, v := range d.Versions {
		if _, ok := raws[v.N]; !ok {
			return fmt.Errorf("document %s: version %d has no bytes", d.ID, v.N)
		}
	}
	stored := clone(d)
	stored.Rev = d.Rev + 1
	m.docs[d.ID], m.raws[d.ID] = stored, raws
	return nil
}

// Candidates returns every stored document: the library applies all rules itself.
func (m *memoryRepo) Candidates(ctx context.Context, v Viewer, q Query) ([]Document, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Document, 0, len(m.docs))
	for _, d := range m.docs {
		out = append(out, clone(d))
	}
	slices.SortFunc(out, func(a, b Document) int { return cmp.Compare(a.ID, b.ID) })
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
