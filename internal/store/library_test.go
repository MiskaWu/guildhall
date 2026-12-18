package store_test

import (
	"context"
	"testing"

	"guildhall/internal/knowledge"
	"guildhall/internal/knowledge/knowledgetest"
)

// modelLength is the longest history knowledgetest enumerates. The alphabet
// has 10 letters, so length 2 is 110 histories and length 3 is 1,110. The
// length is chosen so this test stays under a minute on a busy machine (see
// the commit that set it); tools/checks/store.mjs derives the history count
// it expects from this constant and the alphabet.
const modelLength = 2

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
