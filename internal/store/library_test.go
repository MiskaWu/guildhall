package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"guildhall/internal/knowledge"
	"guildhall/internal/knowledge/knowledgetest"
)

// modelLength is the longest history knowledgetest enumerates: 399 histories
// at 3, 2,800 at 4 (about seven times as long). Measured on a busy machine,
// length 3 takes 40 to 50 seconds, so 4 would take minutes: it stays at 3.
const modelLength = 3

// TestLibraryMatchesModel runs the shared expectation model against
// knowledge.NewLibrary on top of this Repository, so PostgreSQL has to give
// the same answers as the in-memory one.
func TestLibraryMatchesModel(t *testing.T) {
	repo, pool := newRepo(t)
	knowledgetest.Run(t, func(t *testing.T) knowledge.Library {
		t.Helper()
		if _, err := pool.Exec(context.Background(), `DELETE FROM documents`); err != nil {
			t.Fatalf("clear tables: %v", err)
		}
		return knowledge.NewLibrary(repo)
	}, modelLength)
}

// PostgreSQL cannot hold NUL in text. That is the caller's bad input: Save and
// the queries must say ErrInvalid (the API answers 422), never a plain error
// (500), and a rejected Save must write nothing.
func TestTextPostgreSQLRejectsIsInvalid(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	good := sample()
	if err := repo.Save(ctx, good); err != nil {
		t.Fatal(err)
	}
	before, _ := repo.Load(ctx, "hero")

	// Each case adds version 3 (with bytes) and a sharing, then breaks one field.
	cases := map[string]func(d *knowledge.Document){
		"title":    func(d *knowledge.Document) { d.Versions[2].Title += "\x00" },
		"text":     func(d *knowledge.Document) { d.Versions[2].Text = "a\x00b" },
		"author":   func(d *knowledge.Document) { d.Versions[2].Author = "\x00" },
		"not utf8": func(d *knowledge.Document) { d.Versions[2].Text = "\xff\xfe" },
		"sharing":  func(d *knowledge.Document) { d.Sharings[3].Channel = "x\x00" },
	}
	for name, breakIt := range cases {
		d, _ := repo.Load(ctx, "hero")
		d.Versions = append(d.Versions, version(3, "v3", "plain", []byte("third")))
		d.Sharings = append(d.Sharings, sharing("x", "nas", "a", "2026-12-18", 3))
		breakIt(&d)
		err := repo.Save(ctx, d)
		if !errors.Is(err, knowledge.ErrInvalid) || errors.Is(err, knowledge.ErrConflict) {
			t.Errorf("%s: Save = %v; want ErrInvalid", name, err)
		}
		if got, _ := repo.Load(ctx, "hero"); !reflect.DeepEqual(got, before) {
			t.Errorf("%s: a rejected Save changed the document", name)
		}
		if _, err := repo.Raw(ctx, "hero", 3); !errors.Is(err, knowledge.ErrNotFound) {
			t.Errorf("%s: Raw(3) after a rejected Save: %v; want ErrNotFound", name, err)
		}
	}

	if err := repo.Save(ctx, knowledge.Document{ID: "bad\x00id"}); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("Save with a NUL in the ID = %v; want ErrInvalid", err)
	}
	if _, err := repo.Load(ctx, "bad\x00id"); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("Load with a NUL in the ID = %v; want ErrInvalid", err)
	}
	if _, err := repo.Candidates(ctx, knowledge.Viewer{Admin: true}, knowledge.Query{Terms: "a\x00b"}); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("Candidates with a NUL term = %v; want ErrInvalid", err)
	}
}
